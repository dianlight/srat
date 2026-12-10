package service

import (
	"context"
	"log/slog"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/tlog"
	"gitlab.com/tozd/go/errors"
	"go.uber.org/fx"
)

const (
	// dirtyRestartDebounce coalesces a burst of dirty events into one
	// Samba restart attempt.
	dirtyRestartDebounce = 5 * time.Second
	// dirtyRestartMaxAttempts bounds consecutive failed restart attempts.
	// After this many failures the service stops retrying and leaves the
	// tracker dirty and visible instead of restarting Samba forever
	// (hassio-addons#840).
	dirtyRestartMaxAttempts = 3
	// dirtyRestartWatchdog force-finishes an attempt whose handler never
	// reports completion, so the loop can never stay locked.
	dirtyRestartWatchdog = 150 * time.Second
)

// dirtyRestartBackoff returns the delay before retry number `failures`
// (1-based): 30s, 60s, 120s, capped at 120s.
func dirtyRestartBackoff(failures int) time.Duration {
	delay := 30 * time.Second
	for i := 1; i < failures && delay < 120*time.Second; i++ {
		delay *= 2
	}
	if delay > 120*time.Second {
		delay = 120 * time.Second
	}
	return delay
}

type DirtyDataServiceInterface interface {
	GetDirtyDataTracker() dto.DataDirtyTracker
	ResetDirtyDataTracker()
	IsTimerRunning() bool
	IsClean() bool
	// RestartFinished reports the outcome of the Samba restart attempt
	// started by a RESTART dirty-data event. It must be called exactly once
	// per attempt; repeated calls are no-ops.
	RestartFinished(err error)
}

type DirtyDataService struct {
	ctx      context.Context
	eventBus events.EventBusInterface

	// mu guards the dirty tracker and the restart-attempt state. It is
	// never held together with timerMutex: timer state is snapshotted,
	// the locks released, and only then are events emitted (#1275).
	mu               sync.Mutex
	dataDirtyTracker dto.DataDirtyTracker
	// generation increments on every share/user/setting event so an
	// attempt can tell whether new dirty data arrived while it ran.
	generation uint64
	// attemptRunning reports a restart attempt in flight: the timer must
	// not start a second one concurrently (#840).
	attemptRunning  bool
	attemptGen      uint64
	attemptFailures int
	attemptStopped  bool
	nextAttemptAt   time.Time
	watchdog        *time.Timer

	timer      *time.Timer
	timerMutex sync.Mutex
}

func NewDirtyDataService(lc fx.Lifecycle, ctx context.Context, eventBus events.EventBusInterface) DirtyDataServiceInterface {
	p := new(DirtyDataService)
	p.ctx = ctx
	p.dataDirtyTracker = dto.DataDirtyTracker{
		Shares:    true,
		Users:     true,
		Settings:  true,
		AppConfig: false,
	}
	p.eventBus = eventBus
	p.timerMutex = sync.Mutex{}

	unsubscribe := make([]func(), 5)
	if eventBus != nil {
		unsubscribe[0] = eventBus.OnShare(func(ctx context.Context, event events.ShareEvent) errors.E {
			slog.DebugContext(ctx, "DirtyDataService received Share event", "share", event.Share.Name)
			p.setDirtyShares()
			return nil
		})
		unsubscribe[1] = eventBus.OnUser(func(ctx context.Context, event events.UserEvent) errors.E {
			slog.DebugContext(ctx, "DirtyDataService received User event", "user", event.User.Username)
			p.setDirtyUsers()
			return nil
		})
		unsubscribe[2] = eventBus.OnSetting(func(ctx context.Context, event events.SettingEvent) errors.E {
			p.setDirtySettings()
			return nil
		})
		unsubscribe[3] = eventBus.OnAppConfig(func(ctx context.Context, event events.AppConfigEvent) errors.E {
			slog.DebugContext(ctx, "DirtyDataService received AppConfig event", "options", appConfigOptionKeys(event.Config))
			p.setDirtyAppConfig()
			return nil
		})
		unsubscribe[4] = eventBus.OnServerProccess(func(ctx context.Context, event events.ServerProcessEvent) errors.E {
			slog.DebugContext(ctx, "DirtyDataService received Samba event", "tracker", event.DataDirtyTracker)
			if event.Type == events.EventTypes.CLEAN {
				// Outside a tracked attempt (e.g. a manual apply) CLEAN
				// resets the tracker. During an attempt the completion
				// handshake in RestartFinished decides instead (#840).
				if p.resetIfIdle() {
					p.stopTimer()
					p.emitDirtyState(events.EventTypes.CLEAN, dto.DataDirtyTracker{})
				}
			}
			return nil
		})

	}

	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			tlog.DebugContext(ctx, "Starting DirtyDataService")
			return nil
		},
		OnStop: func(context.Context) error {
			tlog.DebugContext(ctx, "Stopping DirtyDataService")
			for _, unsub := range unsubscribe {
				unsub()
			}
			p.stopTimer()
			p.mu.Lock()
			if p.watchdog != nil {
				p.watchdog.Stop()
				p.watchdog = nil
			}
			p.mu.Unlock()
			return nil
		},
	})

	return p
}

