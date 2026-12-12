package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/dianlight/srat/config"
	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/server/ws"
	"github.com/dianlight/srat/service/problem"
	"github.com/dianlight/tlog"
	"github.com/teivah/broadcast"
	"gitlab.com/tozd/go/errors"
	"go.uber.org/fx"
)

type BroadcasterServiceInterface interface {
	BroadcastMessage(msg any) any
	BroadcastGuaranteedMessage(msg any) any
	ProcessWebSocketChannel(send ws.Sender)
	// GetWelcomeMessage returns the same payload sent in the WebSocket hello
	// frame. It backs GET /api/welcome so REST and WS expose identical
	// build_version and mode metadata (issue #1699).
	GetWelcomeMessage() dto.Welcome
}

type BroadcasterService struct {
	ctx                   context.Context
	state                 *dto.ContextState
	SentCounter           atomic.Uint64
	GuaranteedSentCounter atomic.Uint64
	ConnectedClients      atomic.Int32
	relay                 *broadcast.Relay[broadcastEvent]
	guaranteedRelay       *broadcast.Relay[broadcastEvent]
	haService             HomeAssistantServiceInterface
	haRootService         HaRootServiceInterface
	eventBus              events.EventBusInterface
	disks                 *dto.DiskMap
	shareService          ShareServiceInterface
	dirtyDataService      DirtyDataServiceInterface
	lastDirtyHash         atomic.Value
	haWg                  sync.WaitGroup
}

type BroadcasterServiceParams struct {
	fx.In
	Lc               fx.Lifecycle
	Ctx              context.Context
	HAService        HomeAssistantServiceInterface
	HARootService    HaRootServiceInterface
	State            *dto.ContextState
	EventBus         events.EventBusInterface
	Disks            *dto.DiskMap
	ShareService     ShareServiceInterface
	DirtyDataService DirtyDataServiceInterface `optional:"true"`
}

type broadcastEvent struct {
	ID      uint64
	Message any
}

func NewBroadcasterService(p BroadcasterServiceParams) (broker BroadcasterServiceInterface) {
	// Instantiate a broker
	b := &BroadcasterService{
		ctx:                   p.Ctx,
		relay:                 broadcast.NewRelay[broadcastEvent](),
		guaranteedRelay:       broadcast.NewRelay[broadcastEvent](),
		haService:             p.HAService,
		state:                 p.State,
		SentCounter:           atomic.Uint64{},
		GuaranteedSentCounter: atomic.Uint64{},
		haRootService:         p.HARootService,
		eventBus:              p.EventBus,
		disks:                 p.Disks,
		shareService:          p.ShareService,
		dirtyDataService:      p.DirtyDataService,
	}

	unsubscribe := b.setupEventListeners()

	p.Lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			tlog.TraceContext(ctx, "Starting BroadcasterService")
			return nil
		},
		OnStop: func(ctx context.Context) error {
			tlog.TraceContext(ctx, "Stopping BroadcasterService")
			for _, unsub := range unsubscribe {
				unsub()
			}
			b.haWg.Wait()
			return nil
		},
	})

	return b
}

