package service

import (
	"context"
	"testing"
	"time"

	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/server/ws"
	"github.com/ovechkin-dm/mockio/v2/matchers"
	"github.com/ovechkin-dm/mockio/v2/mock"
	"github.com/stretchr/testify/assert"
	"github.com/teivah/broadcast"
	"gitlab.com/tozd/go/errors"
)

func TestBroadcasterDirtyDataDedupe_BroadcastsOnlyOnChange(t *testing.T) {
	ctx := t.Context()

	eventBus := events.NewEventBus(ctx)
	b := &BroadcasterService{
		ctx:      ctx,
		relay:    broadcast.NewRelay[broadcastEvent](),
		eventBus: eventBus,
		disks:    dto.NewDiskMap(),
		state:    &dto.ContextState{},
	}

	unsub := b.setupEventListeners()
	defer func() {
		for _, fn := range unsub {
			fn()
		}
	}()

	listener := b.relay.Listener(10)
	defer listener.Close()

	tracker := dto.DataDirtyTracker{Users: true, Shares: false, Settings: true}
	eventBus.EmitDirtyData(events.DirtyDataEvent{Type: events.EventTypes.UPDATE, DataDirtyTracker: tracker})
	eventBus.EmitDirtyData(events.DirtyDataEvent{Type: events.EventTypes.UPDATE, DataDirtyTracker: tracker})
	eventBus.EmitDirtyData(events.DirtyDataEvent{Type: events.EventTypes.UPDATE, DataDirtyTracker: dto.DataDirtyTracker{Users: true, Shares: true, Settings: true}})

	received := 0
	timeout := time.After(250 * time.Millisecond)
	for {
		select {
		case <-listener.Ch():
			received++
		case <-timeout:
			assert.Equal(t, 2, received)
			return
		}
	}
}