// appConfigOptionKeys returns the sorted names of changed addon options for
// logging. Values are never logged: the options map is user-controlled and
// may contain credentials such as the addon password (task 031).
func appConfigOptionKeys(config *dto.AppConfigUpdateRequest) []string {
	if config == nil {
		return nil
	}
	return slices.Sorted(maps.Keys(config.Options))
}

// snapshot returns a copy of the dirty tracker for lock-free use.
func (p *DirtyDataService) snapshot() dto.DataDirtyTracker {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.dataDirtyTracker
}

// trackerDirtyLocked reports whether managed data is dirty. p.mu must be held.
func (p *DirtyDataService) trackerDirtyLocked() bool {
	t := p.dataDirtyTracker
	return t.Shares || t.Users || t.Settings
}

// emitDirtyState publishes a dirty-data event carrying tracker.
func (p *DirtyDataService) emitDirtyState(eventType events.EventType, tracker dto.DataDirtyTracker) {
	if p.eventBus == nil {
		return
	}
	p.eventBus.EmitDirtyData(events.DirtyDataEvent{
		Type:             eventType,
		DataDirtyTracker: tracker,
	})
}

// start arms the debounce timer for the default delay.
func (p *DirtyDataService) startTimer() {
	p.startTimerAfter(dirtyRestartDebounce)
}

// startTimerAfter arms the timer for delay.
//
// The synchronous event bus dispatches listeners inline (SyncSignal), and
// the RESTART listener writes Samba configs and restarts services, which
// takes seconds. Emitting while holding timerMutex would deadlock: the
// RESTART handler emits CLEAN → resetDirtyStatus → stopTimer tries to
// re-lock the non-reentrant mutex, and concurrent startTimer/IsTimerRunning
// callers block until the slow handler returns (#1275). So timer state is
// updated under lock, the lock is released, and only then is the event
// emitted.
func (p *DirtyDataService) startTimerAfter(delay time.Duration) {
	snapshot := p.snapshot()

	p.timerMutex.Lock()
	if p.timer != nil {
		p.timer.Stop()
	}
	p.timer = time.AfterFunc(delay, func() {
		p.fireTimer()
	})
	p.timerMutex.Unlock()

	p.emitDirtyState(events.EventTypes.START, snapshot)
}