func (broker *BroadcasterService) setupEventListeners() []func() {
	ret := make([]func(), 11)
	// Listen for disk events
	ret[0] = broker.eventBus.OnDisk(func(ctx context.Context, event events.DiskEvent) errors.E {
		diskID := "unknown"
		if event.Disk.Id != nil {
			diskID = *event.Disk.Id
		}
		slog.DebugContext(ctx, "BroadcasterService received Disk event", "disk", diskID)
		broker.BroadcastMessage(broker.disks.All())
		return nil
	})
	// Listen for share events
	ret[1] = broker.eventBus.OnShare(func(ctx context.Context, event events.ShareEvent) errors.E {
		slog.DebugContext(ctx, "BroadcasterService received Share event", "share", event.Share.Name)
		shares, err := broker.shareService.ListShares()
		if err != nil {
			slog.ErrorContext(ctx, "Failed to list shares for broadcasting", "error", err)
			return nil
		}
		broker.BroadcastMessage(shares)
		return nil
	})

	// Listen for mount point events
	ret[2] = broker.eventBus.OnMountPoint(func(ctx context.Context, event events.MountPointEvent) errors.E {
		slog.DebugContext(ctx, "BroadcasterService received MountPointMounted event", "mount_point", event.MountPoint.Path)
		broker.BroadcastMessage(broker.disks.All())
		return nil
	})
	ret[3] = broker.eventBus.OnDirtyData(func(ctx context.Context, dde events.DirtyDataEvent) errors.E {
		slog.DebugContext(ctx, "BroadcasterService received DirtyData event", "tracker", dde.DataDirtyTracker, "type", dde.Type)
		currentHash := hashDirtyTracker(dde.DataDirtyTracker)
		if lastHash, ok := broker.lastDirtyHash.Load().(string); ok && lastHash == currentHash {
			tlog.TraceContext(ctx, "Skipping unchanged dirty data tracker broadcast (dedup)", "tracker", dde.DataDirtyTracker, "hash", currentHash)
			return nil
		}
		broker.lastDirtyHash.Store(currentHash)
		slog.DebugContext(ctx, "Broadcasting dirty_data_tracker", "tracker", dde.DataDirtyTracker)
		broker.BroadcastMessage(dde.DataDirtyTracker)
		return nil
	})
	ret[4] = broker.eventBus.OnSmart(func(ctx context.Context, event events.SmartEvent) errors.E {
		slog.DebugContext(ctx, "BroadcasterService received SmartTestStatus event", "status", event.SmartTestStatus)
		if event.SmartTestStatus.DiskId != "" {
			broker.BroadcastMessage(event.SmartTestStatus)
		}
		return nil
	})
	ret[5] = broker.eventBus.OnHomeAssistant(func(ctx context.Context, event events.HomeAssistantEvent) errors.E {
		if event.Type != events.EventTypes.ERROR {
			return nil
		}
		slog.DebugContext(ctx, "BroadcasterService received Error event", "error", event.Error)
		broker.BroadcastMessage(event.Error)
		return nil
	})
	ret[6] = broker.eventBus.OnAppConfig(func(ctx context.Context, event events.AppConfigEvent) errors.E {
		slog.DebugContext(ctx, "BroadcasterService received AppConfig event", "path", event.Path, "hash", event.Hash)
		broker.BroadcastMessage(dto.AppConfigChangedNotification{
			Path: event.Path,
			Hash: event.Hash,
		})
		return nil
	})
	ret[7] = broker.eventBus.OnCommandExecution(func(ctx context.Context, event events.CommandExecutionEvent) errors.E {
		tlog.TraceContext(ctx, "BroadcasterService received CommandExecution event", "type", event.Type, "message_type", fmt.Sprintf("%T", event.Message), "message", event.Message)
		broker.BroadcastMessage(event.Message)
		return nil
	})
	ret[8] = broker.eventBus.OnFilesystemTask(func(ctx context.Context, event events.FilesystemTaskEvent) errors.E {
		if event.Task == nil {
			return nil
		}
		tlog.TraceContext(ctx, "BroadcasterService received FilesystemTask event", "operation", event.Task.Operation, "status", event.Task.Status, "device", event.Task.Device)
		broker.BroadcastMessage(*event.Task)
		return nil
	})
	ret[9] = broker.eventBus.OnProblem(func(ctx context.Context, event events.ProblemEvent) errors.E {
		if event.Problem == nil {
			return nil
		}
		problemSnapshot := *event.Problem
		// REMOVE events carry the pre-delete snapshot, which still reads as
		// active (for example status "created"). The WS frame has no separate
		// lifecycle field, so mark the snapshot terminal before broadcasting.
		// Otherwise dashboard cards, bell badges and toasts stay alive after a
		// dismissal until a full reload (issue #1526).
		if event.Type == events.EventTypes.REMOVE {
			problemSnapshot.Status = dto.ProblemLifecycleStatuses.PROBLEMLIFECYCLESTATUSDELETED
		}
		slog.DebugContext(ctx, "BroadcasterService received Problem event", "problem_key", problemSnapshot.ProblemKey, "status", problemSnapshot.Status, "event_type", event.Type)
		broker.BroadcastMessage(problemSnapshot)
		// Problem-to-repair WS parity (issue #1301): every problem lifecycle
		// transition also emits a repair_command frame so REST mutations via
		// PUT /api/problems/* converge on both surfaces. Repair-originated
		// mutations therefore yield a duplicate repair frame (one from
		// RepairService, one from this mirror); both carry the same RepairID
		// and satisfy the 1:1 parity assertion. Best-effort: invalid mirrors
		// are skipped and never fail the primary problem broadcast.
		action := dto.RepairCommandActionUpsert
		if event.Type == events.EventTypes.REMOVE {
			action = dto.RepairCommandActionDelete
		}
		cmd := problem.BuildCommandFromProblem(event.Problem, action)
		if strings.TrimSpace(cmd.RepairID) == "" {
			return nil
		}
		if err := cmd.Validate(); err != nil {
			slog.DebugContext(ctx, "Skipping invalid problem-to-repair mirror", "problem_key", event.Problem.ProblemKey, "error", err)
			return nil
		}
		broker.BroadcastMessage(cmd)
		return nil
	})
	ret[10] = broker.eventBus.OnRcloneTask(func(ctx context.Context, event events.RcloneTaskEvent) errors.E {
		if event.Task == nil {
			return nil
		}
		tlog.TraceContext(ctx, "BroadcasterService received RcloneTask event", "operation", event.Task.Operation, "status", event.Task.Status, "target_id", event.Task.TargetID)
		broker.BroadcastMessage(*event.Task)
		return nil
	})

	return ret
}

