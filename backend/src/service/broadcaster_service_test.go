package service_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/internal/ctxkeys"
	"github.com/dianlight/srat/server/ws"
	"github.com/dianlight/srat/service"
	"github.com/ovechkin-dm/mockio/v2/matchers"
	"github.com/ovechkin-dm/mockio/v2/mock"
	"github.com/stretchr/testify/suite"
	"github.com/teivah/broadcast"
	"gitlab.com/tozd/go/errors"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
)

// BroadcasterServiceTestSuite is the test suite for BroadcasterService
type BroadcasterServiceTestSuite struct {
	suite.Suite
	broadcasterService service.BroadcasterServiceInterface
	mockShareService   service.ShareServiceInterface
	eventBus           events.EventBusInterface
	diskMap            *dto.DiskMap
	app                *fxtest.App
	ctx                context.Context
	cancel             context.CancelFunc
	wg                 *sync.WaitGroup
}

func TestBroadcasterServiceTestSuite(t *testing.T) {
	suite.Run(t, new(BroadcasterServiceTestSuite))
}

func (suite *BroadcasterServiceTestSuite) SetupTest() {
	suite.wg = &sync.WaitGroup{}
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) {
				ctx := context.WithValue(context.Background(), ctxkeys.WaitGroup, suite.wg)
				return context.WithCancel(ctx)
			},
			func() *dto.ContextState {
				return &dto.ContextState{}
			},
			func(ctx context.Context) events.EventBusInterface {
				return events.NewEventBus(ctx)
			},
			service.NewBroadcasterService,
			mock.Mock[service.HomeAssistantServiceInterface],
			mock.Mock[service.HaRootServiceInterface],
			func() *dto.DiskMap { return dto.NewDiskMap() },
			mock.Mock[service.ShareServiceInterface],
		),
		fx.Populate(&suite.ctx, &suite.cancel),
		fx.Populate(&suite.eventBus),
		fx.Populate(&suite.mockShareService),
		fx.Populate(&suite.diskMap),
		fx.Populate(&suite.broadcasterService),
	)
	suite.app.RequireStart()
}

func (suite *BroadcasterServiceTestSuite) TearDownTest() {
	suite.cancel()
	suite.wg.Wait()
	if suite.app != nil {
		suite.app.RequireStop()
	}
}

func (suite *BroadcasterServiceTestSuite) TestGetWelcomeMessage_MatchesWebSocketHello() {
	welcome := suite.broadcasterService.GetWelcomeMessage()
	suite.NotEmpty(welcome.BuildVersion)
	suite.Equal("Welcome to SRAT WebSocket", welcome.Message)
	suite.NotNil(welcome.SupportedEvents)
}

func (suite *BroadcasterServiceTestSuite) TestProcessWebSocketChannelAfterStop_DoesNotPanic() {
	suite.app.RequireStop()
	suite.app = nil
	suite.cancel()

	suite.NotPanics(func() {
		suite.broadcasterService.ProcessWebSocketChannel(func(msg ws.Message) errors.E {
			return nil
		})
	})
}

func (suite *BroadcasterServiceTestSuite) TestProcessWebSocketChannel_SendsVolumesSnapshotOnConnect() {
	// Issue #1263: the HA component seeds its disk sensors from the first
	// ``volumes`` WS event. The backend only broadcasts disks on mount/unmount
	// transitions, so a fresh connection must also receive a snapshot here.
	diskID := "disk-001"
	err := suite.diskMap.AddOrUpdate(&dto.Disk{Id: &diskID})
	suite.Require().NoError(err)

	messages := make(chan ws.Message, 8)

	go suite.broadcasterService.ProcessWebSocketChannel(func(msg ws.Message) errors.E {
		messages <- msg
		return nil
	})

	select {
	case msg := <-messages:
		suite.IsType(dto.Welcome{}, msg.Data)
	case <-time.After(2 * time.Second):
		suite.Fail("websocket channel should send a welcome message first")
		return
	}

	select {
	case msg := <-messages:
		disks, ok := msg.Data.([]*dto.Disk)
		suite.Require().True(ok, "expected volumes snapshot []*dto.Disk, got %T", msg.Data)
		suite.Require().Len(disks, 1)
		suite.Require().NotNil(disks[0].Id)
		suite.Equal(diskID, *disks[0].Id)
	case <-time.After(2 * time.Second):
		suite.Fail("websocket channel should send a volumes snapshot after welcome")
	}
}

