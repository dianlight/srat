package service

import (
	"bytes"
	"context"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/internal/ctxkeys"
	"github.com/ovechkin-dm/mockio/v2/matchers"
	"github.com/ovechkin-dm/mockio/v2/mock"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"
	"gitlab.com/tozd/go/errors"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
)

type DirtyDataServiceTestSuite struct {
	suite.Suite
	dirtyDataService DirtyDataServiceInterface
	eventBus         events.EventBusInterface
	ctx              context.Context
	cancel           context.CancelFunc
	app              *fxtest.App
}

func TestDirtyDataServiceTestSuite(t *testing.T) {
	suite.Run(t, new(DirtyDataServiceTestSuite))
}

func TestAppConfigOptionKeys(t *testing.T) {
	tests := []struct {
		name     string
		config   *dto.AppConfigUpdateRequest
		expected []string
	}{
		{"nil config", nil, nil},
		{"nil options", &dto.AppConfigUpdateRequest{}, nil},
		{"sorted keys", &dto.AppConfigUpdateRequest{Options: map[string]any{"workgroup": "w", "password": "p", "log_level": "d"}}, []string{"log_level", "password", "workgroup"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.expected, appConfigOptionKeys(tt.config))
		})
	}
}

func (suite *DirtyDataServiceTestSuite) TestIsCleanInitialState() {
	// After reset, all flags are false and timer is nil, so IsClean should be true
	suite.dirtyDataService.ResetDirtyDataTracker()
	suite.True(suite.dirtyDataService.IsClean())
}

func (suite *DirtyDataServiceTestSuite) TestIsCleanWithDirtyShares() {
	suite.dirtyDataService.ResetDirtyDataTracker()
	_ = suite.eventBus.EmitShare(events.ShareEvent{Share: &dto.SharedResource{Name: "testshare"}})
	suite.False(suite.dirtyDataService.IsClean())
}

func (suite *DirtyDataServiceTestSuite) TestIsCleanWithDirtyUsers() {
	suite.dirtyDataService.ResetDirtyDataTracker()
	suite.eventBus.EmitUser(events.UserEvent{User: &dto.User{}})
	suite.False(suite.dirtyDataService.IsClean())
}

func (suite *DirtyDataServiceTestSuite) TestIsCleanWithDirtySettings() {
	suite.dirtyDataService.ResetDirtyDataTracker()
	suite.eventBus.EmitSetting(events.SettingEvent{Setting: &dto.Settings{}})
	suite.False(suite.dirtyDataService.IsClean())
}

func (suite *DirtyDataServiceTestSuite) TestIsCleanWithMultipleDirtyFlags() {
	suite.dirtyDataService.ResetDirtyDataTracker()
	_ = suite.eventBus.EmitShare(events.ShareEvent{Share: &dto.SharedResource{Name: "testshare"}})
	suite.eventBus.EmitUser(events.UserEvent{User: &dto.User{}})
	suite.False(suite.dirtyDataService.IsClean())
}

func (suite *DirtyDataServiceTestSuite) TestIsCleanAfterReset() {
	suite.dirtyDataService.ResetDirtyDataTracker()
	_ = suite.eventBus.EmitShare(events.ShareEvent{Share: &dto.SharedResource{Name: "testshare"}})
	suite.False(suite.dirtyDataService.IsClean())
	suite.dirtyDataService.ResetDirtyDataTracker()
	suite.True(suite.dirtyDataService.IsClean())
}

func (suite *DirtyDataServiceTestSuite) SetupTest() {
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) {
				return context.WithCancel(context.WithValue(context.Background(), ctxkeys.WaitGroup, &sync.WaitGroup{}))
			},
			NewDirtyDataService,
			events.NewEventBus,
		),
		fx.Populate(&suite.dirtyDataService),
		fx.Populate(&suite.eventBus),
		fx.Populate(&suite.ctx),
		fx.Populate(&suite.cancel),
	)
	suite.app.RequireStart()
}

