package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/dianlight/srat/api"
	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/internal/commandexec"
	"github.com/dianlight/srat/internal/ctxkeys"
	"github.com/dianlight/srat/service"
	"github.com/ovechkin-dm/mockio/v2/matchers"
	"github.com/ovechkin-dm/mockio/v2/mock"
	"github.com/shirou/gopsutil/v4/net"
	"github.com/stretchr/testify/suite"
	"gitlab.com/tozd/go/errors"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
)

type SystemHandlerSuite struct {
	suite.Suite
	systemHandler   *api.SystemHanler
	mockHostService service.HostServiceInterface
	commandExecutor commandexec.Executor
	testAPI         humatest.TestAPI
	ctx             context.Context
	cancel          context.CancelFunc
	app             *fxtest.App
}

func TestSystemHandlerSuite(t *testing.T) {
	suite.Run(t, new(SystemHandlerSuite))
}

func (suite *SystemHandlerSuite) SetupTest() {
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) {
				return context.WithCancel(context.WithValue(context.Background(), ctxkeys.WaitGroup, &sync.WaitGroup{}))
			},
			func() commandexec.Executor { return commandexec.NewCommandExecutor(nil) },
			api.NewSystemHanler,
			mock.Mock[service.HostServiceInterface],
		),
		fx.Populate(&suite.systemHandler),
		fx.Populate(&suite.mockHostService),
		fx.Populate(&suite.commandExecutor),
		fx.Populate(&suite.ctx),
		fx.Populate(&suite.cancel),
	)
	suite.app.RequireStart()

	_, testAPI := humatest.New(suite.T())
	suite.systemHandler.RegisterSystemHanler(testAPI)
	suite.testAPI = testAPI
}

func (suite *SystemHandlerSuite) TearDownTest() {
	suite.cancel()
	// suite.ctx.Value(ctxkeys.WaitGroup).(*sync.WaitGroup).Wait() // If system handler starts goroutines
	suite.app.RequireStop()
}

func (suite *SystemHandlerSuite) TestWelcomeHandler_BuildVersion() {
	resp := suite.testAPI.Get("/welcome")
	suite.Equal(http.StatusOK, resp.Code)

	var result dto.Welcome
	err := json.Unmarshal(resp.Body.Bytes(), &result)
	suite.Require().NoError(err)
	suite.NotEmpty(result.BuildVersion)
}

func (suite *SystemHandlerSuite) TestGetHostnameHandler_Success() {
	expectedHostname := "test-host"
	mock.When(suite.mockHostService.GetHostName()).ThenReturn(expectedHostname, nil).Verify(matchers.Times(1))

	resp := suite.testAPI.Get("/hostname")
	suite.Equal(http.StatusOK, resp.Code)

	var result string
	err := json.Unmarshal(resp.Body.Bytes(), &result)
	suite.Require().NoError(err)
	suite.Equal(expectedHostname, result)
}

func (suite *SystemHandlerSuite) TestGetHostnameHandler_ServiceError() {
	serviceErr := errors.New("failed to get hostname from service")
	mock.When(suite.mockHostService.GetHostName()).ThenReturn("", serviceErr).Verify(matchers.Times(1))

	resp := suite.testAPI.Get("/hostname")
	// Huma typically maps service errors to 500 by default unless specific error mapping is done.
	suite.Equal(http.StatusInternalServerError, resp.Code)

	// You might want to check the error message in the response if Huma passes it through.
	// For example:
	// var errResp huma.ErrorModel
	// err := json.Unmarshal(resp.Body.Bytes(), &errResp)
	// suite.Require().NoError(err)
	// suite.Contains(errResp.Detail, "failed to get hostname from service")
}

func (suite *SystemHandlerSuite) TestGetNICsHandler_ReturnsInterfaces() {
	expected, err := net.InterfacesWithContext(suite.ctx)
	suite.Require().NoError(err)

	resp := suite.testAPI.Get("/nics")
	suite.Equal(http.StatusOK, resp.Code)

	var result []net.InterfaceStat
	err = json.Unmarshal(resp.Body.Bytes(), &result)
	suite.Require().NoError(err)
	// Filter expected to exclude veth* interfaces
	filteredExpected := make([]net.InterfaceStat, 0, len(expected))
	for _, nic := range expected {
		if !strings.HasPrefix(nic.Name, "veth") {
			filteredExpected = append(filteredExpected, nic)
		}
	}
	suite.Len(result, len(filteredExpected))
}

