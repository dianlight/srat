package service_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/internal/commandexec"
	"github.com/dianlight/srat/internal/ctxkeys"
	"github.com/dianlight/srat/service"
	"github.com/dianlight/srat/service/filesystem"
	"github.com/ovechkin-dm/mockio/v2/matchers"
	"github.com/ovechkin-dm/mockio/v2/mock"
	"github.com/stretchr/testify/suite"
	"gitlab.com/tozd/go/errors"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
)

// CheckPartitionLifecycleTestSuite verifies how the asynchronous check
// operation reports its outcome: a device that vanished while the operation
// was starting is an expected unavailability (quiet stop event), while real
// ntfsfix failures and successes keep their existing reporting (Sentry
// SRAT-BACKEND-B).
type CheckPartitionLifecycleTestSuite struct {
	suite.Suite
	app       *fxtest.App
	fsService service.FilesystemServiceInterface
	eventBus  events.EventBusInterface
	runner    commandexec.Executor
	ctrl      *matchers.MockController
	ctx       context.Context
	cancel    context.CancelFunc
	wg        *sync.WaitGroup
}

func TestCheckPartitionLifecycleTestSuite(t *testing.T) {
	suite.Run(t, new(CheckPartitionLifecycleTestSuite))
}

// touchFile creates a regular file standing in for an existing device node.
func touchFile(path string) error {
	return os.WriteFile(path, []byte("not a real ntfs device"), 0o600)
}

func (suite *CheckPartitionLifecycleTestSuite) SetupTest() {
	suite.ctrl = mock.NewMockController(suite.T())
	suite.runner = mock.Mock[commandexec.Executor](suite.ctrl)
	suite.wg = &sync.WaitGroup{}

	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() (context.Context, context.CancelFunc) {
				ctx := context.WithValue(context.Background(), ctxkeys.WaitGroup, suite.wg)
				return context.WithCancel(ctx)
			},
			func() *dto.ContextState { return &dto.ContextState{HACoreReady: true} },
			events.NewEventBus,
			service.NewFilesystemService,
		),
		fx.Populate(&suite.ctx, &suite.cancel),
		fx.Populate(&suite.fsService),
		fx.Populate(&suite.eventBus),
	)
	suite.app.RequireStart()

	reset := filesystem.SetDefaultCommandRunner(suite.runner)
	suite.T().Cleanup(reset)
}

func (suite *CheckPartitionLifecycleTestSuite) TearDownTest() {
	if suite.cancel != nil {
		suite.cancel()
	}
	if suite.wg != nil {
		suite.wg.Wait()
	}
	if suite.app != nil {
		suite.app.RequireStop()
	}
}

// prepareNtfsAdapter makes the real NTFS adapter report a supported
// filesystem so CheckPartition reaches the asynchronous adapter call.
func (suite *CheckPartitionLifecycleTestSuite) prepareNtfsAdapter() {
	ntfsAdapter, adapterErr := suite.fsService.GetAdapter("ntfs")
	suite.Require().NoError(adapterErr)
	resetFs := ntfsAdapter.SetGetFilesystemsForTesting(func() ([]string, error) {
		return []string{"ntfs3"}, nil
	})
	suite.T().Cleanup(resetFs)

	mock.When(suite.runner.LookPath(mock.Any[string]())).ThenReturn("/usr/bin/tool", nil)
}

func (suite *CheckPartitionLifecycleTestSuite) captureEvents() <-chan events.FilesystemTaskEvent {
	eventCh := make(chan events.FilesystemTaskEvent, 16)
	unsubscribe := suite.eventBus.OnFilesystemTask(func(_ context.Context, event events.FilesystemTaskEvent) errors.E {
		eventCh <- event
		return nil
	})
	suite.T().Cleanup(unsubscribe)
	return eventCh
}

func (suite *CheckPartitionLifecycleTestSuite) waitForEvent(
	eventCh <-chan events.FilesystemTaskEvent,
	match func(events.FilesystemTaskEvent) bool,
) events.FilesystemTaskEvent {
	suite.T().Helper()
	deadline := time.After(5 * time.Second)
	for {
		select {
		case event := <-eventCh:
			suite.Require().NotNil(event.Task)
			if match(event) {
				return event
			}
		case <-deadline:
			suite.FailNow("timed out waiting for filesystem task event")
		}
	}
}