func (suite *BroadcasterServiceTestSuite) TestFilesystemTaskEvent_IsBroadcastToWebSocketClients() {
	messages := make(chan ws.Message, 8)

	go suite.broadcasterService.ProcessWebSocketChannel(func(msg ws.Message) errors.E {
		messages <- msg
		return nil
	})

	startupDeadline := time.After(2 * time.Second)
	for {
		select {
		case msg := <-messages:
			if _, ok := msg.Data.(dto.Welcome); ok {
				goto emitFilesystemTask
			}
		case <-startupDeadline:
			suite.Fail("websocket channel should send a welcome message before broadcasting events")
			return
		}
	}

emitFilesystemTask:
	suite.eventBus.EmitFilesystemTask(events.FilesystemTaskEvent{
		Type: events.EventTypes.STOP,
		Task: &dto.FilesystemTask{
			Device:         "/dev/test",
			Operation:      "check",
			FilesystemType: "ext4",
			Status:         "success",
			Message:        "Check operation completed successfully for /dev/test",
			Progress:       100,
			Notes:          []string{"fsck.ext4: clean"},
		},
	})

	deadline := time.After(2 * time.Second)
	for {
		select {
		case msg := <-messages:
			task, ok := msg.Data.(dto.FilesystemTask)
			if !ok {
				continue
			}
			suite.Equal("check", task.Operation)
			suite.Equal("success", task.Status)
			suite.Equal("/dev/test", task.Device)
			suite.Equal([]string{"fsck.ext4: clean"}, task.Notes)
			return
		case <-deadline:
			suite.Fail("filesystem task event should be broadcast to websocket clients")
			return
		}
	}
}

// --- shouldSkipClientSend Tests ---

// BroadcasterServiceSkipEventTestSuite tests the shouldSkipClientSend method
// using a minimal BroadcasterService instance without full DI
type BroadcasterServiceSkipEventTestSuite struct {
	suite.Suite
}

func TestBroadcasterServiceSkipEventTestSuite(t *testing.T) {
	suite.Run(t, new(BroadcasterServiceSkipEventTestSuite))
}

func (suite *BroadcasterServiceSkipEventTestSuite) TestShouldSkipSSEEvent_SambaStatus() {
	broadcaster := &broadcasterServiceForTesting{}
	suite.True(broadcaster.shouldSkipClientSend(dto.SambaStatus{}), "SambaStatus should be skipped")
	suite.True(broadcaster.shouldSkipClientSend(&dto.SambaStatus{}), "SambaStatus pointer should be skipped")
}

func (suite *BroadcasterServiceSkipEventTestSuite) TestShouldSkipSSEEvent_SambaProcessStatus() {
	broadcaster := &broadcasterServiceForTesting{}
	suite.True(broadcaster.shouldSkipClientSend(dto.ServerProcessStatus{}), "SambaProcessStatus should be skipped")
	suite.True(broadcaster.shouldSkipClientSend(&dto.ServerProcessStatus{}), "SambaProcessStatus pointer should be skipped")
}

func (suite *BroadcasterServiceSkipEventTestSuite) TestShouldSkipSSEEvent_DiskHealth() {
	broadcaster := &broadcasterServiceForTesting{}
	suite.True(broadcaster.shouldSkipClientSend(dto.DiskHealth{}), "DiskHealth should be skipped")
	suite.True(broadcaster.shouldSkipClientSend(&dto.DiskHealth{}), "DiskHealth pointer should be skipped")
}

func (suite *BroadcasterServiceSkipEventTestSuite) TestShouldSkipSSEEvent_HealthPing() {
	broadcaster := &broadcasterServiceForTesting{}
	suite.False(broadcaster.shouldSkipClientSend(dto.HealthPing{}), "HealthPing should not be skipped")
}