func (broker *BroadcasterService) BroadcastMessage(msg any) any {
	if msg == nil {
		tlog.WarnContext(broker.ctx, "Attempted to broadcast nil message")
		return nil
	}

	if reflect.ValueOf(msg).Kind() == reflect.Pointer {
		if reflect.ValueOf(msg).IsNil() {
			tlog.WarnContext(broker.ctx, "Attempted to broadcast nil pointer message", "type", fmt.Sprintf("%T", msg))
			return msg
		}
	}

	msg = dto.SanitizeWebEventData(msg)

	if _, ok := msg.(dto.HealthPing); !ok {
		tlog.TraceContext(broker.ctx, "Queued Message", "type", fmt.Sprintf("%T", msg), "msg", msg)
	}
	defer broker.SentCounter.Add(1)
	broker.relay.Broadcast(broadcastEvent{ID: broker.SentCounter.Load(), Message: msg})

	// Send to Home Assistant if in secure mode
	broker.haWg.Go(func() { broker.sendToHomeAssistant(msg) })

	return msg
}

// BroadcastGuaranteedMessage broadcasts a message over the guaranteed-delivery relay.
// The dedicated relay has a larger listener buffer (100 vs 5), making it resistant to
// overflow during bursty event sequences such as Samba restarts.
// This should be used for critical messages that must not be silently dropped
// (e.g., mDNS register/unregister notifications).
func (broker *BroadcasterService) BroadcastGuaranteedMessage(msg any) any {
	if msg == nil {
		tlog.WarnContext(broker.ctx, "Attempted to broadcast nil guaranteed message")
		return nil
	}

	if reflect.ValueOf(msg).Kind() == reflect.Pointer {
		if reflect.ValueOf(msg).IsNil() {
			tlog.WarnContext(broker.ctx, "Attempted to broadcast nil pointer guaranteed message", "type", fmt.Sprintf("%T", msg))
			return msg
		}
	}

	msg = dto.SanitizeWebEventData(msg)

	tlog.TraceContext(broker.ctx, "Queued Guaranteed Message", "type", fmt.Sprintf("%T", msg), "msg", msg)
	defer broker.GuaranteedSentCounter.Add(1)
	broker.guaranteedRelay.Broadcast(broadcastEvent{ID: broker.GuaranteedSentCounter.Load(), Message: msg})
	return msg
}

