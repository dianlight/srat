package api_test

import (
	"context"
	"encoding/json"
	"net/http"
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
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
)

// SystemWelcomeSuite verifies that GET /api/welcome uses the broadcaster's
// WS hello payload, so REST and WS expose the same build_version (issue #1699).
type SystemWelcomeSuite struct {
	suite.Suite
	handler         *api.SystemHanler
	mockBroadcaster service.BroadcasterServiceInterface
	app             *fxtest.App
	testAPI         humatest.TestAPI
}

func TestSystemWelcomeSuite(t *testing.T) {
	suite.Run(t, new(SystemWelcomeSuite))
}

func (suite *SystemWelcomeSuite) SetupTest() {
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) {
				return context.WithCancel(context.WithValue(context.Background(), ctxkeys.WaitGroup, &sync.WaitGroup{}))
			},
			func() commandexec.Executor { return commandexec.NewCommandExecutor(nil) },
			mock.Mock[service.HostServiceInterface],
			mock.Mock[service.BroadcasterServiceInterface],
			api.NewSystemHanler,
		),
		fx.Populate(&suite.handler),
		fx.Populate(&suite.mockBroadcaster),
	)
	suite.app.RequireStart()

	_, testAPI := humatest.New(suite.T())
	suite.handler.RegisterSystemHanler(testAPI)
	suite.testAPI = testAPI
}

func (suite *SystemWelcomeSuite) TearDownTest() {
	if suite.app != nil {
		suite.app.RequireStop()
	}
}

func (suite *SystemWelcomeSuite) TestWelcomeUsesBroadcasterPayload() {
	want := dto.Welcome{
		Message:       "Welcome to SRAT WebSocket",
		BuildVersion:  "2026.11.0 (a26410d1 2026-11-16T21:09:47)",
		SecureMode:    true,
		ProtectedMode: false,
	}
	mock.When(suite.mockBroadcaster.GetWelcomeMessage()).ThenReturn(want)

	resp := suite.testAPI.Get("/welcome")
	suite.Equal(http.StatusOK, resp.Code)

	var result dto.Welcome
	err := json.Unmarshal(resp.Body.Bytes(), &result)
	suite.Require().NoError(err)
	suite.Equal(want.BuildVersion, result.BuildVersion)
	suite.Equal(want.Message, result.Message)
	suite.Equal(want.SecureMode, result.SecureMode)
}