func (suite *BroadcasterServiceSkipEventTestSuite) TestShouldSkipSSEEvent_DiskSlice() {
	broadcaster := &broadcasterServiceForTesting{}
	suite.False(broadcaster.shouldSkipClientSend([]dto.Disk{}), "Disk slice should not be skipped")
}

func (suite *BroadcasterServiceSkipEventTestSuite) TestShouldSkipSSEEvent_String() {
	broadcaster := &broadcasterServiceForTesting{}
	suite.False(broadcaster.shouldSkipClientSend("test message"), "String should not be skipped")
}

// broadcasterServiceForTesting is a minimal struct to test shouldSkipClientSend
// This replicates the logic from the actual BroadcasterService
type broadcasterServiceForTesting struct{}

func (b *broadcasterServiceForTesting) shouldSkipClientSend(msg any) bool {
	switch msg.(type) {
	case dto.SambaStatus, *dto.SambaStatus,
		dto.ServerProcessStatus, *dto.ServerProcessStatus,
		dto.DiskHealth, *dto.DiskHealth:
		return true
	default:
		return false
	}
}

// --- Event to Broadcast Mapping Tests ---

// BroadcasterServiceEventMappingTestSuite tests the event to broadcast mapping
type BroadcasterServiceEventMappingTestSuite struct {
	suite.Suite
	testDisks *dto.DiskMap
	eventBus  events.EventBusInterface
	ctx       context.Context
	cancel    context.CancelFunc
	relay     *broadcast.Relay[broadcastEventForTesting]
	unsubs    []func()
}

type broadcastEventForTesting struct {
	ID      uint64
	Message any
}

func TestBroadcasterServiceEventMappingTestSuite(t *testing.T) {
	suite.Run(t, new(BroadcasterServiceEventMappingTestSuite))
}

func (suite *BroadcasterServiceEventMappingTestSuite) SetupTest() {
	suite.ctx, suite.cancel = context.WithCancel(context.Background())
	suite.eventBus = events.NewEventBus(suite.ctx)
	suite.relay = broadcast.NewRelay[broadcastEventForTesting]()
	suite.testDisks = dto.NewDiskMap()
}

func (suite *BroadcasterServiceEventMappingTestSuite) TearDownTest() {
	for _, unsub := range suite.unsubs {
		unsub()
	}
	suite.relay.Close()
	suite.cancel()
}

func (suite *BroadcasterServiceEventMappingTestSuite) setupEventListeners() {
	suite.unsubs = make([]func(), 0, 3)

	// Listen for disk events
	suite.unsubs = append(suite.unsubs, suite.eventBus.OnDisk(func(ctx context.Context, event events.DiskEvent) errors.E {
		suite.relay.Broadcast(broadcastEventForTesting{Message: suite.testDisks.All()})
		return nil
	}))

	// Listen for share events
	suite.unsubs = append(suite.unsubs, suite.eventBus.OnShare(func(ctx context.Context, event events.ShareEvent) errors.E {
		if event.Share != nil {
			suite.relay.Broadcast(broadcastEventForTesting{Message: *event.Share})
		}
		return nil
	}))

	// Listen for mount point events
	suite.unsubs = append(suite.unsubs, suite.eventBus.OnMountPoint(func(ctx context.Context, event events.MountPointEvent) errors.E {
		suite.relay.Broadcast(broadcastEventForTesting{Message: suite.testDisks.All()})
		return nil
	}))
}

/*
func (suite *BroadcasterServiceEventMappingTestSuite) recv() (any, bool) {
	listener := suite.relay.Listener(10)
	defer listener.Close()

	select {
	case ev := <-listener.Ch():
		return ev.Message, true
	case <-time.After(2 * time.Second):
		return nil, false
	}
}
*/