func (suite *DirtyDataServiceTestSuite) TearDownTest() {
	suite.cancel()
	suite.ctx.Value(ctxkeys.WaitGroup).(*sync.WaitGroup).Wait()
	suite.app.RequireStop()
}

func (suite *DirtyDataServiceTestSuite) TestNewDirtyDataService() {
	suite.NotNil(suite.dirtyDataService)
	suite.Equal(dto.DataDirtyTracker{
		Shares:    true,
		Users:     true,
		Settings:  true,
		AppConfig: false,
	}, suite.dirtyDataService.GetDirtyDataTracker())
}

func (suite *DirtyDataServiceTestSuite) TestSetDirtyShares() {
	suite.dirtyDataService.ResetDirtyDataTracker()
	_ = suite.eventBus.EmitShare(events.ShareEvent{Share: &dto.SharedResource{Name: "testshare"}})
	//time.Sleep(500 * time.Millisecond)
	tracker := suite.dirtyDataService.GetDirtyDataTracker()
	suite.True(tracker.Shares)
	suite.False(tracker.Users)
	suite.False(tracker.Settings)
	suite.True(suite.dirtyDataService.IsTimerRunning())
}

func (suite *DirtyDataServiceTestSuite) TestSetDirtyUsers() {
	suite.dirtyDataService.ResetDirtyDataTracker()
	suite.eventBus.EmitUser(events.UserEvent{User: &dto.User{}})
	tracker := suite.dirtyDataService.GetDirtyDataTracker()
	suite.False(tracker.Shares)
	suite.True(tracker.Users)
	suite.False(tracker.Settings)
	suite.True(suite.dirtyDataService.IsTimerRunning())

}

func (suite *DirtyDataServiceTestSuite) TestSetDirtySettings() {
	suite.dirtyDataService.ResetDirtyDataTracker()
	suite.eventBus.EmitSetting(events.SettingEvent{Setting: &dto.Settings{}})
	tracker := suite.dirtyDataService.GetDirtyDataTracker()
	suite.False(tracker.Shares)
	suite.False(tracker.Users)
	suite.True(tracker.Settings)
	suite.True(suite.dirtyDataService.IsTimerRunning())

}

func (suite *DirtyDataServiceTestSuite) TestSetDirtyAppConfig() {
	suite.dirtyDataService.ResetDirtyDataTracker()
	suite.eventBus.EmitAppConfig(events.AppConfigEvent{Config: &dto.AppConfigUpdateRequest{Options: map[string]any{"log_level": "debug"}}})

	tracker := suite.dirtyDataService.GetDirtyDataTracker()
	suite.False(tracker.Shares)
	suite.False(tracker.Users)
	suite.False(tracker.Settings)
	suite.True(tracker.AppConfig)
	suite.False(suite.dirtyDataService.IsTimerRunning())
	suite.False(suite.dirtyDataService.IsClean())
}

// TestSetDirtyAppConfigDoesNotLogOptionValues verifies the task 031 audit
// fix: AppConfig options arrive as an arbitrary user-controlled map that may
// contain credentials (e.g. the addon password), so only the changed option
// names may reach the logs — never the values. The bus dispatches
// synchronously, so no polling is needed after EmitAppConfig.
func (suite *DirtyDataServiceTestSuite) TestSetDirtyAppConfigDoesNotLogOptionValues() {
	var buf bytes.Buffer
	oldDefault := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	suite.T().Cleanup(func() { slog.SetDefault(oldDefault) })

	const secretValue = "s3cr3t-appconfig-031"
	suite.eventBus.EmitAppConfig(events.AppConfigEvent{Config: &dto.AppConfigUpdateRequest{
		Options: map[string]any{"password": secretValue, "log_level": "debug"},
	}})

	logs := buf.String()
	suite.NotContains(logs, secretValue, "addon option values must not reach logs")
	suite.Contains(logs, "password", "changed option names should still be logged for debuggability")
}