// fireTimer runs when the debounce elapses. It starts at most one restart
// attempt: firing while an attempt runs, while the service is stopped after
// repeated failures, or during a backoff window is dropped, since the
// completion handshake re-arms the timer when needed (#840).
func (p *DirtyDataService) fireTimer() {
	p.timerMutex.Lock()
	p.timer = nil
	p.timerMutex.Unlock()

	if p.eventBus == nil {
		return
	}

	p.mu.Lock()
	if p.attemptRunning || p.attemptStopped || time.Now().Before(p.nextAttemptAt) || !p.trackerDirtyLocked() {
		p.mu.Unlock()
		return
	}
	p.attemptRunning = true
	p.attemptGen = p.generation
	gen := p.generation
	if p.watchdog != nil {
		p.watchdog.Stop()
	}
	p.watchdog = time.AfterFunc(dirtyRestartWatchdog, func() {
		p.watchdogFire(gen)
	})
	p.mu.Unlock()

	p.emitDirtyState(events.EventTypes.RESTART, p.snapshot())

	// The RESTART listener is synchronous and reports completion through
	// RestartFinished before the emit returns. If it did not (no listener
	// registered), release the attempt instead of keeping it wedged.
	p.releaseUnclaimedAttempt(gen)
}

// releaseUnclaimedAttempt clears an attempt nobody claimed, leaving the
// tracker untouched.
func (p *DirtyDataService) releaseUnclaimedAttempt(gen uint64) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.attemptRunning || p.attemptGen != gen {
		return
	}
	p.attemptRunning = false
	if p.watchdog != nil {
		p.watchdog.Stop()
		p.watchdog = nil
	}
}

// RestartFinished is the completion handshake of a restart attempt. It
// decides what happens next from the attempt outcome and whether new dirty
// data arrived meanwhile:
//   - success and no new data: clear the tracker;
//   - success but new data: keep it and debounce one more attempt;
//   - failure: keep the tracker, retry with backoff, and after
//     dirtyRestartMaxAttempts give up (the tracker stays dirty and visible).
func (p *DirtyDataService) RestartFinished(err error) {
	var (
		clear   bool
		retryIn time.Duration
		giveUp  bool
	)

	p.mu.Lock()
	if !p.attemptRunning {
		p.mu.Unlock()
		return
	}
	p.attemptRunning = false
	if p.watchdog != nil {
		p.watchdog.Stop()
		p.watchdog = nil
	}
	newDirty := p.generation != p.attemptGen

	switch {
	case err == nil && !newDirty:
		p.attemptFailures = 0
		p.nextAttemptAt = time.Time{}
		p.dataDirtyTracker = dto.DataDirtyTracker{}
		clear = true
	case err == nil:
		// New dirty data landed while the attempt ran: keep it and let
		// the normal debounce coalesce one more restart.
		p.attemptFailures = 0
		p.nextAttemptAt = time.Time{}
		retryIn = dirtyRestartDebounce
	default:
		p.attemptFailures++
		if p.attemptFailures >= dirtyRestartMaxAttempts {
			p.attemptStopped = true
			giveUp = true
		} else {
			retryIn = dirtyRestartBackoff(p.attemptFailures)
			p.nextAttemptAt = time.Now().Add(retryIn)
		}
	}
	p.mu.Unlock()

	switch {
	case clear:
		// No event arrived during the attempt, so no timer can be armed
		// here: the attempt's own timer was consumed when it fired.
		p.emitDirtyState(events.EventTypes.CLEAN, dto.DataDirtyTracker{})
	case retryIn > 0:
		p.startTimerAfter(retryIn)
	case giveUp:
		p.reportRestartGiveUp(err)
	}
}

// watchdogFire force-finishes an attempt that never reported completion and
// stops further retries.
func (p *DirtyDataService) watchdogFire(gen uint64) {
	p.mu.Lock()
	if !p.attemptRunning || p.attemptGen != gen {
		p.mu.Unlock()
		return
	}
	p.attemptRunning = false
	p.watchdog = nil
	p.attemptStopped = true
	p.mu.Unlock()

	p.reportRestartGiveUp(errors.New("restart attempt did not complete within " + dirtyRestartWatchdog.String()))
}