func (broker *BroadcasterService) sendToHomeAssistant(msg any) {
	defer func() {
		if r := recover(); r != nil {
			slog.ErrorContext(broker.ctx, "Panic in sendToHomeAssistant", "panic", r)
		}
	}()

	if broker.haService == nil || !broker.state.HACoreReady {
		return
	}

	// Handle different message types
	switch v := msg.(type) {
	case *[]*dto.Disk:
		if err := broker.haService.SendDiskEntities(v); err != nil {
			slog.WarnContext(broker.ctx, "Failed to send disk entities to Home Assistant", "error", err)
		}
		if err := broker.haService.SendVolumeStatusEntity(v); err != nil {
			slog.WarnContext(broker.ctx, "Failed to send volume status entity to Home Assistant", "error", err)
		}
	case []*dto.Disk:
		if err := broker.haService.SendDiskEntities(&v); err != nil {
			slog.WarnContext(broker.ctx, "Failed to send disk entities to Home Assistant", "error", err)
		}
		if err := broker.haService.SendVolumeStatusEntity(&v); err != nil {
			slog.WarnContext(broker.ctx, "Failed to send volume status entity to Home Assistant", "error", err)
		}
	case *dto.DiskHealth:
		if err := broker.haService.SendDiskHealthEntities(v); err != nil {
			slog.WarnContext(broker.ctx, "Failed to send disk health entities to Home Assistant", "error", err)
		}
	case dto.DiskHealth:
		if err := broker.haService.SendDiskHealthEntities(&v); err != nil {
			slog.WarnContext(broker.ctx, "Failed to send disk health entities to Home Assistant", "error", err)
		}
	case *dto.SambaStatus:
		if err := broker.haService.SendSambaStatusEntity(v); err != nil {
			slog.WarnContext(broker.ctx, "Failed to send samba status entity to Home Assistant", "error", err)
		}
	case dto.SambaStatus:
		if err := broker.haService.SendSambaStatusEntity(&v); err != nil {
			slog.WarnContext(broker.ctx, "Failed to send samba status entity to Home Assistant", "error", err)
		}
	case *dto.ServerProcessStatus:
		if err := broker.haService.SendSambaProcessStatusEntity(v); err != nil {
			slog.WarnContext(broker.ctx, "Failed to send samba process status entity to Home Assistant", "error", err)
		}
	case dto.ServerProcessStatus:
		if err := broker.haService.SendSambaProcessStatusEntity(&v); err != nil {
			slog.WarnContext(broker.ctx, "Failed to send samba process status entity to Home Assistant", "error", err)
		}
	default:
		tlog.TraceContext(broker.ctx, "Skipping Home Assistant entity update for unsupported message type", "type", fmt.Sprintf("%T", msg), "msg", msg)
	}
}

// ProcessWebSocketChannel processes a WebSocket connection for real-time events.
// It filters out Home Assistant-specific events that should not be sent to web clients
// and only sends events that are registered with the WebSocket system.
func (broker *BroadcasterService) ProcessWebSocketChannel(send ws.Sender) {
	broker.ConnectedClients.Add(1)
	defer broker.ConnectedClients.Add(-1)

	listener := broker.relay.Listener(5)
	defer listener.Close()

	// Create a second listener on the guaranteed-delivery relay with a much larger buffer
	guaranteedListener := broker.guaranteedRelay.Listener(100)
	defer guaranteedListener.Close()

	slog.DebugContext(broker.ctx, "WebSocket Connected client", "actual clients", broker.ConnectedClients.Load())

	// Send welcome message
	err := send(ws.Message{
		ID:   0,
		Data: broker.createWelcomeMessage(),
	})
	if err != nil {
		slog.WarnContext(broker.ctx, "Error sending welcome message to SSE client", "err", err)
	}

	// Send a volumes snapshot so freshly connected clients (e.g. the Home
	// Assistant component) can materialize disk/partition sensors without
	// waiting for a mount/unmount transition (issue #1263).
	if disks := broker.disks.All(); len(disks) > 0 {
		broker.dispatchEvent(send, broadcastEvent{Message: disks})
	}

	// Send current shares snapshot on connect so clients don't wait for a share mutation.
	if broker.shareService != nil {
		shares, shareErr := broker.shareService.ListShares()
		if shareErr != nil {
			slog.WarnContext(broker.ctx, "Error listing shares for websocket connect snapshot", "err", shareErr)
		} else {
			// ListShares returns a nil slice when there are no shares; normalize it so
			// clients still receive the (empty) snapshot instead of holding stale state.
			if shares == nil {
				shares = []dto.SharedResource{}
			}
			broker.dispatchEvent(send, broadcastEvent{Message: shares})
		}
	}

	// Send dirty tracker snapshot on connect if available.
	if broker.dirtyDataService != nil {
		broker.dispatchEvent(send, broadcastEvent{Message: broker.dirtyDataService.GetDirtyDataTracker()})
	}

	for {
		select {
		case <-broker.ctx.Done():
			slog.InfoContext(broker.ctx, "WebSocket Process Closed", "err", broker.ctx.Err(), "active clients", broker.ConnectedClients.Load())
			return
		case event := <-listener.Ch():
			broker.dispatchEvent(send, event)
		case event := <-guaranteedListener.Ch():
			slog.InfoContext(broker.ctx, "DEBUG: Guaranteed relay received event",
				"event_id", event.ID,
				"event_type", fmt.Sprintf("%T", event.Message),
				"msg", fmt.Sprintf("%+v", event.Message))
			broker.dispatchEvent(send, event)
		}
	}
}