func (suite *DirtyDataServiceTestSuite) TestResetDirtyStatus_EmitsCleanTracker() {
	suite.dirtyDataService.ResetDirtyDataTracker()
	suite.eventBus.EmitUser(events.UserEvent{User: &dto.User{}})

	var captured []events.DirtyDataEvent
	unsub := suite.eventBus.OnDirtyData(func(_ context.Context, e events.DirtyDataEvent) errors.E {
		captured = append(captured, e)
		return nil
	})
	defer unsub()

	suite.dirtyDataService.ResetDirtyDataTracker()

	suite.NotEmpty(captured)
	last := captured[len(captured)-1]
	suite.Equal(events.EventTypes.CLEAN, last.Type)
	suite.Equal(dto.DataDirtyTracker{}, last.DataDirtyTracker)
	suite.True(suite.dirtyDataService.IsClean())
	suite.False(suite.dirtyDataService.IsTimerRunning())
}

func (suite *DirtyDataServiceTestSuite) TestResetDirtyStatus_NilEventBusDoesNotPanic() {
	svc := &DirtyDataService{
		ctx:              suite.ctx,
		dataDirtyTracker: dto.DataDirtyTracker{Users: true},
		eventBus:         nil,
	}
	suite.NotPanics(func() {
		svc.ResetDirtyDataTracker()
	})
	suite.Equal(dto.DataDirtyTracker{}, svc.dataDirtyTracker)
	suite.True(svc.IsClean())
}

// TestStartTimer_EmitDoesNotHoldTimerMutex is a regression test for #1275:
// startTimer held timerMutex across the synchronous EmitDirtyData, so a
// blocking OnDirtyData handler (e.g. ServerService writing Samba configs)
// deadlocked any concurrent IsTimerRunning/GetDirtyDataTracker caller and
// self-deadlocked on stopTimer. Emitting must not block timer-state readers.
func (suite *DirtyDataServiceTestSuite) TestStartTimer_EmitDoesNotHoldTimerMutex() {
	suite.dirtyDataService.ResetDirtyDataTracker()

	release := make(chan struct{})
	unsub := suite.eventBus.OnDirtyData(func(_ context.Context, _ events.DirtyDataEvent) errors.E {
		<-release
		return nil
	})
	defer unsub()

	done := make(chan struct{})
	go func() {
		defer close(done)
		suite.eventBus.EmitUser(events.UserEvent{User: &dto.User{}})
	}()

	suite.Require().Eventually(func() bool {
		return suite.dirtyDataService.IsTimerRunning()
	}, 5*time.Second, 10*time.Millisecond, "timer must start even while an emit handler blocks")

	select {
	case <-done:
		close(release)
		suite.Fail("EmitUser returned while handler still blocked: emit holds timerMutex")
	case <-time.After(200 * time.Millisecond):
	}

	close(release)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		suite.Fail("EmitUser did not return after handler released")
	}
}

// TestTimerCallback_EmitDoesNotHoldTimerMutex covers the timer-fire path of
// #1275: the AfterFunc callback must clear timer state under lock, release,
// then emit RESTART so a slow handler cannot block IsTimerRunning callers.
func (suite *DirtyDataServiceTestSuite) TestTimerCallback_EmitDoesNotHoldTimerMutex() {
	svc := &DirtyDataService{
		ctx:              suite.ctx,
		dataDirtyTracker: dto.DataDirtyTracker{Users: true},
		eventBus:         suite.eventBus,
	}

	release := make(chan struct{})
	unsub := suite.eventBus.OnDirtyData(func(_ context.Context, e events.DirtyDataEvent) errors.E {
		if e.Type == events.EventTypes.RESTART {
			<-release
		}
		return nil
	})
	defer unsub()

	fired := make(chan struct{})
	go func() {
		defer close(fired)
		svc.fireTimer()
	}()

	// The callback must clear timer state before emitting, so readers
	// never block on a slow RESTART handler.
	suite.Require().Eventually(func() bool {
		return !svc.IsTimerRunning()
	}, 5*time.Second, 10*time.Millisecond, "fireTimer must release timerMutex before emitting RESTART")

	close(release)
	select {
	case <-fired:
	case <-time.After(5 * time.Second):
		suite.Fail("fireTimer did not return after RESTART handler released")
	}
}