func (suite *CheckPartitionLifecycleTestSuite) TestMissingDeviceEmitsUnavailableStopWithoutErrorEvent() {
	suite.prepareNtfsAdapter()
	eventCh := suite.captureEvents()

	device := filepath.Join(suite.T().TempDir(), "vanished-device")
	result, checkErr := suite.fsService.CheckPartition(suite.ctx, device, "ntfs", dto.CheckOptions{AutoFix: true})

	suite.Require().NoError(checkErr)
	suite.Require().NotNil(result)
	suite.True(result.Success, "the asynchronous check must still be accepted")

	deadline := time.After(5 * time.Second)
	for {
		select {
		case event := <-eventCh:
			suite.Require().NotNil(event.Task)
			suite.NotEqual(events.EventTypes.ERROR, event.Type, "a vanished device must not emit an error event")
			if event.Type == events.EventTypes.STOP && event.Task.Status == "unavailable" {
				suite.Equal(device, event.Task.Device)
				suite.Contains(event.Task.Message, "device not available")
				return
			}
		case <-deadline:
			suite.FailNow("timed out waiting for the unavailable stop event")
		}
	}
}

func (suite *CheckPartitionLifecycleTestSuite) TestExistingDeviceFailureStillEmitsErrorEvent() {
	suite.prepareNtfsAdapter()
	eventCh := suite.captureEvents()

	device := filepath.Join(suite.T().TempDir(), "failing-device")
	suite.Require().NoError(touchFile(device))

	mock.When(suite.runner.Start(
		mock.AnyContext(),
		mock.Exact("filesystem:ntfsfix"),
		mock.Exact("Filesystem ntfsfix"),
		mock.Exact("ntfsfix"),
		mock.Exact(device),
	)).ThenReturn("check-exec-failure", nil)
	mock.When(suite.runner.GetSnapshot("check-exec-failure")).ThenReturn(dto.CommandExecutionSnapshot{
		Running:  false,
		Success:  false,
		ExitCode: 1,
		Error:    "ntfsfix failed",
		Lines: []dto.CommandOutputLineSnapshot{
			{Channel: dto.CommandOutputChannelStderr, Line: "ntfsfix failed"},
		},
	}, true)

	result, checkErr := suite.fsService.CheckPartition(suite.ctx, device, "ntfs", dto.CheckOptions{AutoFix: true})
	suite.Require().NoError(checkErr)
	suite.Require().NotNil(result)

	event := suite.waitForEvent(eventCh, func(event events.FilesystemTaskEvent) bool {
		return event.Type == events.EventTypes.ERROR &&
			event.Task != nil &&
			event.Task.Status == "failure" &&
			strings.Contains(event.Task.Message, "Check operation failed")
	})
	suite.Equal(device, event.Task.Device)
	suite.Contains(event.Task.Message, "Check operation failed")
}

func (suite *CheckPartitionLifecycleTestSuite) TestSuccessfulCheckStillEmitsSuccessEvent() {
	suite.prepareNtfsAdapter()
	eventCh := suite.captureEvents()

	device := filepath.Join(suite.T().TempDir(), "clean-device")
	suite.Require().NoError(touchFile(device))

	mock.When(suite.runner.Start(
		mock.AnyContext(),
		mock.Exact("filesystem:ntfsfix"),
		mock.Exact("Filesystem ntfsfix"),
		mock.Exact("ntfsfix"),
		mock.Exact(device),
	)).ThenReturn("check-exec-success", nil)
	mock.When(suite.runner.GetSnapshot("check-exec-success")).ThenReturn(dto.CommandExecutionSnapshot{
		Running:  false,
		Success:  true,
		ExitCode: 0,
		Lines: []dto.CommandOutputLineSnapshot{
			{Channel: dto.CommandOutputChannelStdout, Line: "NTFS is consistent"},
		},
	}, true)

	result, checkErr := suite.fsService.CheckPartition(suite.ctx, device, "ntfs", dto.CheckOptions{AutoFix: true})
	suite.Require().NoError(checkErr)
	suite.Require().NotNil(result)

	event := suite.waitForEvent(eventCh, func(event events.FilesystemTaskEvent) bool {
		return event.Type == events.EventTypes.STOP &&
			event.Task != nil &&
			event.Task.Status == "success" &&
			strings.Contains(event.Task.Message, "Check operation completed successfully")
	})
	suite.Equal(device, event.Task.Device)
	suite.Contains(event.Task.Message, "Check operation completed successfully")
}