func (suite *BroadcasterServiceEventMappingTestSuite) TestDiskEvent_BroadcastsVolumesData() {
	expectedDiskID := "expected-disk"
	expectedDisk := &dto.Disk{Id: &expectedDiskID}
	suite.testDisks.AddOrUpdate(expectedDisk)

	suite.setupEventListeners()
	listener := suite.relay.Listener(10)
	defer listener.Close()

	// Emit disk event
	suite.eventBus.EmitDisk(events.DiskEvent{
		Type: events.EventTypes.ADD,
		Disk: &dto.Disk{Id: new("d1")},
	})

	select {
	case ev := <-listener.Ch():
		disks, ok := ev.Message.([]*dto.Disk)
		suite.True(ok, "expected []*dto.Disk, got %T", ev.Message)
		suite.Len(disks, 1)
		suite.Equal(expectedDisk, disks[0])
	case <-time.After(2 * time.Second):
		suite.Fail("disk event should produce a broadcast")
	}
}

func (suite *BroadcasterServiceEventMappingTestSuite) TestShareEvent_BroadcastsShareItself() {
	suite.setupEventListeners()
	listener := suite.relay.Listener(10)
	defer listener.Close()

	// Emit share event
	share := &dto.SharedResource{Name: "share-1"}
	_ = suite.eventBus.EmitShare(events.ShareEvent{
		Type:  events.EventTypes.ADD,
		Share: share,
	})

	select {
	case ev := <-listener.Ch():
		gotShare, ok := ev.Message.(dto.SharedResource)
		suite.True(ok, "expected dto.SharedResource, got %T", ev.Message)
		suite.Equal(*share, gotShare)
	case <-time.After(2 * time.Second):
		suite.Fail("share event should produce a broadcast")
	}
}

func (suite *BroadcasterServiceEventMappingTestSuite) TestMountPointEvent_BroadcastsVolumesData() {
	expectedDiskID := "expected-disk"
	expectedDisk := &dto.Disk{Id: &expectedDiskID}
	suite.testDisks.AddOrUpdate(expectedDisk)

	suite.setupEventListeners()
	listener := suite.relay.Listener(10)
	defer listener.Close()

	// Emit mount point event
	mp := &dto.MountPointData{Path: "/mnt/x", IsMounted: true}
	_ = suite.eventBus.EmitMountPoint(events.MountPointEvent{
		Type:       events.EventTypes.UPDATE,
		MountPoint: mp,
	})

	select {
	case ev := <-listener.Ch():
		disks, ok := ev.Message.([]*dto.Disk)
		suite.True(ok, "expected []*dto.Disk, got %T", ev.Message)
		suite.Len(disks, 1)
		suite.Equal(expectedDisk, disks[0])
	case <-time.After(2 * time.Second):
		suite.Fail("mountpoint event should produce a broadcast")
	}
}

func (suite *BroadcasterServiceEventMappingTestSuite) TestAppConfigEvent_BroadcastsNotification() {
	suite.unsubs = append(suite.unsubs, suite.eventBus.OnAppConfig(func(ctx context.Context, event events.AppConfigEvent) errors.E {
		suite.relay.Broadcast(broadcastEventForTesting{Message: dto.AppConfigChangedNotification{
			Path: event.Path,
			Hash: event.Hash,
		}})
		return nil
	}))

	listener := suite.relay.Listener(10)
	defer listener.Close()

	suite.eventBus.EmitAppConfig(events.AppConfigEvent{
		Path: "/data/options.json",
		Hash: "abc123",
	})

	select {
	case ev := <-listener.Ch():
		notification, ok := ev.Message.(dto.AppConfigChangedNotification)
		suite.True(ok, "expected dto.AppConfigChangedNotification, got %T", ev.Message)
		suite.Equal("/data/options.json", notification.Path)
		suite.Equal("abc123", notification.Hash)
	case <-time.After(2 * time.Second):
		suite.Fail("app config event should produce a broadcast")
	}
}

