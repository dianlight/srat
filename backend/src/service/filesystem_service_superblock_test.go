package service_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/internal/commandexec"
	"github.com/dianlight/srat/internal/ctxkeys"
	"github.com/dianlight/srat/service"
	"github.com/dianlight/srat/service/filesystem"
	"github.com/ovechkin-dm/mockio/v2/matchers"
	"github.com/ovechkin-dm/mockio/v2/mock"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
)

type PartitionStateSuperblockTestSuite struct {
	suite.Suite
	app       *fxtest.App
	fsService service.FilesystemServiceInterface
	ctx       context.Context
	cancel    context.CancelFunc
	ctrl      *matchers.MockController
	runner    commandexec.Executor
}

func TestPartitionStateSuperblockTestSuite(t *testing.T) {
	suite.Run(t, new(PartitionStateSuperblockTestSuite))
}

func (suite *PartitionStateSuperblockTestSuite) SetupTest() {
	suite.ctrl = mock.NewMockController(suite.T())
	suite.runner = mock.Mock[commandexec.Executor](suite.ctrl)

	wg := &sync.WaitGroup{}
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() (context.Context, context.CancelFunc) {
				ctx := context.WithValue(context.Background(), ctxkeys.WaitGroup, wg)
				return context.WithCancel(ctx)
			},
			func() *dto.ContextState {
				return &dto.ContextState{HACoreReady: true}
			},
			events.NewEventBus,
			service.NewFilesystemService,
		),
		fx.Populate(&suite.ctx, &suite.cancel),
		fx.Populate(&suite.fsService),
	)
	suite.app.RequireStart()

	reset := filesystem.SetDefaultCommandRunner(suite.runner)
	suite.T().Cleanup(reset)
}

func (suite *PartitionStateSuperblockTestSuite) TearDownTest() {
	if suite.cancel != nil {
		suite.cancel()
	}
	if suite.app != nil {
		suite.app.RequireStop()
	}
}

func tune2fsStateSnapshot(exitCode int, lines ...string) dto.CommandExecutionSnapshot {
	snapshot := dto.CommandExecutionSnapshot{ExitCode: exitCode}
	for _, line := range lines {
		snapshot.Lines = append(snapshot.Lines, dto.CommandOutputLineSnapshot{
			Channel: dto.CommandOutputChannelStderr,
			Line:    line,
		})
	}
	return snapshot
}

func (suite *PartitionStateSuperblockTestSuite) expectTune2fsState(device string, snapshot dto.CommandExecutionSnapshot, execErr error) {
	mock.When(suite.runner.ExecuteQuiet(
		mock.AnyContext(),
		mock.Exact("filesystem:tune2fs"),
		mock.Exact("Filesystem tune2fs"),
		mock.Exact("tune2fs"),
		mock.Exact("-l"),
		mock.Exact(device),
	)).ThenReturn(snapshot, execErr)
}

func (suite *PartitionStateSuperblockTestSuite) verifyTune2fsStateCalled(device string) {
	mock.Verify(suite.runner, matchers.Times(1)).ExecuteQuiet(
		mock.AnyContext(),
		mock.Exact("filesystem:tune2fs"),
		mock.Exact("Filesystem tune2fs"),
		mock.Exact("tune2fs"),
		mock.Exact("-l"),
		mock.Exact(device),
	)
}

func (suite *PartitionStateSuperblockTestSuite) TestGetPartitionState_InvalidSuperblockReturnsUnavailable() {
	device := "/dev/srat-invalid-superblock-8"

	suite.expectTune2fsState(device, tune2fsStateSnapshot(1,
		"tune2fs: Bad magic number in super-block while trying to open "+device,
		"Couldn't find valid filesystem superblock.",
	), nil)

	state, err := suite.fsService.GetPartitionState(suite.ctx, device, "ext4")

	suite.Require().NoError(err)
	suite.Require().NotNil(state)
	suite.Equal("Unavailable", state.StateDescription)
	suite.Equal("invalid filesystem superblock", state.AdditionalInfo["reason"])
	suite.verifyTune2fsStateCalled(device)
}

func (suite *PartitionStateSuperblockTestSuite) TestGetPartitionState_MissingToolStillReturnsUnknown() {
	device := "/dev/srat-missing-tool-8"
	suite.expectTune2fsState(device,
		dto.CommandExecutionSnapshot{ExitCode: -1},
		errors.New(`exec: "tune2fs": executable file not found in $PATH`),
	)

	state, err := suite.fsService.GetPartitionState(suite.ctx, device, "ext4")

	suite.Require().NoError(err)
	suite.Require().NotNil(state)
	suite.Equal("Unknown", state.StateDescription)
	suite.NotContains(state.AdditionalInfo, "reason")
	suite.verifyTune2fsStateCalled(device)
}

func (suite *PartitionStateSuperblockTestSuite) TestGetPartitionState_DeviceAccessErrorStillReturnsUnknown() {
	device := "/dev/srat-access-denied-8"
	suite.expectTune2fsState(device,
		dto.CommandExecutionSnapshot{ExitCode: -1},
		errors.New("permission denied"),
	)

	state, err := suite.fsService.GetPartitionState(suite.ctx, device, "ext4")

	suite.Require().NoError(err)
	suite.Require().NotNil(state)
	suite.Equal("Unknown", state.StateDescription)
	suite.Equal("device inaccessible", state.AdditionalInfo["reason"])
	suite.verifyTune2fsStateCalled(device)
}

func (suite *PartitionStateSuperblockTestSuite) TestGetPartitionState_UnexpectedTune2fsFailureStillErrors() {
	device := "/dev/srat-tune2fs-failure-8"
	suite.expectTune2fsState(device,
		tune2fsStateSnapshot(2, "unexpected tune2fs failure"),
		nil,
	)

	state, err := suite.fsService.GetPartitionState(suite.ctx, device, "ext4")

	suite.Require().Error(err)
	suite.Nil(state)
	suite.Contains(err.Error(), "failed to get partition state")
	suite.verifyTune2fsStateCalled(device)
}