func (suite *SystemHandlerSuite) TestGetNICsHandler_FiltersVethInterfaces() {
	// Test that veth* interfaces are filtered from the response
	resp := suite.testAPI.Get("/nics")
	suite.Equal(http.StatusOK, resp.Code)

	var result []net.InterfaceStat
	err := json.Unmarshal(resp.Body.Bytes(), &result)
	suite.Require().NoError(err)

	// Verify no veth interfaces are in the result
	for _, nic := range result {
		suite.NotContains(nic.Name, "veth", "veth interfaces should be filtered out")
	}
}

func (suite *SystemHandlerSuite) TestGetCapabilitiesHandler_Success() {
	// This test checks that the endpoint returns successfully
	// QUIC support detection depends on the actual system state
	resp := suite.testAPI.Get("/capabilities")
	suite.Equal(http.StatusOK, resp.Code)

	var result dto.SystemCapabilities
	err := json.Unmarshal(resp.Body.Bytes(), &result)
	suite.Require().NoError(err)

	// We can't assert the actual value of SupportsQUIC as it depends on the system
	// but we can verify all fields exist and have correct types
	suite.IsType(false, result.SupportsQUIC)
	suite.IsType(false, result.HasKernelModule)
	suite.IsType("", result.SambaVersion)
	suite.IsType(false, result.SambaVersionSufficient)
	// UnsupportedReason is optional

	// If QUIC is not supported, there should be a reason
	if !result.SupportsQUIC {
		suite.NotEmpty(result.UnsupportedReason)
	}
}

func (suite *SystemHandlerSuite) TestHandleCommandOutput_ReturnsBufferedSnapshot() {
	snapshot, err := suite.commandExecutor.Execute(
		suite.ctx,
		"cmd-backfill",
		"Filesystem Check",
		"sh",
		"-c",
		"printf 'fsck.fat 4.2 (2021-01-31)\\n'; printf '/dev/demo: 9 files, 621/16343 clusters\\n'; printf 'exit status 1\\n' >&2; exit 1",
	)
	suite.Error(err)
	suite.False(snapshot.Success)

	resp := suite.testAPI.Get("/command_output?execution_id=" + url.QueryEscape(snapshot.ExecutionID))
	suite.Equal(http.StatusOK, resp.Code)

	var result dto.CommandExecutionSnapshot
	err = json.Unmarshal(resp.Body.Bytes(), &result)
	suite.Require().NoError(err)
	suite.Equal(snapshot.ExecutionID, result.ExecutionID)
	suite.Len(result.Lines, 3)

	var seenStart, seenSummary, seenStderr bool
	for _, line := range result.Lines {
		switch {
		case line.Line == "fsck.fat 4.2 (2021-01-31)":
			seenStart = true
		case line.Line == "/dev/demo: 9 files, 621/16343 clusters":
			seenSummary = true
		case line.Channel == dto.CommandOutputChannelStderr && strings.Contains(line.Line, "exit status 1"):
			seenStderr = true
		}
	}

	suite.True(seenStart, "expected the initial stdout line in the buffered snapshot")
	suite.True(seenSummary, "expected the later stdout summary line in the buffered snapshot")
	suite.True(seenStderr, "expected the stderr line in the buffered snapshot")
	if result.Error != "" {
		suite.Contains(result.Error, "exit status 1")
	}
}

// TestHandleMdnsEvents_DocStubReturnsError verifies the doc-stub endpoint that
// anchors the MdnsRegisterNotification WebSocket event schema always returns an
// error — actual mDNS events are delivered over the WebSocket connection.
func (suite *SystemHandlerSuite) TestHandleMdnsEvents_DocStubReturnsError() {
	resp := suite.testAPI.Get("/mdns_events")
	suite.Equal(http.StatusInternalServerError, resp.Code)
}

// TestHandleCommandEvents_DocStubReturnsError verifies the doc-stub endpoint
// that anchors the command event schemas always returns an error — actual
// command events are delivered over the WebSocket connection.
func (suite *SystemHandlerSuite) TestHandleCommandEvents_DocStubReturnsError() {
	resp := suite.testAPI.Get("/command_events")
	suite.Equal(http.StatusInternalServerError, resp.Code)
}

// TestHandleRcloneEvents_DocStubReturnsError verifies the doc-stub endpoint
// that anchors the RcloneTask WebSocket event schema always returns an error —
// actual rclone task events are delivered over the WebSocket connection.
func (suite *SystemHandlerSuite) TestHandleRcloneEvents_DocStubReturnsError() {
	resp := suite.testAPI.Get("/rclone_events")
	suite.Equal(http.StatusInternalServerError, resp.Code)
}