func TestProcessWebSocketChannel_SendsSharesAndDirtyTrackerSnapshotOnConnect(t *testing.T) {
	wg := &sync.WaitGroup{}
	var (
		broadcasterService service.BroadcasterServiceInterface
		mockShareService   service.ShareServiceInterface
		mockDirtyData      service.DirtyDataServiceInterface
		ctx                context.Context
		cancel             context.CancelFunc
	)
	app := fxtest.New(t,
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(t) },
			func() (context.Context, context.CancelFunc) {
				c := context.WithValue(context.Background(), ctxkeys.WaitGroup, wg)
				return context.WithCancel(c)
			},
			func() *dto.ContextState { return &dto.ContextState{} },
			func(ctx context.Context) events.EventBusInterface { return events.NewEventBus(ctx) },
			service.NewBroadcasterService,
			mock.Mock[service.HomeAssistantServiceInterface],
			mock.Mock[service.HaRootServiceInterface],
			func() *dto.DiskMap { return dto.NewDiskMap() },
			mock.Mock[service.ShareServiceInterface],
			mock.Mock[service.DirtyDataServiceInterface],
		),
		fx.Populate(&ctx, &cancel, &mockShareService, &mockDirtyData, &broadcasterService),
	)
	app.RequireStart()
	defer func() { cancel(); wg.Wait(); app.RequireStop() }()

	mock.When(mockShareService.ListShares()).ThenReturn([]dto.SharedResource{{Name: "docs"}}, nil)
	mock.When(mockDirtyData.GetDirtyDataTracker()).ThenReturn(dto.DataDirtyTracker{Shares: true})

	messages := make(chan ws.Message, 8)
	go broadcasterService.ProcessWebSocketChannel(func(msg ws.Message) errors.E {
		messages <- msg
		return nil
	})

	var gotWelcome, gotShares, gotDirty bool
	deadline := time.After(2 * time.Second)
	for !(gotWelcome && gotShares && gotDirty) {
		select {
		case msg := <-messages:
			switch v := msg.Data.(type) {
			case dto.Welcome:
				gotWelcome = true
			case []dto.SharedResource:
				gotShares = len(v) == 1 && v[0].Name == "docs"
			case dto.DataDirtyTracker:
				gotDirty = v.Shares
			}
		case <-deadline:
			t.Fatalf("missing snapshots: welcome=%v shares=%v dirty=%v", gotWelcome, gotShares, gotDirty)
		}
	}
}

func TestProcessWebSocketChannel_SendsEmptySharesSnapshotOnConnect(t *testing.T) {
	wg := &sync.WaitGroup{}
	var (
		broadcasterService service.BroadcasterServiceInterface
		mockShareService   service.ShareServiceInterface
		ctx                context.Context
		cancel             context.CancelFunc
	)
	app := fxtest.New(t,
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(t) },
			func() (context.Context, context.CancelFunc) {
				c := context.WithValue(context.Background(), ctxkeys.WaitGroup, wg)
				return context.WithCancel(c)
			},
			func() *dto.ContextState { return &dto.ContextState{} },
			func(ctx context.Context) events.EventBusInterface { return events.NewEventBus(ctx) },
			service.NewBroadcasterService,
			mock.Mock[service.HomeAssistantServiceInterface],
			mock.Mock[service.HaRootServiceInterface],
			func() *dto.DiskMap { return dto.NewDiskMap() },
			mock.Mock[service.ShareServiceInterface],
			mock.Mock[service.DirtyDataServiceInterface],
		),
		fx.Populate(&ctx, &cancel, &mockShareService, &broadcasterService),
	)
	app.RequireStart()
	defer func() { cancel(); wg.Wait(); app.RequireStop() }()

	// ListShares returns a nil slice when no shares exist: the empty snapshot must
	// still be sent so clients do not keep stale share state from a previous connection.
	mock.When(mockShareService.ListShares()).ThenReturn([]dto.SharedResource(nil), nil)

	messages := make(chan ws.Message, 8)
	go broadcasterService.ProcessWebSocketChannel(func(msg ws.Message) errors.E {
		messages <- msg
		return nil
	})

	deadline := time.After(2 * time.Second)
	for {
		select {
		case msg := <-messages:
			shares, ok := msg.Data.([]dto.SharedResource)
			if !ok {
				continue
			}
			if shares == nil {
				t.Fatal("expected normalized empty shares snapshot, got nil slice")
			}
			if len(shares) != 0 {
				t.Fatalf("expected empty shares snapshot, got %d entries", len(shares))
			}
			return
		case <-deadline:
			t.Fatal("missing empty shares snapshot on connect")
		}
	}
}