// TestBroadcasterSetupEventListeners_CoversAllEventTypes verifies that every
// production listener registered by setupEventListeners broadcasts a message
// when its matching event is emitted on the event bus.
func TestBroadcasterSetupEventListeners_CoversAllEventTypes(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ctrl := mock.NewMockController(t)
	shareService := mock.Mock[ShareServiceInterface](ctrl)
	shareName := "media"
	shares := []dto.SharedResource{{Name: shareName}}
	mock.When(shareService.ListShares()).ThenReturn(shares, nil)

	eventBus := events.NewEventBus(ctx)
	b := &BroadcasterService{
		ctx:          ctx,
		relay:        broadcast.NewRelay[broadcastEvent](),
		eventBus:     eventBus,
		disks:        dto.NewDiskMap(),
		state:        &dto.ContextState{},
		shareService: shareService,
	}

	unsub := b.setupEventListeners()
	defer func() {
		for _, fn := range unsub {
			fn()
		}
	}()

	listener := b.relay.Listener(64)
	defer listener.Close()

	// Drain helper: wait for exactly one broadcast within the timeout.
	expectBroadcast := func(desc string) {
		t.Helper()
		timeout := time.After(250 * time.Millisecond)
		select {
		case <-listener.Ch():
		case <-timeout:
			t.Fatalf("expected broadcast for %s", desc)
		}
	}
	expectNoBroadcast := func(desc string) {
		t.Helper()
		timeout := time.After(80 * time.Millisecond)
		select {
		case msg := <-listener.Ch():
			t.Fatalf("unexpected broadcast for %s: %#v", desc, msg)
		case <-timeout:
		}
	}

	// 1. Disk event -> disks snapshot
	diskID := "disk-1"
	_ = b.disks.AddOrUpdate(&dto.Disk{Id: &diskID})
	_ = eventBus.EmitDisk(events.DiskEvent{Event: events.Event{Type: events.EventTypes.UPDATE}, Disk: &dto.Disk{Id: &diskID}})
	expectBroadcast("disk")

	// 2. Share event -> share list from shareService
	_ = eventBus.EmitShare(events.ShareEvent{Event: events.Event{Type: events.EventTypes.UPDATE}, Share: &dto.SharedResource{Name: shareName}})
	expectBroadcast("share")

	// 3. MountPoint event -> disks snapshot
	_ = eventBus.EmitMountPoint(events.MountPointEvent{Event: events.Event{Type: events.EventTypes.UPDATE}, MountPoint: &dto.MountPointData{Path: "/mnt/test"}})
	expectBroadcast("mount point")

	// 4. Smart event with DiskId set -> SmartTestStatus broadcast
	eventBus.EmitSmart(events.SmartEvent{Event: events.Event{Type: events.EventTypes.UPDATE}, SmartTestStatus: dto.SmartTestStatus{DiskId: "disk-1", Running: true, Status: "running"}})
	expectBroadcast("smart test status")

	// 5. Smart event with empty DiskId -> no broadcast
	eventBus.EmitSmart(events.SmartEvent{Event: events.Event{Type: events.EventTypes.UPDATE}})
	expectNoBroadcast("smart without disk id")

	// 6. HomeAssistant event of ERROR type -> error broadcast
	eventBus.EmitHomeAssistant(events.HomeAssistantEvent{Event: events.Event{Type: events.EventTypes.ERROR}, Error: &dto.ErrorDataModel{Title: "boom"}})
	expectBroadcast("home assistant error")

	// 7. HomeAssistant event of non-ERROR type -> no broadcast
	eventBus.EmitHomeAssistant(events.HomeAssistantEvent{Event: events.Event{Type: events.EventTypes.UPDATE}})
	expectNoBroadcast("home assistant non-error")

	// 8. AppConfig event -> AppConfigChangedNotification broadcast
	eventBus.EmitAppConfig(events.AppConfigEvent{Event: events.Event{Type: events.EventTypes.UPDATE}, Path: "/data/options.json", Hash: "abc123"})
	expectBroadcast("app config")

	// 9. CommandExecution event -> notification broadcast
	eventBus.EmitCommandExecution(events.CommandExecutionEvent{Event: events.Event{Type: events.EventTypes.UPDATE}, Message: &dto.CommandStartedNotification{ExecutionID: "exec-1", CommandID: "cmd-1", Command: "smbd", StartedAt: 1}})
	expectBroadcast("command execution")

	// 10. FilesystemTask event with Task set -> task broadcast
	eventBus.EmitFilesystemTask(events.FilesystemTaskEvent{Event: events.Event{Type: events.EventTypes.UPDATE}, Task: &dto.FilesystemTask{Device: "sda1", Operation: "check", Status: "running"}})
	expectBroadcast("filesystem task")

	// 11. FilesystemTask event with nil Task -> no broadcast
	eventBus.EmitFilesystemTask(events.FilesystemTaskEvent{Event: events.Event{Type: events.EventTypes.UPDATE}})
	expectNoBroadcast("filesystem task nil")

	// 12. Problem event with Problem set -> problem + repair_command broadcasts (issue #1301 parity)
	eventBus.EmitProblem(events.ProblemEvent{Event: events.Event{Type: events.EventTypes.UPDATE}, Problem: &dto.Problem{ProblemKey: "test-problem", Title: "Test"}})
	expectBroadcast("problem")
	timeout := time.After(250 * time.Millisecond)
	select {
	case msg := <-listener.Ch():
		cmd, ok := msg.Message.(dto.RepairCommandMessage)
		if !ok {
			t.Fatalf("expected repair_command mirror for problem, got %T", msg.Message)
		}
		assert.Equal(t, "test-problem", cmd.RepairID)
	case <-timeout:
		t.Fatalf("expected repair_command mirror for problem")
	}

	// 12b. Problem REMOVE event -> problem + delete repair_command broadcasts
	eventBus.EmitProblem(events.ProblemEvent{Event: events.Event{Type: events.EventTypes.REMOVE}, Problem: &dto.Problem{ProblemKey: "test-problem", Title: "Test"}})
	expectBroadcast("problem remove")
	timeout = time.After(250 * time.Millisecond)
	select {
	case msg := <-listener.Ch():
		cmd, ok := msg.Message.(dto.RepairCommandMessage)
		if !ok {
			t.Fatalf("expected delete repair_command mirror for problem remove, got %T", msg.Message)
		}
		assert.Equal(t, "test-problem", cmd.RepairID)
		assert.Equal(t, dto.RepairCommandActionDelete, cmd.Action)
	case <-timeout:
		t.Fatalf("expected delete repair_command mirror for problem remove")
	}

	// 13. Problem event with nil Problem -> no broadcast
	eventBus.EmitProblem(events.ProblemEvent{Event: events.Event{Type: events.EventTypes.UPDATE}})
	expectNoBroadcast("problem nil")

	// 14. User event -> no direct broadcast; user dirty tracking is now
	// handled exclusively via DirtyDataService → OnDirtyData (with timer
	// debounce and dedup). Broadcaster no longer listens to OnUser directly.
	eventBus.EmitUser(events.UserEvent{Event: events.Event{Type: events.EventTypes.UPDATE}, User: &dto.User{Username: "alice"}})
	expectNoBroadcast("user direct (now via DirtyDataService)")

	// 15. RcloneTask event with Task set -> task broadcast
	eventBus.EmitRcloneTask(events.RcloneTaskEvent{Event: events.Event{Type: events.EventTypes.UPDATE}, Task: &dto.RcloneTask{TargetKind: "volume", TargetID: "/mnt/x", Operation: "sync", Status: "start"}})
	expectBroadcast("rclone task")

	// 16. RcloneTask event with nil Task -> no broadcast
	eventBus.EmitRcloneTask(events.RcloneTaskEvent{Event: events.Event{Type: events.EventTypes.UPDATE}})
	expectNoBroadcast("rclone task nil")

	_, _ = mock.Verify(shareService, matchers.Times(1)).ListShares()
	mock.VerifyNoMoreInteractions(shareService)
}