// reportRestartGiveUp surfaces a permanent restart failure: the tracker
// stays dirty and a Home Assistant error event informs the user.
func (p *DirtyDataService) reportRestartGiveUp(cause error) {
	slog.ErrorContext(p.ctx, "Giving up restarting Samba after repeated failures; dirty data stays tracked",
		"attempts", dirtyRestartMaxAttempts, "err", cause)
	if p.eventBus == nil {
		return
	}
	p.eventBus.EmitHomeAssistant(events.HomeAssistantEvent{
		Type: events.EventTypes.ERROR,
		Error: &dto.ErrorDataModel{
			Title:  "Samba restart failed",
			Detail: "SRAT could not restart Samba after repeated attempts. The pending configuration stays unsaved until Samba can be restarted; check the add-on logs.",
		},
	})
}

// stopTimer stops the debounce timer, if armed.
func (p *DirtyDataService) stopTimer() {
	p.timerMutex.Lock()
	defer p.timerMutex.Unlock()
	if p.timer != nil {
		p.timer.Stop()
		p.timer = nil
	}
}

// markDirty applies mutate to the tracker, records a new generation and
// re-arms the debounce timer. A fresh change also re-arms a service that
// gave up after repeated failures: it gets one more bounded attempt.
func (p *DirtyDataService) markDirty(mutate func(*dto.DataDirtyTracker)) {
	p.mu.Lock()
	mutate(&p.dataDirtyTracker)
	p.generation++
	p.attemptStopped = false
	p.mu.Unlock()
	p.startTimer()
}

func (p *DirtyDataService) setDirtyShares() {
	p.markDirty(func(t *dto.DataDirtyTracker) { t.Shares = true })
}

func (p *DirtyDataService) setDirtyUsers() {
	p.markDirty(func(t *dto.DataDirtyTracker) { t.Users = true })
	slog.DebugContext(p.ctx, "DirtyDataService setDirtyUsers triggered", "tracker", p.snapshot())
}

func (p *DirtyDataService) setDirtySettings() {
	p.markDirty(func(t *dto.DataDirtyTracker) { t.Settings = true })
}

// setDirtyAppConfig only records the tracker: AppConfig is broadcast but
// never triggers a Samba restart.
func (p *DirtyDataService) setDirtyAppConfig() {
	p.mu.Lock()
	p.dataDirtyTracker.AppConfig = true
	p.mu.Unlock()
}

// GetDirtyDataTracker returns the dirty data tracker. While a restart attempt
// is in flight or the service gave up after repeated failures it does not
// re-arm the timer (#840).
func (p *DirtyDataService) GetDirtyDataTracker() dto.DataDirtyTracker {
	p.mu.Lock()
	canArm := !p.attemptRunning && !p.attemptStopped && p.trackerDirtyLocked()
	tracker := p.dataDirtyTracker
	p.mu.Unlock()
	if canArm && !p.IsTimerRunning() {
		p.startTimer()
	}
	return tracker
}

// resetIfIdle clears the tracker unless a restart attempt is in flight,
// reporting whether it did. p.mu is taken inside.
func (p *DirtyDataService) resetIfIdle() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.attemptRunning {
		return false
	}
	p.dataDirtyTracker = dto.DataDirtyTracker{}
	return true
}

// Reset all dirty status to false
func (p *DirtyDataService) resetDirtyStatus() {
	p.mu.Lock()
	p.dataDirtyTracker = dto.DataDirtyTracker{}
	p.mu.Unlock()
	p.stopTimer()
	// Emit clean tracker so Broadcaster can update its deduplication hash
	// and heartbeat correctly reflects clean state. Without this, the next
	// dirty with same hash (e.g. users:true) would be deduplicated and
	// never broadcast (see #1011).
	p.emitDirtyState(events.EventTypes.CLEAN, dto.DataDirtyTracker{})
}

func (p *DirtyDataService) ResetDirtyDataTracker() {
	p.resetDirtyStatus()
}

// check if timer is running
func (p *DirtyDataService) IsTimerRunning() bool {
	p.timerMutex.Lock()
	defer p.timerMutex.Unlock()
	return p.timer != nil
}

func (p *DirtyDataService) IsClean() bool {
	p.mu.Lock()
	t := p.dataDirtyTracker
	p.mu.Unlock()
	return !t.Shares && !t.Users && !t.Settings && !t.AppConfig && !p.IsTimerRunning()
}