// dispatchEvent sends a single broadcast event to the WebSocket client if it is
// a valid WebSocket-visible event type.
func (broker *BroadcasterService) dispatchEvent(send ws.Sender, event broadcastEvent) {
	if dto.WebEventMap.IsValidEvent(event.Message) {
		err := send(ws.Message{
			ID:   int(event.ID),
			Data: event.Message,
		})
		if err != nil {
			if !strings.Contains(err.Error(), ": broken pipe") && !strings.Contains(err.Error(), "websocket: close sent") {
				slog.DebugContext(broker.ctx, "Error sending event to client",
					"event_id", event.ID,
					"event_type", fmt.Sprintf("%T", event.Message),
					"err", err,
					"active_clients", broker.ConnectedClients.Load())
			}
			return
		}
		tlog.TraceContext(broker.ctx, "Successfully dispatched event to WS client",
			"event_id", event.ID,
			"event_type", fmt.Sprintf("%T", event.Message))
	} else {
		slog.DebugContext(broker.ctx, "Event filtered out (not valid WS event)",
			"event_id", event.ID,
			"event_type", fmt.Sprintf("%T", event.Message))
	}
}

func (broker *BroadcasterService) createWelcomeMessage() dto.Welcome {
	welcomeMsg := dto.Welcome{
		Message:         "Welcome to SRAT WebSocket",
		ActiveClients:   broker.ConnectedClients.Load(),
		SupportedEvents: dto.WebEventTypes.All(),
		UpdateChannel:   broker.state.UpdateChannel.String(),
		ReadOnly:        broker.state.ReadOnlyMode,
		SecureMode:      broker.state.SecureMode,
		BuildVersion:    config.BuildVersion(),
		ProtectedMode:   broker.state.ProtectedMode,
		StartTime:       broker.state.StartTime.Unix(),
	}

	// Get machine_id from ha_root service if available
	if broker.haRootService != nil {
		sysInfo, err := broker.haRootService.GetSystemInfo()
		if err != nil {
			slog.DebugContext(broker.ctx, "Error getting system info for machine_id", "err", err)
			welcomeMsg.MachineId = nil
		} else if sysInfo != nil && sysInfo.MachineId != nil {
			welcomeMsg.MachineId = sysInfo.MachineId
		}
	}
	return welcomeMsg
}

// GetWelcomeMessage returns the same payload that is sent in the WS hello
// frame, so REST /api/welcome mirrors WS metadata (issue #1699).
func (broker *BroadcasterService) GetWelcomeMessage() dto.Welcome {
	return broker.createWelcomeMessage()
}

func hashDirtyTracker(tracker dto.DataDirtyTracker) string {
	payload, err := json.Marshal(tracker)
	if err != nil {
		return fmt.Sprintf("fallback:%v", tracker)
	}
	hash := sha256.Sum256(payload)
	return fmt.Sprintf("%x", hash)
}