// TestBroadcasterProblemRemoveBroadcastsTerminalSnapshot covers issue #1526: a
// REMOVE event carries the pre-delete problem snapshot, so the WS frame must be
// marked terminal for frontend consumers to drop the card, bell entry and toast.
func TestBroadcasterProblemRemoveBroadcastsTerminalSnapshot(t *testing.T) {
	ctx := t.Context()
	eventBus := events.NewEventBus(ctx)
	b := &BroadcasterService{
		ctx:      ctx,
		relay:    broadcast.NewRelay[broadcastEvent](),
		eventBus: eventBus,
		disks:    dto.NewDiskMap(),
		state:    &dto.ContextState{},
	}

	unsub := b.setupEventListeners()
	defer func() {
		for _, fn := range unsub {
			fn()
		}
	}()

	listener := b.relay.Listener(4)
	defer listener.Close()

	original := &dto.Problem{
		ProblemKey: "protected_mode",
		Title:      "Addon in Protected Mode",
		Status:     dto.ProblemLifecycleStatuses.PROBLEMLIFECYCLESTATUSCREATED,
	}
	eventBus.EmitProblem(events.ProblemEvent{Event: events.Event{Type: events.EventTypes.REMOVE}, Problem: original})

	select {
	case msg := <-listener.Ch():
		snapshot, ok := msg.Message.(dto.Problem)
		if !ok {
			t.Fatalf("expected problem snapshot, got %T", msg.Message)
		}
		assert.Equal(t, dto.ProblemLifecycleStatuses.PROBLEMLIFECYCLESTATUSDELETED, snapshot.Status)
		assert.Equal(t, dto.ProblemLifecycleStatuses.PROBLEMLIFECYCLESTATUSCREATED, original.Status, "event payload must not be mutated")
	case <-time.After(250 * time.Millisecond):
		t.Fatal("expected problem broadcast for REMOVE event")
	}
}