func TestDirtyRestartBackoff(t *testing.T) {
	tests := []struct {
		failures int
		expected time.Duration
	}{
		{1, 30 * time.Second},
		{2, 60 * time.Second},
		{3, 120 * time.Second},
		{4, 120 * time.Second},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.expected, dirtyRestartBackoff(tt.failures), "failures=%d", tt.failures)
	}
}

// TestRestartFinished_SuccessClearsTracker: a restart attempt that reports
// success clears the tracker and leaves no timer armed.
func (suite *DirtyDataServiceTestSuite) TestRestartFinished_SuccessClearsTracker() {
	svc := suite.dirtyDataService.(*DirtyDataService)
	suite.dirtyDataService.ResetDirtyDataTracker()

	attempts := 0
	unsub := suite.eventBus.OnDirtyData(func(_ context.Context, e events.DirtyDataEvent) errors.E {
		if e.Type == events.EventTypes.RESTART {
			attempts++
			svc.RestartFinished(nil)
		}
		return nil
	})
	defer unsub()

	_ = suite.eventBus.EmitShare(events.ShareEvent{Share: &dto.SharedResource{Name: "s"}})
	svc.stopTimer()
	svc.fireTimer()

	suite.Equal(1, attempts)
	suite.Equal(dto.DataDirtyTracker{}, svc.snapshot())
	suite.False(svc.IsTimerRunning())
}

// TestRestartFinished_FailureBacksOff: a failed attempt keeps the tracker
// dirty, arms a backoff timer and is not retried immediately.
func (suite *DirtyDataServiceTestSuite) TestRestartFinished_FailureBacksOff() {
	svc := suite.dirtyDataService.(*DirtyDataService)
	suite.dirtyDataService.ResetDirtyDataTracker()

	attempts := 0
	unsub := suite.eventBus.OnDirtyData(func(_ context.Context, e events.DirtyDataEvent) errors.E {
		if e.Type == events.EventTypes.RESTART {
			attempts++
			svc.RestartFinished(errors.New("smbd restart failed"))
		}
		return nil
	})
	defer unsub()

	_ = suite.eventBus.EmitShare(events.ShareEvent{Share: &dto.SharedResource{Name: "s"}})
	svc.stopTimer()
	svc.fireTimer()

	suite.Equal(1, attempts)
	suite.True(svc.snapshot().Shares, "tracker must stay dirty after a failed attempt")
	suite.True(svc.IsTimerRunning(), "a backoff timer must be armed")
	suite.Equal(1, svc.attemptFailures)

	// Firing during the backoff window must not start another attempt.
	svc.fireTimer()
	suite.Equal(1, attempts)
}

// TestRestartFinished_GivesUpAfterMaxAttempts: after the configured failures
// the tracker stays dirty and no further attempt is armed.
func (suite *DirtyDataServiceTestSuite) TestRestartFinished_GivesUpAfterMaxAttempts() {
	svc := suite.dirtyDataService.(*DirtyDataService)
	suite.dirtyDataService.ResetDirtyDataTracker()

	_ = suite.eventBus.EmitShare(events.ShareEvent{Share: &dto.SharedResource{Name: "s"}})
	svc.stopTimer()

	for i := 0; i < dirtyRestartMaxAttempts; i++ {
		svc.mu.Lock()
		svc.attemptRunning = true
		svc.attemptGen = svc.generation
		svc.mu.Unlock()
		svc.RestartFinished(errors.New("smbd restart failed"))
	}

	suite.True(svc.attemptStopped)
	suite.True(svc.snapshot().Shares, "tracker stays dirty and visible after giving up")

	svc.stopTimer()
	suite.dirtyDataService.GetDirtyDataTracker()
	suite.False(svc.IsTimerRunning(), "a stopped service must not re-arm on health ticks")
}