func TestBroadcasterDirtyDataDedupe_ResetsAfterClean(t *testing.T) {
	ctx := t.Context()
	eventBus := events.NewEventBus(ctx)
	b := &BroadcasterService{
		ctx:      ctx,
		relay:    broadcast.NewRelay[broadcastEvent](),
		eventBus: eventBus,
		disks:    dto.NewDiskMap(),
		state:    &dto.ContextState{},
	}
	unsub := b.setupEventListeners()
	defer func() {
		for _, fn := range unsub {
			fn()
		}
	}()
	listener := b.relay.Listener(10)
	defer listener.Close()

	tracker := dto.DataDirtyTracker{Users: true}
	clean := dto.DataDirtyTracker{}

	// First dirty -> broadcast
	eventBus.EmitDirtyData(events.DirtyDataEvent{Type: events.EventTypes.UPDATE, DataDirtyTracker: tracker})
	select {
	case <-listener.Ch():
	case <-time.After(250 * time.Millisecond):
		t.Fatal("expected first dirty broadcast")
	}
	// Duplicate without clean -> deduped
	eventBus.EmitDirtyData(events.DirtyDataEvent{Type: events.EventTypes.UPDATE, DataDirtyTracker: tracker})
	select {
	case msg := <-listener.Ch():
		t.Fatalf("unexpected deduped broadcast: %#v", msg)
	case <-time.After(80 * time.Millisecond):
	}
	// Clean resets hash
	eventBus.EmitDirtyData(events.DirtyDataEvent{Type: events.EventTypes.CLEAN, DataDirtyTracker: clean})
	select {
	case <-listener.Ch():
	case <-time.After(250 * time.Millisecond):
		t.Fatal("expected clean broadcast")
	}
	// Same dirty after clean must broadcast again (#1011)
	eventBus.EmitDirtyData(events.DirtyDataEvent{Type: events.EventTypes.UPDATE, DataDirtyTracker: tracker})
	select {
	case <-listener.Ch():
	case <-time.After(250 * time.Millisecond):
		t.Fatal("expected dirty broadcast after clean (dedup hash should have reset)")
	}
}

// TestBroadcasterSetupEventListeners_ShareListError ensures a share listing
// failure is logged but does not crash the listener.
func TestBroadcasterSetupEventListeners_ShareListError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	ctrl := mock.NewMockController(t)
	shareService := mock.Mock[ShareServiceInterface](ctrl)
	mock.When(shareService.ListShares()).ThenReturn(nil, errors.New("list failed"))

	eventBus := events.NewEventBus(ctx)
	b := &BroadcasterService{
		ctx:          ctx,
		relay:        broadcast.NewRelay[broadcastEvent](),
		eventBus:     eventBus,
		disks:        dto.NewDiskMap(),
		state:        &dto.ContextState{},
		shareService: shareService,
	}

	unsub := b.setupEventListeners()
	defer func() {
		for _, fn := range unsub {
			fn()
		}
	}()

	listener := b.relay.Listener(4)
	defer listener.Close()

	_ = eventBus.EmitShare(events.ShareEvent{Event: events.Event{Type: events.EventTypes.UPDATE}, Share: &dto.SharedResource{Name: "media"}})

	// No broadcast must be emitted when listing shares fails.
	timeout := time.After(80 * time.Millisecond)
	select {
	case msg := <-listener.Ch():
		t.Fatalf("unexpected broadcast on share list error: %#v", msg)
	case <-timeout:
	}
	_, _ = mock.Verify(shareService, matchers.Times(1)).ListShares()
}

// TestBroadcasterDispatchEvent covers the three dispatchEvent branches:
// send error (non-benign → debug log), invalid event type (filtered-out debug
// log), and successful dispatch.
func TestBroadcasterDispatchEvent(t *testing.T) {
	ctx := t.Context()
	b := &BroadcasterService{
		ctx:   ctx,
		relay: broadcast.NewRelay[broadcastEvent](),
		state: &dto.ContextState{},
	}

	t.Run("send error logs debug", func(t *testing.T) {
		sendErr := errors.New("send failed")
		b.dispatchEvent(func(ws.Message) errors.E { return sendErr },
			broadcastEvent{ID: 1, Message: dto.HealthPing{}})
	})

	t.Run("successful dispatch does not panic", func(t *testing.T) {
		b.dispatchEvent(func(ws.Message) errors.E { return nil },
			broadcastEvent{ID: 2, Message: dto.HealthPing{}})
	})

	t.Run("invalid event type is filtered out", func(t *testing.T) {
		b.dispatchEvent(func(ws.Message) errors.E { return nil },
			broadcastEvent{ID: 3, Message: "not a ws event"})
	})
}