// TestRestartFinished_NewDirtyDataDuringAttemptIsKept: dirty data that landed
// while the attempt ran must not be cleared by its success.
func (suite *DirtyDataServiceTestSuite) TestRestartFinished_NewDirtyDataDuringAttemptIsKept() {
	svc := suite.dirtyDataService.(*DirtyDataService)
	suite.dirtyDataService.ResetDirtyDataTracker()

	_ = suite.eventBus.EmitShare(events.ShareEvent{Share: &dto.SharedResource{Name: "first"}})
	svc.stopTimer()

	svc.mu.Lock()
	svc.attemptRunning = true
	svc.attemptGen = svc.generation
	svc.mu.Unlock()

	// A second change arrives while the attempt is still running.
	_ = suite.eventBus.EmitShare(events.ShareEvent{Share: &dto.SharedResource{Name: "second"}})

	svc.RestartFinished(nil)

	suite.True(svc.snapshot().Shares, "dirty data arrived during the attempt must be kept")
	suite.True(svc.IsTimerRunning(), "a debounced follow-up attempt must be armed")
}

// TestFireTimer_DoesNotStartSecondAttempt: firing while an attempt is in
// flight is dropped instead of starting a concurrent restart (#840).
func (suite *DirtyDataServiceTestSuite) TestFireTimer_DoesNotStartSecondAttempt() {
	svc := suite.dirtyDataService.(*DirtyDataService)
	suite.dirtyDataService.ResetDirtyDataTracker()

	attempts := 0
	unsub := suite.eventBus.OnDirtyData(func(_ context.Context, e events.DirtyDataEvent) errors.E {
		if e.Type == events.EventTypes.RESTART {
			attempts++
		}
		return nil
	})
	defer unsub()

	_ = suite.eventBus.EmitShare(events.ShareEvent{Share: &dto.SharedResource{Name: "s"}})
	svc.stopTimer()

	svc.mu.Lock()
	svc.attemptRunning = true
	svc.mu.Unlock()

	svc.fireTimer()
	suite.Equal(0, attempts)
}

// TestWatchdogFire_StopsWedgedAttempt: an attempt that never reports
// completion is force-finished and stops further retries.
func (suite *DirtyDataServiceTestSuite) TestWatchdogFire_StopsWedgedAttempt() {
	svc := suite.dirtyDataService.(*DirtyDataService)

	svc.mu.Lock()
	svc.attemptRunning = true
	svc.attemptGen = 7
	svc.mu.Unlock()

	// A stale watchdog for another attempt must not touch this one.
	svc.watchdogFire(6)
	suite.True(svc.attemptRunning)

	svc.watchdogFire(7)
	suite.False(svc.attemptRunning)
	suite.True(svc.attemptStopped)
}

// TestResetIfIdle: a CLEAN-driven reset clears the tracker when idle but
// leaves it alone while a restart attempt is in flight.
func (suite *DirtyDataServiceTestSuite) TestResetIfIdle() {
	svc := suite.dirtyDataService.(*DirtyDataService)

	_ = suite.eventBus.EmitShare(events.ShareEvent{Share: &dto.SharedResource{Name: "s"}})
	suite.True(svc.resetIfIdle())
	suite.Equal(dto.DataDirtyTracker{}, svc.snapshot())

	_ = suite.eventBus.EmitShare(events.ShareEvent{Share: &dto.SharedResource{Name: "s"}})
	svc.mu.Lock()
	svc.attemptRunning = true
	svc.mu.Unlock()

	suite.False(svc.resetIfIdle())
	suite.True(svc.snapshot().Shares)
}
