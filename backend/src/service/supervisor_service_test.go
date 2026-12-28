package service_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"testing"

	"github.com/angusgmorrison/logfusc"
	"github.com/dianlight/srat/dbom"
	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/homeassistant/mount"
	"github.com/dianlight/srat/service"
	"github.com/ovechkin-dm/mockio/v2/matchers"
	"github.com/ovechkin-dm/mockio/v2/mock"
	"github.com/stretchr/testify/suite"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
)

type SupervisorServiceSuite struct {
	suite.Suite
	supervisorService service.SupervisorServiceInterface
	mountClient       mount.ClientWithResponsesInterface
	//propertyRepo      repository.PropertyRepositoryInterface
	shareService service.ShareServiceInterface
	app          *fxtest.App
}

func TestSupervisorServiceSuite(t *testing.T) {
	suite.Run(t, new(SupervisorServiceSuite))
}

func (suite *SupervisorServiceSuite) SetupTest() {
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) {
				return context.WithCancel(context.Background())
			},
			/*
				func() *config.DefaultConfig {
					var nconfig config.Config
					buffer, err := templates.Default_Config_content.ReadFile("default_config.json")
					if err != nil {
						log.Fatalf("Cant read default config file %#+v", err)
					}
					err = nconfig.LoadConfigBuffer(buffer) // Assign to existing err
					if err != nil {
						log.Fatalf("Cant load default config from buffer %#+v", err)
					}
					return &config.DefaultConfig{Config: nconfig}
				},
			*/
			func() *dto.ContextState {
				return &dto.ContextState{
					HACoreReady:    true,
					SupervisorURL:  "http://supervisor",
					AddonIpAddress: "172.30.32.1",
					DatabasePath:   "file::memory:?cache=shared&_pragma=foreign_keys(1)",
				}
			},
			dbom.NewDB,
			service.NewSupervisorService,
			service.NewSettingService,
			events.NewEventBus,
			//	repository.NewPropertyRepositoryRepository,
			mock.Mock[mount.ClientWithResponsesInterface],
			mock.Mock[service.ShareServiceInterface],
			mock.Mock[service.DirtyDataServiceInterface],
		),
		fx.Populate(&suite.supervisorService),
		fx.Populate(&suite.mountClient),
		//fx.Populate(&suite.propertyRepo),
		fx.Populate(&suite.shareService),
	)
	suite.app.RequireStart()
}

func (suite *SupervisorServiceSuite) TearDownTest() {
	suite.app.RequireStop()
}

func (suite *SupervisorServiceSuite) TestNetworkGetAllMounted_HACoreNotReady() {
	// Create a new state with HACoreReady = false
	suite.app.RequireStop()
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) {
				return context.WithCancel(context.Background())
			},
			func() *dto.ContextState {
				return &dto.ContextState{
					HACoreReady: false,
				}
			},
			service.NewSupervisorService,
			events.NewEventBus,
			//repository.NewPropertyRepositoryRepository,
			mock.Mock[mount.ClientWithResponsesInterface],
			//mock.Mock[repository.PropertyRepositoryInterface],
			mock.Mock[service.ShareServiceInterface],
			mock.Mock[service.DirtyDataServiceInterface],
			mock.Mock[service.SettingServiceInterface],
		),
		fx.Populate(&suite.supervisorService),
	)
	suite.app.RequireStart()

	// Execute
	mounts, err := suite.supervisorService.NetworkGetAllMounted(context.Background())

	// Assert
	suite.Error(err)
	suite.Nil(mounts)
	suite.Contains(err.Error(), "HA Core is not ready")
}

func (suite *SupervisorServiceSuite) TestNetworkGetAllMounted_Success() {
	// Setup mock response
	mockResponse := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{
					{
						Name:   new("share1"),
						Server: new("172.30.32.1"),
					},
					{
						Name:   new("share2"),
						Server: new("172.30.32.1"),
					},
					{
						Name:   new("other-share"),
						Server: new("192.168.1.100"), // Different server
					},
				},
			},
		},
	}

	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(mockResponse, nil)

	// Execute
	mounts, err := suite.supervisorService.NetworkGetAllMounted(context.Background())

	// Assert
	suite.NoError(err)
	suite.NotNil(mounts)
	suite.Len(mounts, 2) // Only shares from our addon IP
}

func (suite *SupervisorServiceSuite) TestNetworkUnmountShare_HACoreNotReady() {
	// Create a new state with HACoreReady = false
	suite.app.RequireStop()
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) {
				return context.WithCancel(context.Background())
			},
			func() *dto.ContextState {
				return &dto.ContextState{
					HACoreReady: false,
				}
			},
			service.NewSupervisorService,
			events.NewEventBus,
			mock.Mock[mount.ClientWithResponsesInterface],
			//mock.Mock[repository.PropertyRepositoryInterface],
			mock.Mock[service.ShareServiceInterface],
			mock.Mock[service.DirtyDataServiceInterface],
			mock.Mock[service.SettingServiceInterface],
		),
		fx.Populate(&suite.supervisorService),
	)
	suite.app.RequireStart()

	// Execute
	err := suite.supervisorService.NetworkUnmountShare(context.Background(), "test-share")

	// Assert
	suite.Error(err)
	suite.Contains(err.Error(), "HA Core is not ready")
}

func (suite *SupervisorServiceSuite) TestNetworkUnmountShare_Success() {
	// Setup mock response
	mockResponse := &mount.RemoveMountResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok"}`),
	}

	mockGetResponse := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{
					{
						Name:   new("test-share"),
						Server: new("172.30.32.1"),
					},
				},
			},
		},
	}

	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).ThenReturn(mockResponse, nil)
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(mockGetResponse, nil)

	// Execute
	err := suite.supervisorService.NetworkUnmountShare(context.Background(), "test-share")

	// Assert
	suite.NoError(err)
	_, _ = mock.Verify(suite.mountClient, matchers.Times(1)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
}

func (suite *SupervisorServiceSuite) TestNetworkUnmountShare_ErrorResponse() {
	// Setup mock response with error
	mockResponse := &mount.RemoveMountResponse{
		HTTPResponse: &http.Response{StatusCode: 500},
		Body:         []byte(`{"error":"internal server error"}`),
	}

	mockGetResponse := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 500},
		Body:         []byte(`{"error":"internal server error"}`),
	}

	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).ThenReturn(mockResponse, nil)
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(mockGetResponse, nil)

	// Execute
	err := suite.supervisorService.NetworkUnmountShare(context.Background(), "test-share")

	// Assert
	suite.Error(err)
	suite.Contains(err.Error(), "500")
}

func (suite *SupervisorServiceSuite) TestNetworkGetAllMounted_ErrorFromClient() {
	// Setup mock with client error
	mockResponse := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 500},
		Body:         []byte(`{"error":"internal server error"}`),
	}

	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(mockResponse, nil)

	// Execute
	mounts, err := suite.supervisorService.NetworkGetAllMounted(context.Background())

	// Assert
	suite.Error(err)
	suite.Nil(mounts)
}

func (suite *SupervisorServiceSuite) TestNetworkMountShare_CreateSuccess() {
	// Setup mock responses
	getMountsResponse := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{},
			},
		},
	}

	createMountResponse := &mount.CreateMountResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok"}`),
	}

	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(getMountsResponse, nil)
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).ThenReturn(createMountResponse, nil)
	//mock.When(suite.propertyRepo.Value(mock.Any[string]())).ThenReturn("test-password", nil)

	// Execute
	testShare := dto.SharedResource{
		Name:  "test-share",
		Usage: "media",
	}
	err := suite.supervisorService.NetworkMountShare(context.Background(), testShare)

	// Assert
	suite.Require().NoError(err)
	_, _ = mock.Verify(suite.mountClient, matchers.Times(1)).CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())
}

// TestNetworkMountShare_HyphenatedNameSanitizesMountName asserts that share names
// with hyphens (allowed at creation) sanitize mount.Name to underscore form while
// preserving the raw SMB share in mount.Share (issue #1299).
func (suite *SupervisorServiceSuite) TestNetworkMountShare_HyphenatedNameSanitizesMountName() {
	getMountsResponse := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{},
			},
		},
	}

	mountCaptor := mock.Captor[mount.Mount]()
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(getMountsResponse, nil)
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mountCaptor.Capture())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	testShare := dto.SharedResource{
		Name:  "test-share-1790832463",
		Usage: "media",
	}
	err := suite.supervisorService.NetworkMountShare(context.Background(), testShare)

	suite.Require().NoError(err)
	captured := mountCaptor.Last()
	suite.Require().NotNil(captured.Name)
	suite.Equal("test_share_1790832463", *captured.Name, "mount.Name must replace hyphens with underscores")
	suite.Require().NotNil(captured.Share)
	suite.Equal("test-share-1790832463", *captured.Share, "mount.Share must keep raw SMB share name")
}

func (suite *SupervisorServiceSuite) TestNetworkMountShare_Create400WithRetrySuccess() {
	// Setup mock responses - first create fails with 400, then remove succeeds, then create succeeds
	getMountsResponse := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{},
			},
		},
	}

	createMountResponse400 := &mount.CreateMountResponse{
		HTTPResponse: &http.Response{StatusCode: 400},
		Body:         []byte(`{"result":"error","message":"Could not mount bind_test-share due to: Unit mnt-data-supervisor-media-test-share.mount was already loaded or has a fragment file."}`),
	}

	removeMountResponse := &mount.RemoveMountResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok"}`),
	}

	createMountResponse200 := &mount.CreateMountResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok"}`),
	}

	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(getMountsResponse, nil)
	// First create call returns 400
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(createMountResponse400, nil).
		ThenReturn(createMountResponse200, nil) // Second call succeeds
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).ThenReturn(removeMountResponse, nil)
	//mock.When(suite.propertyRepo.Value(mock.Any[string]())).ThenReturn("test-password", nil)

	// Execute
	testShare := dto.SharedResource{
		Name:  "test-share",
		Usage: "media",
	}
	err := suite.supervisorService.NetworkMountShare(context.Background(), testShare)

	// Assert
	suite.NoError(err)
	_, _ = mock.Verify(suite.mountClient, matchers.Times(2)).CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())
	_, _ = mock.Verify(suite.mountClient, matchers.Times(1)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
}

func (suite *SupervisorServiceSuite) TestNetworkMountShare_Create400WithRetryFail() {
	// Setup mock responses - create fails with 400, remove succeeds, but retry also fails
	getMountsResponse := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{},
			},
		},
	}

	createMountResponse400 := &mount.CreateMountResponse{
		HTTPResponse: &http.Response{StatusCode: 400},
		Body:         []byte(`{"result":"error","message":"Could not mount"}`),
	}

	removeMountResponse := &mount.RemoveMountResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok"}`),
	}

	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(getMountsResponse, nil)
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).ThenReturn(createMountResponse400, nil)
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).ThenReturn(removeMountResponse, nil)
	//mock.When(suite.propertyRepo.Value(mock.Any[string]())).ThenReturn("test-password", nil)

	// Execute
	testShare := dto.SharedResource{
		Name:  "test-share",
		Usage: "media",
	}
	err := suite.supervisorService.NetworkMountShare(context.Background(), testShare)

	// Assert
	suite.Error(err)
	suite.Contains(err.Error(), "after removing stale mount")
	_, _ = mock.Verify(suite.mountClient, matchers.Times(2)).CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())
	_, _ = mock.Verify(suite.mountClient, matchers.Times(1)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
}

func (suite *SupervisorServiceSuite) TestNetworkMountShare_Create400WithRemoveFail() {
	// Setup mock responses - create fails with 400, remove also fails
	getMountsResponse := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{},
			},
		},
	}

	createMountResponse400 := &mount.CreateMountResponse{
		HTTPResponse: &http.Response{StatusCode: 400},
		Body:         []byte(`{"result":"error","message":"Could not mount"}`),
	}

	removeMountResponse500 := &mount.RemoveMountResponse{
		HTTPResponse: &http.Response{StatusCode: 500},
		Body:         []byte(`{"result":"error"}`),
	}

	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(getMountsResponse, nil)
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).ThenReturn(createMountResponse400, nil)
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).ThenReturn(removeMountResponse500, nil)
	//mock.When(suite.propertyRepo.Value(mock.Any[string]())).ThenReturn("test-password", nil)

	// Execute
	testShare := dto.SharedResource{
		Name:  "test-share",
		Usage: "media",
	}
	err := suite.supervisorService.NetworkMountShare(context.Background(), testShare)

	// Assert
	suite.Error(err)
	suite.Contains(err.Error(), "Error creating mount")
	// Only one create attempt since remove failed
	_, _ = mock.Verify(suite.mountClient, matchers.Times(1)).CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())
	_, _ = mock.Verify(suite.mountClient, matchers.Times(1)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
}

// TestNetworkMountShare_Issue221_ExactScenario tests the exact scenario described in issue #221
// This test reproduces the specific error message: "Unit was already loaded or has a fragment file"
func (suite *SupervisorServiceSuite) TestNetworkMountShare_Issue221_ExactScenario() {
	// Setup mock responses - simulating the exact issue #221 scenario
	getMountsResponse := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{}, // Mount doesn't appear in list but systemd unit exists
			},
		},
	}

	// Exact error message from issue #221
	createMountResponse400 := &mount.CreateMountResponse{
		HTTPResponse: &http.Response{StatusCode: 400},
		Body:         []byte(`{"result":"error","message":"Could not mount bind_backup-share due to: Unit mnt-data-supervisor-backup-backup-share.mount was already loaded or has a fragment file."}`),
	}

	removeMountResponse := &mount.RemoveMountResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok"}`),
	}

	createMountResponse200 := &mount.CreateMountResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok"}`),
	}

	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(getMountsResponse, nil)
	// First create call returns 400 with exact error from issue #221
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(createMountResponse400, nil).
		ThenReturn(createMountResponse200, nil) // Second call succeeds
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).ThenReturn(removeMountResponse, nil)
	//mock.When(suite.propertyRepo.Value(mock.Any[string]())).ThenReturn("test-password", nil)

	// Execute with a backup share (as in the issue)
	testShare := dto.SharedResource{
		Name:  "backup-share",
		Usage: "backup",
	}
	err := suite.supervisorService.NetworkMountShare(context.Background(), testShare)

	// Assert - the fix should handle this gracefully
	suite.NoError(err, "Issue #221 fix should handle stale systemd units")
	_, _ = mock.Verify(suite.mountClient, matchers.Times(2)).CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())
	_, _ = mock.Verify(suite.mountClient, matchers.Times(1)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
}

// TestNetworkMountShare_DoesNotPushUsageToMount asserts that a Usage mismatch
// between SRAT and Home Assistant never causes SRAT to overwrite the mount's
// usage. HA owns Usage for mounts it manages (issue #1646).
func (suite *SupervisorServiceSuite) TestNetworkMountShare_DoesNotPushUsageToMount() {
	getMountsResponse := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{
					{
						Name:   new("test_share"),
						State:  new("active"),
						Type:   new(mount.MountType("cifs")),
						Usage:  new(mount.MountUsage("media")),
						Server: new("172.30.32.1"),
					},
				},
			},
		},
	}

	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(getMountsResponse, nil)

	testShare := dto.SharedResource{
		Name:  "test-share",
		Usage: "backup",
	}
	err := suite.supervisorService.NetworkMountShare(context.Background(), testShare)

	suite.Require().NoError(err)
	_, _ = mock.Verify(suite.mountClient, matchers.Times(0)).UpdateMountWithResponse(
		mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount](),
	)
}

// TestNetworkMountShare_Update400_NoRetryLogic tests the scenario where an update fails with 400
// With the fix, this should now use retry logic to recover
func (suite *SupervisorServiceSuite) TestNetworkMountShare_Update400_NoRetryLogic() {
	// Setup mock responses - mount exists but update fails with 400
	getMountsResponse := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[{"name":"test_share","server":"172.30.32.1","usage":"media","state":"inactive"}]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{
					{
						Name:   new("test_share"),
						Server: new("172.30.32.1"),
						Usage:  new(mount.MountUsage("media")),
						State:  new("inactive"), // Inactive state triggers update
					},
				},
			},
		},
	}

	getMountsResponse2 := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{},
			},
		},
	}

	updateMountResponse400 := &mount.UpdateMountResponse{
		HTTPResponse: &http.Response{StatusCode: 400},
		Body:         []byte(`{"result":"error","message":"Could not update mount due to: Unit was already loaded or has a fragment file."}`),
	}

	removeMountResponse := &mount.RemoveMountResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok"}`),
	}

	createMountResponse200 := &mount.CreateMountResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok"}`),
	}

	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).
		ThenReturn(getMountsResponse, nil).
		ThenReturn(getMountsResponse2, nil) // Second call after remove shows no mounts
	mock.When(suite.mountClient.UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())).ThenReturn(updateMountResponse400, nil)
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).ThenReturn(removeMountResponse, nil)
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).ThenReturn(createMountResponse200, nil)
	//mock.When(suite.propertyRepo.Value(mock.Any[string]())).ThenReturn("test-password", nil)

	// Execute
	testShare := dto.SharedResource{
		Name:  "test-share",
		Usage: "media",
	}
	err := suite.supervisorService.NetworkMountShare(context.Background(), testShare)

	// Assert - with retry logic, this should now succeed
	suite.NoError(err, "Update path now has retry logic for 400 errors")
	_, _ = mock.Verify(suite.mountClient, matchers.Times(1)).UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())
	_, _ = mock.Verify(suite.mountClient, matchers.Times(1)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
	_, _ = mock.Verify(suite.mountClient, matchers.Times(1)).CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())
}

// TestNetworkMountShare_Update400_WithRetryLogic tests the retry logic for update operations
// This verifies the fix for the update path to handle stale systemd units (extension of issue #221)
func (suite *SupervisorServiceSuite) TestNetworkMountShare_Update400_WithRetryLogic() {
	// Setup mock responses - mount exists but update fails with 400, then succeeds after remove+recreate
	getMountsResponse := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[{"name":"test_share","server":"172.30.32.1","usage":"share","state":"inactive"}]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{
					{
						Name:   new("test_share"),
						Server: new("172.30.32.1"),
						Usage:  new(mount.MountUsage("share")),
						State:  new("inactive"), // Inactive state triggers update
					},
				},
			},
		},
	}

	getMountsResponse2 := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{},
			},
		},
	}

	updateMountResponse400 := &mount.UpdateMountResponse{
		HTTPResponse: &http.Response{StatusCode: 400},
		Body:         []byte(`{"result":"error","message":"Could not update mount due to: Unit was already loaded or has a fragment file."}`),
	}

	removeMountResponse := &mount.RemoveMountResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok"}`),
	}

	createMountResponse200 := &mount.CreateMountResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok"}`),
	}

	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).
		ThenReturn(getMountsResponse, nil).
		ThenReturn(getMountsResponse2, nil)
	mock.When(suite.mountClient.UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())).ThenReturn(updateMountResponse400, nil)
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).ThenReturn(removeMountResponse, nil)
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).ThenReturn(createMountResponse200, nil)
	//mock.When(suite.propertyRepo.Value(mock.Any[string]())).ThenReturn("test-password", nil)

	// Execute
	testShare := dto.SharedResource{
		Name:  "test-share",
		Usage: "media",
	}
	err := suite.supervisorService.NetworkMountShare(context.Background(), testShare)

	// Assert - with the fix, it should: attempt update -> get 400 -> remove -> create -> succeed
	suite.NoError(err)
	_, _ = mock.Verify(suite.mountClient, matchers.Times(1)).UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())
	_, _ = mock.Verify(suite.mountClient, matchers.Times(1)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
	_, _ = mock.Verify(suite.mountClient, matchers.Times(1)).CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())
}

// newNfsMountTestApp recreates the supervisor service app with a mocked SettingServiceInterface so
// each NFS/CIFS selection test can independently control the HAUseNFS setting.
// SupervisorURL "demo" is used so NetworkGetAllMounted returns an empty map without real API calls.
func (suite *SupervisorServiceSuite) newNfsMountTestApp() (settingService service.SettingServiceInterface) {
	suite.app.RequireStop()
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			func() *dto.ContextState {
				return &dto.ContextState{HACoreReady: true, SupervisorURL: "demo", AddonIpAddress: "172.30.32.1"}
			},
			service.NewSupervisorService,
			events.NewEventBus,
			mock.Mock[mount.ClientWithResponsesInterface],
			mock.Mock[service.ShareServiceInterface],
			mock.Mock[service.DirtyDataServiceInterface],
			mock.Mock[service.SettingServiceInterface],
		),
		fx.Populate(&suite.supervisorService),
		fx.Populate(&suite.mountClient),
		fx.Populate(&settingService),
	)
	suite.app.RequireStart()
	return settingService
}

// shareWithExportableFS returns a SharedResource whose partition filesystem has IsExportable set as specified.
func shareWithExportableFS(exportable bool) dto.SharedResource {
	return dto.SharedResource{
		Name:  "test-share",
		Usage: "media",
		MountPointData: &dto.MountPointData{
			Path: "/mnt/test",
			Partition: &dto.Partition{
				FilesystemInfo: &dto.FilesystemInfo{
					Support: &dto.FilesystemSupport{IsExportable: exportable},
				},
			},
		},
	}
}

// TestNetworkMountShare_UseNfsFalse_ExportableFS checks that useNfs=false always uses CIFS,
// even when the partition filesystem is NFS-exportable.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_UseNfsFalse_ExportableFS() {
	settingService := suite.newNfsMountTestApp()

	useNfs := false
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)

	mountCaptor := mock.Captor[mount.Mount]()
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mountCaptor.Capture())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), shareWithExportableFS(true))

	suite.Require().NoError(err)
	captured := mountCaptor.Last()
	suite.Require().NotNil(captured.Type)
	suite.Equal(mount.MountType("cifs"), *captured.Type, "useNfs=false with exportable fs should use CIFS")
}

// TestNetworkMountShare_UseNfsFalse_NonExportableFS checks that useNfs=false always uses CIFS
// when the partition filesystem is not NFS-exportable.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_UseNfsFalse_NonExportableFS() {
	settingService := suite.newNfsMountTestApp()

	useNfs := false
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)

	mountCaptor := mock.Captor[mount.Mount]()
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mountCaptor.Capture())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), shareWithExportableFS(false))

	suite.Require().NoError(err)
	captured := mountCaptor.Last()
	suite.Require().NotNil(captured.Type)
	suite.Equal(mount.MountType("cifs"), *captured.Type, "useNfs=false with non-exportable fs should use CIFS")
}

// TestNetworkMountShare_UseNfsTrue_ExportableFS checks that useNfs=true with an NFS-exportable
// partition selects NFS as the mount protocol.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_UseNfsTrue_ExportableFS() {
	settingService := suite.newNfsMountTestApp()

	useNfs := true
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)

	mountCaptor := mock.Captor[mount.Mount]()
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mountCaptor.Capture())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), shareWithExportableFS(true))

	suite.Require().NoError(err)
	captured := mountCaptor.Last()
	suite.Require().NotNil(captured.Type)
	suite.Equal(mount.MountType("nfs"), *captured.Type, "useNfs=true with exportable fs should use NFS")
	suite.Require().NotNil(captured.Path)
	suite.Equal("test", *captured.Path, "NFS mount should set the share path")
}

// TestNetworkMountShare_UseNfsTrue_SubfolderShare checks that Home Assistant
// mounts the folder of a subfolder share (issue #184), matching its NFS export.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_UseNfsTrue_SubfolderShare() {
	settingService := suite.newNfsMountTestApp()

	useNfs := true
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)

	mountCaptor := mock.Captor[mount.Mount]()
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mountCaptor.Capture())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	share := shareWithExportableFS(true)
	share.Subfolder = new("Rodina/photos")
	err := suite.supervisorService.NetworkMountShare(context.Background(), share)

	suite.Require().NoError(err)
	captured := mountCaptor.Last()
	suite.Require().NotNil(captured.Path)
	suite.Equal("test/Rodina/photos", *captured.Path, "NFS mount should point at the share subfolder")
}

// TestNetworkMountShare_UseNfsTrue_NonExportableFS checks that useNfs=true falls back to CIFS
// when the partition filesystem is not NFS-exportable.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_UseNfsTrue_NonExportableFS() {
	settingService := suite.newNfsMountTestApp()

	useNfs := true
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)

	mountCaptor := mock.Captor[mount.Mount]()
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mountCaptor.Capture())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), shareWithExportableFS(false))

	suite.Require().NoError(err)
	captured := mountCaptor.Last()
	suite.Require().NotNil(captured.Type)
	suite.Equal(mount.MountType("cifs"), *captured.Type, "useNfs=true with non-exportable fs should fall back to CIFS")
}

// newTargetNotEmptyTestApp recreates the supervisor service app with mocked
// SettingServiceInterface and ProblemServiceInterface so mount-target-not-empty
// handling (issue #1358) can be verified in isolation.
// SupervisorURL "demo" makes NetworkGetAllMounted return an empty map.
func (suite *SupervisorServiceSuite) newTargetNotEmptyTestApp() (service.SettingServiceInterface, service.ProblemServiceInterface) {
	suite.app.RequireStop()
	var settingService service.SettingServiceInterface
	var problemService service.ProblemServiceInterface
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			func() *dto.ContextState {
				return &dto.ContextState{HACoreReady: true, SupervisorURL: "demo", AddonIpAddress: "172.30.32.1"}
			},
			service.NewSupervisorService,
			events.NewEventBus,
			mock.Mock[mount.ClientWithResponsesInterface],
			mock.Mock[service.ShareServiceInterface],
			mock.Mock[service.DirtyDataServiceInterface],
			mock.Mock[service.SettingServiceInterface],
			mock.Mock[service.ProblemServiceInterface],
		),
		fx.Populate(&suite.supervisorService),
		fx.Populate(&suite.mountClient),
		fx.Populate(&settingService),
		fx.Populate(&problemService),
	)
	suite.app.RequireStart()
	return settingService, problemService
}

// TestNetworkMountShare_Create400_TargetNotEmpty_WarnsAndNotifies verifies issue
// #1358: a 400 with error_key mount_target_not_empty_error must NOT return an
// error (no repeated Sentry reports), must NOT attempt RemoveMount (never touch
// user data), and must raise a ProblemService notice naming the exact path.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_Create400_TargetNotEmpty_WarnsAndNotifies() {
	settingService, problemService := suite.newTargetNotEmptyTestApp()

	useNfs := false
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)

	body := `{"result":"error","message":"Cannot mount nasshare because there is existing data at /data/share/nasshare. Move it away first, then retry","error_key":"mount_target_not_empty_error"}`
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 400}, Body: []byte(body)}, nil)
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).
		ThenReturn(&mount.RemoveMountResponse{HTTPResponse: &http.Response{StatusCode: 500}, Body: []byte(`{"result":"error"}`)}, nil)

	upsertCaptor := mock.Captor[*dto.Problem]()
	mock.When(problemService.Get(mock.Any[string]())).ThenReturn(nil, context.DeadlineExceeded)
	mock.When(problemService.Upsert(upsertCaptor.Capture())).
		ThenReturn(&dto.Problem{}, nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), dto.SharedResource{
		Name:  "nasshare",
		Usage: "media",
	})

	suite.Require().NoError(err, "target-not-empty must not surface as an error (no Sentry spam)")
	_, _ = mock.Verify(suite.mountClient, matchers.Times(0)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
	_, _ = mock.Verify(problemService, matchers.Times(1)).Upsert(mock.Any[*dto.Problem]())
	upserted := upsertCaptor.Last()
	suite.Require().NotNil(upserted, "a Problem notice must be raised")
	suite.Contains(upserted.Description, "/data/share/nasshare", "notice must name the exact path")
	suite.Contains(upserted.ProblemKey, "nasshare", "problem key must be per-share")
}

// TestNetworkMountShare_Create400_OtherErrorKey_StillErrors verifies that genuine
// supervisor 400s (other error keys) keep reporting with request context.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_Create400_OtherErrorKey_StillErrors() {
	settingService, _ := suite.newTargetNotEmptyTestApp()

	useNfs := false
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)

	body := `{"result":"error","message":"boom","error_key":"some_other_error"}`
	removeResp := &mount.RemoveMountResponse{HTTPResponse: &http.Response{StatusCode: 500}, Body: []byte(`{"result":"error"}`)}
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 400}, Body: []byte(body)}, nil)
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).ThenReturn(removeResp, nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), dto.SharedResource{
		Name:  "nasshare",
		Usage: "media",
	})

	suite.Require().Error(err, "genuine 400s must still report")
	suite.Contains(err.Error(), "Error creating mount")
}

// TestNetworkMountShare_CreateSuccess_DismissesTargetNotEmptyProblem verifies the
// notice is cleared best-effort once the mount succeeds.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_CreateSuccess_DismissesTargetNotEmptyProblem() {
	settingService, problemService := suite.newTargetNotEmptyTestApp()

	useNfs := false
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)
	mock.When(problemService.Dismiss(mock.Any[string]())).ThenReturn(nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), dto.SharedResource{
		Name:  "nasshare",
		Usage: "media",
	})

	suite.Require().NoError(err)
	_ = mock.Verify(problemService, matchers.Times(1)).Dismiss(mock.Exact("supervisor_mount_target_not_empty_nasshare"))
}

// TestNetworkMountShare_Update400_TargetNotEmpty_WarnsAndNotifies verifies issue
// #1358 on the update path: same warn-plus-notice, no error, no RemoveMount.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_Update400_TargetNotEmpty_WarnsAndNotifies() {
	suite.app.RequireStop()
	var settingService service.SettingServiceInterface
	var problemService service.ProblemServiceInterface
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			func() *dto.ContextState {
				return &dto.ContextState{HACoreReady: true, SupervisorURL: "http://supervisor", AddonIpAddress: "172.30.32.1"}
			},
			service.NewSupervisorService,
			events.NewEventBus,
			mock.Mock[mount.ClientWithResponsesInterface],
			mock.Mock[service.ShareServiceInterface],
			mock.Mock[service.DirtyDataServiceInterface],
			mock.Mock[service.SettingServiceInterface],
			mock.Mock[service.ProblemServiceInterface],
		),
		fx.Populate(&suite.supervisorService),
		fx.Populate(&suite.mountClient),
		fx.Populate(&settingService),
		fx.Populate(&problemService),
	)
	suite.app.RequireStart()

	useNfs := false
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)

	getMountsResponse := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{
					{
						Name:   new("test_share"),
						Server: new("172.30.32.1"),
						Usage:  new(mount.MountUsage("media")),
						State:  new("inactive"),
					},
				},
			},
		},
	}
	body := `{"result":"error","message":"Cannot mount test-share because there is existing data at /data/share/test_share. Move it away first, then retry","error_key":"mount_target_not_empty_error"}`
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(getMountsResponse, nil)
	mock.When(suite.mountClient.UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.UpdateMountResponse{HTTPResponse: &http.Response{StatusCode: 400}, Body: []byte(body)}, nil)

	upsertCaptor := mock.Captor[*dto.Problem]()
	mock.When(problemService.Get(mock.Any[string]())).ThenReturn(nil, context.DeadlineExceeded)
	mock.When(problemService.Upsert(upsertCaptor.Capture())).
		ThenReturn(&dto.Problem{}, nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), dto.SharedResource{
		Name:  "test-share",
		Usage: "media",
	})

	suite.Require().NoError(err, "target-not-empty on update must not surface as an error")
	_, _ = mock.Verify(suite.mountClient, matchers.Times(0)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
	_, _ = mock.Verify(problemService, matchers.Times(1)).Upsert(mock.Any[*dto.Problem]())
	upserted := upsertCaptor.Last()
	suite.Require().NotNil(upserted)
	suite.Contains(upserted.Description, "/data/share/test_share")
}

// TestNetworkMountShare_TargetNotEmpty_IgnoredHonored verifies a permanently
// ignored notice is never re-raised while the condition persists.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_TargetNotEmpty_IgnoredHonored() {
	settingService, problemService := suite.newTargetNotEmptyTestApp()

	useNfs := false
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)

	body := `{"result":"error","message":"Cannot mount nasshare because there is existing data at /data/share/nasshare. Move it away first, then retry","error_key":"mount_target_not_empty_error"}`
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 400}, Body: []byte(body)}, nil)
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).
		ThenReturn(&mount.RemoveMountResponse{HTTPResponse: &http.Response{StatusCode: 500}, Body: []byte(`{"result":"error"}`)}, nil)
	mock.When(problemService.Get(mock.Any[string]())).
		ThenReturn(&dto.Problem{ProblemKey: "supervisor_mount_target_not_empty_nasshare", Ignored: true}, nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), dto.SharedResource{
		Name:  "nasshare",
		Usage: "media",
	})

	suite.Require().NoError(err)
	_, _ = mock.Verify(problemService, matchers.Times(0)).Upsert(mock.Any[*dto.Problem]())
}

// TestNetworkMountShare_TargetNotEmpty_FallbackPath verifies the notice names
// the conventional target path when the supervisor message carries no path.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_TargetNotEmpty_FallbackPath() {
	settingService, problemService := suite.newTargetNotEmptyTestApp()

	useNfs := false
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)

	body := `{"result":"error","message":"target not empty","error_key":"mount_target_not_empty_error"}`
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 400}, Body: []byte(body)}, nil)
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).
		ThenReturn(&mount.RemoveMountResponse{HTTPResponse: &http.Response{StatusCode: 500}, Body: []byte(`{"result":"error"}`)}, nil)

	upsertCaptor := mock.Captor[*dto.Problem]()
	mock.When(problemService.Get(mock.Any[string]())).ThenReturn(nil, context.DeadlineExceeded)
	mock.When(problemService.Upsert(upsertCaptor.Capture())).
		ThenReturn(&dto.Problem{}, nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), dto.SharedResource{
		Name:  "nasshare",
		Usage: "media",
	})

	suite.Require().NoError(err)
	upserted := upsertCaptor.Last()
	suite.Require().NotNil(upserted)
	suite.Contains(upserted.Description, "/data/share/nasshare")
}

// TestNetworkMountShare_TargetNotEmpty_NilProblemService verifies the condition
// degrades to a warning without a notice when no ProblemService is wired.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_TargetNotEmpty_NilProblemService() {
	getMountsResponse := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{},
			},
		},
	}
	body := `{"result":"error","message":"Cannot mount nasshare because there is existing data at /data/share/nasshare. Move it away first, then retry","error_key":"mount_target_not_empty_error"}`
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(getMountsResponse, nil)
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 400}, Body: []byte(body)}, nil)
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).
		ThenReturn(&mount.RemoveMountResponse{HTTPResponse: &http.Response{StatusCode: 500}, Body: []byte(`{"result":"error"}`)}, nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), dto.SharedResource{
		Name:  "nasshare",
		Usage: "media",
	})

	suite.Require().NoError(err, "nil ProblemService must degrade to warn-only")
}

// NetworkUnmountAllShares should unmount all eligible shares (media/share/backup) that are currently mounted
func (suite *SupervisorServiceSuite) TestNetworkUnmountAllShares_Success() {
	// Shares configured in the system
	shares := []dto.SharedResource{
		{Name: "media1", Usage: "media", Status: &dto.SharedResourceStatus{IsValid: true}},
		{Name: "share2", Usage: "share", Status: &dto.SharedResourceStatus{IsValid: true}},
		{Name: "backup3", Usage: "backup", Status: &dto.SharedResourceStatus{IsValid: true}},
	}

	// All three are mounted in HA on our addon IP
	mountedResp := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{
					{Name: new("media1"), Server: new("172.30.32.1")},
					{Name: new("share2"), Server: new("172.30.32.1")},
					{Name: new("backup3"), Server: new("172.30.32.1")},
				},
			},
		},
	}

	mock.When(suite.shareService.ListShares()).
		ThenReturn(shares, nil).
		ThenReturn([]dto.SharedResource{}, nil) // prevent OnStop double-unmount
	// GetMounts will be called once per NetworkUnmountShare invocation; returning same response is fine
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(mountedResp, nil)
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).ThenReturn(&mount.RemoveMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	// Execute
	err := suite.supervisorService.NetworkUnmountAllShares(context.Background())

	// Assert
	suite.NoError(err)
	_, _ = mock.Verify(suite.mountClient, matchers.Times(3)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
}

// NetworkUnmountAllShares should skip disabled and invalid shares
func (suite *SupervisorServiceSuite) TestNetworkUnmountAllShares_SkipsDisabledAndInvalid() {
	disabled := new(true)
	shares := []dto.SharedResource{
		{Name: "disabled-media", Usage: "media", Disabled: disabled, Status: &dto.SharedResourceStatus{IsValid: true}},
		{Name: "invalid-share", Usage: "share", Status: &dto.SharedResourceStatus{IsValid: false}},
		{Name: "ok-backup", Usage: "backup", Status: &dto.SharedResourceStatus{IsValid: true}},
		{Name: "none-usage", Usage: "none", Status: &dto.SharedResourceStatus{IsValid: true}},
	}

	mountedResp := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{
					{Name: new("ok-backup"), Server: new("172.30.32.1")},
					{Name: new("disabled-media"), Server: new("172.30.32.1")},
					{Name: new("invalid-share"), Server: new("172.30.32.1")},
				},
			},
		},
	}

	mock.When(suite.shareService.ListShares()).
		ThenReturn(shares, nil).
		ThenReturn([]dto.SharedResource{}, nil) // prevent OnStop double-unmount
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(mountedResp, nil)
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).ThenReturn(&mount.RemoveMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	// Execute
	err := suite.supervisorService.NetworkUnmountAllShares(context.Background())

	// Assert: ok-backup and invalid-share (usage=share) should be unmounted
	suite.NoError(err)
	_, _ = mock.Verify(suite.mountClient, matchers.Times(2)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
}

// NetworkMountAllShares should do nothing when HA Core is not ready
func (suite *SupervisorServiceSuite) TestNetworkMountAllShares_HACoreNotReady() {
	// Recreate app with HACoreReady=false
	suite.app.RequireStop()
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			func() *dto.ContextState {
				return &dto.ContextState{HACoreReady: false, SupervisorURL: "http://supervisor", AddonIpAddress: "172.30.32.1"}
			},
			service.NewSupervisorService,
			events.NewEventBus,
			mock.Mock[mount.ClientWithResponsesInterface],
			//mock.Mock[repository.PropertyRepositoryInterface],
			mock.Mock[service.ShareServiceInterface],
			mock.Mock[service.DirtyDataServiceInterface],
			mock.Mock[service.SettingServiceInterface],
		),
		fx.Populate(&suite.supervisorService),
		fx.Populate(&suite.mountClient),
		//fx.Populate(&suite.propertyRepo),
		fx.Populate(&suite.shareService),
	)
	suite.app.RequireStart()

	// Execute
	err := suite.supervisorService.NetworkMountAllShares(context.Background())

	// Assert: no mount attempts
	suite.NoError(err)
	_, _ = mock.Verify(suite.mountClient, matchers.Times(0)).CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())
	_, _ = mock.Verify(suite.mountClient, matchers.Times(0)).UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())
}

// NetworkMountAllShares should skip when AddonIpAddress is empty
func (suite *SupervisorServiceSuite) TestNetworkMountAllShares_AddonIpEmpty() {
	// Recreate app with empty AddonIpAddress
	suite.app.RequireStop()
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			func() *dto.ContextState {
				return &dto.ContextState{HACoreReady: true, SupervisorURL: "http://supervisor", AddonIpAddress: ""}
			},
			service.NewSupervisorService,
			events.NewEventBus,
			mock.Mock[mount.ClientWithResponsesInterface],
			//mock.Mock[repository.PropertyRepositoryInterface],
			mock.Mock[service.ShareServiceInterface],
			mock.Mock[service.DirtyDataServiceInterface],
			mock.Mock[service.SettingServiceInterface],
		),
		fx.Populate(&suite.supervisorService),
		fx.Populate(&suite.mountClient),
		//fx.Populate(&suite.propertyRepo),
		fx.Populate(&suite.shareService),
	)
	suite.app.RequireStart()

	// Prepare shares (should be ignored due to empty AddonIp)
	mock.When(suite.shareService.ListShares()).ThenReturn([]dto.SharedResource{
		{Name: "media1", Usage: "media", Status: &dto.SharedResourceStatus{IsValid: true}},
	}, nil)
	// Ensure teardown does not panic when OnStop triggers unmount all: return empty mounts
	emptyResp := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{Data: &struct {
			DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
			Mounts             *[]mount.Mount `json:"mounts,omitempty"`
		}{Mounts: &[]mount.Mount{}}},
	}
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(emptyResp, nil)

	// Execute
	err := suite.supervisorService.NetworkMountAllShares(context.Background())

	// Assert
	suite.NoError(err)
	_, _ = mock.Verify(suite.mountClient, matchers.Times(0)).CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())
}

// NetworkMountAllShares mounts eligible shares and unmounts lost mounts
func (suite *SupervisorServiceSuite) TestNetworkMountAllShares_MountsEligibleAndUnmountsLost() {
	shares := []dto.SharedResource{
		{Name: "media1", Usage: "media", Status: &dto.SharedResourceStatus{IsValid: true}},
		{Name: "share2", Usage: "share", Status: &dto.SharedResourceStatus{IsValid: true}},
		{Name: "backup3", Usage: "backup", Status: &dto.SharedResourceStatus{IsValid: true}},
		{Name: "internalX", Usage: "internal", Status: &dto.SharedResourceStatus{IsValid: true}}, // ignored
	}

	// Sequence of GetMounts responses:
	// - First 3 calls (one per share) return empty list
	// - 4th call (networkUnmountLostShares) returns a list including an orphan share
	// - 5th call (NetworkUnmountShare) returns same list to confirm presence
	emptyResp := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{Data: &struct {
			DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
			Mounts             *[]mount.Mount `json:"mounts,omitempty"`
		}{Mounts: &[]mount.Mount{}}},
	}

	lostResp := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[{"name":"orphan-share","server":"172.30.32.1"},{"name":"external","server":"192.168.1.1"}]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{
					{Name: new("orphan-share"), Server: new("172.30.32.1")},
					{Name: new("external"), Server: new("192.168.1.1")},
				},
			},
		},
	}

	mock.When(suite.shareService.ListShares()).
		ThenReturn(shares, nil).
		ThenReturn([]dto.SharedResource{}, nil) // prevent OnStop extra actions
	//mock.When(suite.propertyRepo.Value(mock.Any[string]())).ThenReturn("test-password", nil)
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).
		ThenReturn(emptyResp, nil).
		ThenReturn(emptyResp, nil).
		ThenReturn(emptyResp, nil).
		ThenReturn(lostResp, nil).
		ThenReturn(lostResp, nil)

	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).ThenReturn(&mount.RemoveMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	// Execute
	err := suite.supervisorService.NetworkMountAllShares(context.Background())

	// Assert
	suite.Require().NoError(err)
	// 3 eligible shares should trigger create
	_, _ = mock.Verify(suite.mountClient, matchers.Times(3)).CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())
	// One orphan share should be unmounted
	_, _ = mock.Verify(suite.mountClient, matchers.Times(1)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
}

// TestNetworkMountAllShares_ErrorLogRedactsShareDetails ensures mount errors
// log only the share name, never password bytes or user topology (issue #1129).
func (suite *SupervisorServiceSuite) TestNetworkMountAllShares_ErrorLogRedactsShareDetails() {
	password := "s3cr3t-pw-1129-xyz"
	shares := []dto.SharedResource{
		{
			Name:  "media1",
			Usage: "media",
			Users: []dto.User{
				{Username: "leakcheckuser", Password: new(dto.NewSecret(password))},
			},
			Status: &dto.SharedResourceStatus{IsValid: true},
		},
	}

	errorResp := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 500},
		Body:         []byte(`{"error":"internal server error"}`),
	}
	emptyResp := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{Data: &struct {
			DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
			Mounts             *[]mount.Mount `json:"mounts,omitempty"`
		}{Mounts: &[]mount.Mount{}}},
	}

	mock.When(suite.shareService.ListShares()).
		ThenReturn(shares, nil).
		ThenReturn([]dto.SharedResource{}, nil).
		ThenReturn([]dto.SharedResource{}, nil)
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).
		ThenReturn(errorResp, nil).
		ThenReturn(emptyResp, nil).
		ThenReturn(emptyResp, nil).
		ThenReturn(emptyResp, nil)

	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(old)

	err := suite.supervisorService.NetworkMountAllShares(context.Background())

	suite.NoError(err)
	out := buf.String()
	suite.Contains(out, "media1")
	suite.NotContains(out, password, "mount error log must not contain password bytes")
	suite.NotContains(out, "leakcheckuser", "mount error log must not contain user topology")
}

// TestNetworkUnmountAllShares_ErrorLogRedactsShareDetails ensures unmount errors
// log only the share name, never password bytes or user topology (issue #1129).
func (suite *SupervisorServiceSuite) TestNetworkUnmountAllShares_ErrorLogRedactsShareDetails() {
	password := "s3cr3t-pw-1129-xyz"
	shares := []dto.SharedResource{
		{
			Name:  "backup3",
			Usage: "backup",
			Users: []dto.User{
				{Username: "leakcheckuser", Password: new(dto.NewSecret(password))},
			},
			Status: &dto.SharedResourceStatus{IsValid: true},
		},
	}

	mountedResp := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{
					{Name: new("backup3"), Server: new("172.30.32.1")},
				},
			},
		},
	}
	emptyResp := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{Data: &struct {
			DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
			Mounts             *[]mount.Mount `json:"mounts,omitempty"`
		}{Mounts: &[]mount.Mount{}}},
	}

	mock.When(suite.shareService.ListShares()).
		ThenReturn(shares, nil).
		ThenReturn([]dto.SharedResource{}, nil)
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).
		ThenReturn(mountedResp, nil).
		ThenReturn(emptyResp, nil).
		ThenReturn(emptyResp, nil)
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).ThenReturn(&mount.RemoveMountResponse{HTTPResponse: &http.Response{StatusCode: 500}, Body: []byte(`{"error":"fail"}`)}, nil)

	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(old)

	err := suite.supervisorService.NetworkUnmountAllShares(context.Background())

	suite.Error(err)
	out := buf.String()
	suite.Contains(out, "backup3")
	suite.NotContains(out, password, "unmount error log must not contain password bytes")
	suite.NotContains(out, "leakcheckuser", "unmount error log must not contain user topology")
}

// supervisorMountsResponse builds a 200 GetMounts response carrying the given mounts.
func supervisorMountsResponse(mounts []mount.Mount) *mount.GetMountsResponse {
	resp := &mount.GetMountsResponse{HTTPResponse: &http.Response{StatusCode: 200}}
	resp.JSON200 = &struct {
		Data *struct {
			DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
			Mounts             *[]mount.Mount `json:"mounts,omitempty"`
		} `json:"data,omitempty"`
		Result *mount.GetMounts200Result `json:"result,omitempty"`
	}{Data: &struct {
		DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
		Mounts             *[]mount.Mount `json:"mounts,omitempty"`
	}{Mounts: &mounts}}
	return resp
}

// activeNfsMounts is a GetMounts response with one active NFS mount of the
// "test-share" share at nfsPath.
func activeNfsMounts(nfsPath string) *mount.GetMountsResponse {
	return supervisorMountsResponse([]mount.Mount{{
		Name:   new("test_share"),
		Server: new("172.30.32.1"),
		Usage:  new(mount.MountUsage("media")),
		State:  new("active"),
		Type:   new(mount.MountType("nfs")),
		Path:   new(nfsPath),
	}})
}

// TestNetworkMountShare_ActiveNfsMountFollowsSubfolder checks that an active
// NFS mount of another folder is updated to the share's subfolder (issue #184),
// and that a mount of the right folder is left alone.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_ActiveNfsMountFollowsSubfolder() {
	suite.app.RequireStop()
	var settingService service.SettingServiceInterface
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			func() *dto.ContextState {
				return &dto.ContextState{HACoreReady: true, SupervisorURL: "http://supervisor/", AddonIpAddress: "172.30.32.1"}
			},
			service.NewSupervisorService,
			events.NewEventBus,
			mock.Mock[mount.ClientWithResponsesInterface],
			mock.Mock[service.ShareServiceInterface],
			mock.Mock[service.DirtyDataServiceInterface],
			mock.Mock[service.SettingServiceInterface],
		),
		fx.Populate(&suite.supervisorService),
		fx.Populate(&suite.mountClient),
		fx.Populate(&settingService),
	)
	suite.app.RequireStart()
	useNfs := true
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).
		ThenReturn(activeNfsMounts("test"), nil).
		ThenReturn(activeNfsMounts("test/photos"), nil)
	updateCaptor := mock.Captor[mount.Mount]()
	mock.When(suite.mountClient.UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), updateCaptor.Capture())).
		ThenReturn(&mount.UpdateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	share := shareWithExportableFS(true)
	share.Subfolder = new("photos")
	suite.Require().NoError(suite.supervisorService.NetworkMountShare(context.Background(), share))
	suite.Require().NoError(suite.supervisorService.NetworkMountShare(context.Background(), share))

	mock.Verify(suite.mountClient, matchers.Times(1)).UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())
	captured := updateCaptor.Last()
	suite.Require().NotNil(captured.Path)
	suite.Equal("test/photos", *captured.Path, "the update uses the same path form as a create")
}

// newSupervisorMountTestApp rebuilds the suite app with a mocked SettingService and a
// Supervisor URL that goes through the mount client, so mount-state tests can stub GetMounts.
func (suite *SupervisorServiceSuite) newSupervisorMountTestApp() service.SettingServiceInterface {
	suite.app.RequireStop()
	var settingService service.SettingServiceInterface
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			func() *dto.ContextState {
				return &dto.ContextState{HACoreReady: true, SupervisorURL: "http://supervisor/", AddonIpAddress: "172.30.32.1"}
			},
			service.NewSupervisorService,
			events.NewEventBus,
			mock.Mock[mount.ClientWithResponsesInterface],
			mock.Mock[service.ShareServiceInterface],
			mock.Mock[service.DirtyDataServiceInterface],
			mock.Mock[service.SettingServiceInterface],
		),
		fx.Populate(&suite.supervisorService),
		fx.Populate(&suite.mountClient),
		fx.Populate(&settingService),
	)
	suite.app.RequireStart()
	return settingService
}

// newActivationNilProblemApp recreates the app with a mocked SettingService and
// no ProblemService, so activation errors can be verified to degrade to a
// warning-only path (SRAT-BACKEND-2).
func (suite *SupervisorServiceSuite) newActivationNilProblemApp() service.SettingServiceInterface {
	suite.app.RequireStop()
	var settingService service.SettingServiceInterface
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			func() *dto.ContextState {
				return &dto.ContextState{HACoreReady: true, SupervisorURL: "demo", AddonIpAddress: "172.30.32.1"}
			},
			service.NewSupervisorService,
			events.NewEventBus,
			mock.Mock[mount.ClientWithResponsesInterface],
			mock.Mock[service.ShareServiceInterface],
			mock.Mock[service.DirtyDataServiceInterface],
			mock.Mock[service.SettingServiceInterface],
		),
		fx.Populate(&suite.supervisorService),
		fx.Populate(&suite.mountClient),
		fx.Populate(&settingService),
	)
	suite.app.RequireStart()
	return settingService
}

// existingSupervisorMount is a GetMounts entry for the "test-share" share with the
// given State and Type, as the Supervisor reports an already known mount.
func existingSupervisorMount(state *string, mountType *mount.MountType) mount.Mount {
	return mount.Mount{
		Name:   new("test_share"),
		Server: new("172.30.32.1"),
		Usage:  new(mount.MountUsage("media")),
		State:  state,
		Type:   mountType,
		Path:   new("test"),
	}
}

// TestNetworkMountShare_NilMountStateUpdatesInsteadOfPanicking covers SRAT-BACKEND-S:
// a GetMounts entry with a nil State must never be dereferenced and is treated as
// not active, so the mount is updated.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_NilMountStateUpdatesInsteadOfPanicking() {
	settingService := suite.newSupervisorMountTestApp()
	useNfs := true
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).
		ThenReturn(supervisorMountsResponse([]mount.Mount{existingSupervisorMount(nil, new(mount.MountType("nfs")))}), nil)
	mock.When(suite.mountClient.UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.UpdateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	suite.NotPanics(func() {
		suite.NoError(suite.supervisorService.NetworkMountShare(context.Background(), shareWithExportableFS(true)))
	})
	mock.Verify(suite.mountClient, matchers.Times(1)).UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())
}

// TestNetworkMountShare_NilMountTypeNfsUpdatesInsteadOfPanicking covers SRAT-BACKEND-S
// with HAUseNFS set: a nil Type must not be dereferenced and forces an update.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_NilMountTypeNfsUpdatesInsteadOfPanicking() {
	settingService := suite.newSupervisorMountTestApp()
	useNfs := true
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).
		ThenReturn(supervisorMountsResponse([]mount.Mount{existingSupervisorMount(new("active"), nil)}), nil)
	mock.When(suite.mountClient.UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.UpdateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	suite.NotPanics(func() {
		suite.NoError(suite.supervisorService.NetworkMountShare(context.Background(), shareWithExportableFS(true)))
	})
	mock.Verify(suite.mountClient, matchers.Times(1)).UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())
}

// TestNetworkMountShare_NilMountTypeCifsUpdatesInsteadOfPanicking covers SRAT-BACKEND-S
// without HAUseNFS: a nil Type must not be dereferenced and forces an update.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_NilMountTypeCifsUpdatesInsteadOfPanicking() {
	settingService := suite.newSupervisorMountTestApp()
	useNfs := false
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).
		ThenReturn(supervisorMountsResponse([]mount.Mount{existingSupervisorMount(new("active"), nil)}), nil)
	mock.When(suite.mountClient.UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.UpdateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	suite.NotPanics(func() {
		suite.NoError(suite.supervisorService.NetworkMountShare(context.Background(), shareWithExportableFS(true)))
	})
	mock.Verify(suite.mountClient, matchers.Times(1)).UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())
}

// TestNetworkMountShare_NilMountNameSkippedAndCreated covers SRAT-BACKEND-S for a
// GetMounts entry whose Name is nil: it cannot be indexed by name, so it is skipped
// and the share is created as a new mount.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_NilMountNameSkippedAndCreated() {
	settingService := suite.newSupervisorMountTestApp()
	useNfs := false
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)
	malformed := existingSupervisorMount(new("active"), new(mount.MountType("cifs")))
	malformed.Name = nil
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).
		ThenReturn(supervisorMountsResponse([]mount.Mount{malformed}), nil)
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	suite.NotPanics(func() {
		suite.NoError(suite.supervisorService.NetworkMountShare(context.Background(), shareWithExportableFS(true)))
	})
	mock.Verify(suite.mountClient, matchers.Times(1)).CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())
}

// TestNetworkMountShare_ActiveMatchingMountIsNoOp is the well-formed regression:
// an active mount with the wanted type and path is left alone.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_ActiveMatchingMountIsNoOp() {
	settingService := suite.newSupervisorMountTestApp()
	useNfs := true
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).
		ThenReturn(supervisorMountsResponse([]mount.Mount{existingSupervisorMount(new("active"), new(mount.MountType("nfs")))}), nil)

	suite.NoError(suite.supervisorService.NetworkMountShare(context.Background(), shareWithExportableFS(true)))
	mock.Verify(suite.mountClient, matchers.Times(0)).UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())
	mock.Verify(suite.mountClient, matchers.Times(0)).CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())
}

// TestNetworkMountShare_InactiveMountIsUpdated is the well-formed regression:
// an inactive mount still goes through the update path.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_InactiveMountIsUpdated() {
	settingService := suite.newSupervisorMountTestApp()
	useNfs := true
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).
		ThenReturn(supervisorMountsResponse([]mount.Mount{existingSupervisorMount(new("failed"), new(mount.MountType("nfs")))}), nil)
	mock.When(suite.mountClient.UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.UpdateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	suite.NoError(suite.supervisorService.NetworkMountShare(context.Background(), shareWithExportableFS(true)))
	mock.Verify(suite.mountClient, matchers.Times(1)).UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())
}

// TestNetworkMountShare_MismatchedMountTypeIsUpdated is the well-formed regression:
// an active mount of the wrong type still goes through the update path.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_MismatchedMountTypeIsUpdated() {
	settingService := suite.newSupervisorMountTestApp()
	useNfs := true
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).
		ThenReturn(supervisorMountsResponse([]mount.Mount{existingSupervisorMount(new("active"), new(mount.MountType("cifs")))}), nil)
	mock.When(suite.mountClient.UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.UpdateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	suite.NoError(suite.supervisorService.NetworkMountShare(context.Background(), shareWithExportableFS(true)))
	mock.Verify(suite.mountClient, matchers.Times(1)).UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())
}

const activationErrorBody = `{"result":"error","message":"Mount nasshare is not reachable. Check the Supervisor logs for details","error_key":"mount_activation_error","extra_fields":{"name":"nasshare"}}`

// SRAT-BACKEND-2: an unreachable host produces mount_activation_error on create.
// It must not surface as an Error-level exception (Sentry), must not attempt
// stale-mount removal (no mount was ever created), and must raise a warning
// Problem notice scoped to the share.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_Create400_ActivationError_WarnsAndNotifies() {
	settingService, problemService := suite.newTargetNotEmptyTestApp()

	useNfs := false
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 400}, Body: []byte(activationErrorBody)}, nil)

	upsertCaptor := mock.Captor[*dto.Problem]()
	mock.When(problemService.Get(mock.Any[string]())).ThenReturn(nil, context.DeadlineExceeded)
	mock.When(problemService.Upsert(upsertCaptor.Capture())).ThenReturn(&dto.Problem{}, nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), dto.SharedResource{
		Name:  "nasshare",
		Usage: "media",
	})

	suite.Require().NoError(err, "activation error must not become an Error-level Sentry event")
	_, _ = mock.Verify(suite.mountClient, matchers.Times(0)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
	_, _ = mock.Verify(problemService, matchers.Times(1)).Upsert(mock.Any[*dto.Problem]())
	upserted := upsertCaptor.Last()
	suite.Require().NotNil(upserted)
	suite.Equal("supervisor_mount_activation_nasshare", upserted.ProblemKey)
	suite.Equal(dto.ProblemSeverities.PROBLEMSEVERITYWARNING, upserted.Severity)
	suite.Require().NotNil(upserted.LastError)
	suite.Contains(*upserted.LastError, "Mount nasshare is not reachable")
	suite.NotContains(upserted.Description, "password")
}

// A permanently ignored activation notice must not be re-raised.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_ActivationError_IgnoredHonored() {
	settingService, problemService := suite.newTargetNotEmptyTestApp()

	useNfs := false
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 400}, Body: []byte(activationErrorBody)}, nil)
	mock.When(problemService.Get(mock.Any[string]())).
		ThenReturn(&dto.Problem{ProblemKey: "supervisor_mount_activation_nasshare", Ignored: true}, nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), dto.SharedResource{
		Name:  "nasshare",
		Usage: "media",
	})

	suite.Require().NoError(err)
	_, _ = mock.Verify(problemService, matchers.Times(0)).Upsert(mock.Any[*dto.Problem]())
}

// Without a ProblemService the activation error still degrades to warn-only.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_ActivationError_NilProblemService() {
	settingService := suite.newActivationNilProblemApp()

	useNfs := false
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 400}, Body: []byte(activationErrorBody)}, nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), dto.SharedResource{
		Name:  "nasshare",
		Usage: "media",
	})

	suite.Require().NoError(err)
	_, _ = mock.Verify(suite.mountClient, matchers.Times(0)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
}

// The update path applies the same unreachable-host policy.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_Update400_ActivationError_WarnsAndNotifies() {
	suite.app.RequireStop()
	var settingService service.SettingServiceInterface
	var problemService service.ProblemServiceInterface
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) { return context.WithCancel(context.Background()) },
			func() *dto.ContextState {
				return &dto.ContextState{HACoreReady: true, SupervisorURL: "http://supervisor", AddonIpAddress: "172.30.32.1"}
			},
			service.NewSupervisorService,
			events.NewEventBus,
			mock.Mock[mount.ClientWithResponsesInterface],
			mock.Mock[service.ShareServiceInterface],
			mock.Mock[service.DirtyDataServiceInterface],
			mock.Mock[service.SettingServiceInterface],
			mock.Mock[service.ProblemServiceInterface],
		),
		fx.Populate(&suite.supervisorService),
		fx.Populate(&suite.mountClient),
		fx.Populate(&settingService),
		fx.Populate(&problemService),
	)
	suite.app.RequireStart()

	useNfs := false
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)
	getMountsResponse := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{
					{Name: new("test_share"), Server: new("172.30.32.1"), State: new("inactive")},
				},
			},
		},
	}
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(getMountsResponse, nil)
	mock.When(suite.mountClient.UpdateMountWithResponse(mock.Any[context.Context](), mock.Any[string](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.UpdateMountResponse{HTTPResponse: &http.Response{StatusCode: 400}, Body: []byte(`{"result":"error","message":"Mount test_share is not reachable. Check the Supervisor logs for details","error_key":"mount_activation_error"}`)}, nil)

	upsertCaptor := mock.Captor[*dto.Problem]()
	mock.When(problemService.Get(mock.Any[string]())).ThenReturn(nil, context.DeadlineExceeded)
	mock.When(problemService.Upsert(upsertCaptor.Capture())).ThenReturn(&dto.Problem{}, nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), dto.SharedResource{
		Name:  "test-share",
		Usage: "media",
	})

	suite.Require().NoError(err)
	_, _ = mock.Verify(suite.mountClient, matchers.Times(0)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
	_, _ = mock.Verify(problemService, matchers.Times(1)).Upsert(mock.Any[*dto.Problem]())
	suite.Equal("supervisor_mount_activation_test_share", upsertCaptor.Last().ProblemKey)
}

// SRAT-BACKEND-2 (highest priority): genuine 400 error messages forwarded to
// Sentry must never carry the SMB password in the serialized request.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_Create400_OtherErrorKey_RedactsPassword() {
	settingService, _ := suite.newTargetNotEmptyTestApp()

	useNfs := false
	const secret = "SuperSecret123!"
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{
		HAUseNFS:      &useNfs,
		HASmbPassword: logfusc.NewSecret(secret),
	}, nil)
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 400}, Body: []byte(`{"result":"error","message":"boom","error_key":"some_other_error"}`)}, nil)
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).
		ThenReturn(&mount.RemoveMountResponse{HTTPResponse: &http.Response{StatusCode: 500}, Body: []byte(`{"result":"error"}`)}, nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), dto.SharedResource{
		Name:  "nasshare",
		Usage: "media",
	})

	suite.Require().Error(err, "genuine 400s must still report")
	suite.Contains(err.Error(), "Error creating mount")
	suite.Contains(err.Error(), "[REDACTED]", "request payload must carry a redaction marker")
	suite.NotContains(err.Error(), secret, "SMB password must never reach Sentry")
}

// The retry-failure error path also serializes the request: verify it is
// redacted there too.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_Create400_RetryFailure_RedactsPassword() {
	settingService, _ := suite.newTargetNotEmptyTestApp()

	useNfs := false
	const secret = "AnotherSecret456!"
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{
		HAUseNFS:      &useNfs,
		HASmbPassword: logfusc.NewSecret(secret),
	}, nil)
	failedCreate := &mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 400}, Body: []byte(`{"result":"error","message":"boom","error_key":"some_other_error"}`)}
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(failedCreate, nil).
		ThenReturn(failedCreate, nil)
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).
		ThenReturn(&mount.RemoveMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), dto.SharedResource{
		Name:  "nasshare",
		Usage: "media",
	})

	suite.Require().Error(err)
	suite.Contains(err.Error(), "after removing stale mount")
	suite.Contains(err.Error(), "[REDACTED]")
	suite.NotContains(err.Error(), secret)
}

// A successful mount clears both expected notices, including the
// unreachable-host notice raised for activation errors.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_CreateSuccess_DismissesActivationProblem() {
	settingService, problemService := suite.newTargetNotEmptyTestApp()

	useNfs := false
	mock.When(settingService.Load()).ThenReturn(&dto.Settings{HAUseNFS: &useNfs}, nil)
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)
	mock.When(problemService.Dismiss(mock.Any[string]())).ThenReturn(nil)

	err := suite.supervisorService.NetworkMountShare(context.Background(), dto.SharedResource{
		Name:  "nasshare",
		Usage: "media",
	})

	suite.Require().NoError(err)
	_ = mock.Verify(problemService, matchers.Times(1)).Dismiss(mock.Exact("supervisor_mount_activation_nasshare"))
}

// supervisorShutdownGetMountsResponse is the Supervisor 400 returned once the
// Supervisor entered the shutdown state (SRAT-BACKEND-H).
func supervisorShutdownGetMountsResponse() *mount.GetMountsResponse {
	return &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 400},
		Body:         []byte(`{"result":"error","message":"System is not ready with state: shutdown"}`),
	}
}

// TestNetworkGetAllMounted_SupervisorShutdown400_WarnsWithoutErrorLevel
// verifies SRAT-BACKEND-H: the explicit shutdown-state 400 is downgraded to a
// warning (never Error-level, hence never a Sentry issue) but still signals
// to direct callers that the mount lookup is unavailable.
func (suite *SupervisorServiceSuite) TestNetworkGetAllMounted_SupervisorShutdown400_WarnsWithoutErrorLevel() {
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(supervisorShutdownGetMountsResponse(), nil)
	mock.When(suite.shareService.ListShares()).ThenReturn([]dto.SharedResource{}, nil)

	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(old)

	mounts, err := suite.supervisorService.NetworkGetAllMounted(context.Background())

	suite.Require().Error(err)
	suite.Nil(mounts)
	suite.Contains(err.Error(), "System is not ready with state: shutdown")
	out := buf.String()
	suite.Contains(out, `"level":"WARN"`)
	suite.Contains(out, "Supervisor is shutting down")
	suite.NotContains(out, `"level":"ERROR"`, "shutdown-state 400 must never be logged at Error level")
}

// TestNetworkGetAllMounted_Other400_StillErrors verifies unrelated 400s are
// never swallowed by the shutdown downgrade.
func (suite *SupervisorServiceSuite) TestNetworkGetAllMounted_Other400_StillErrors() {
	otherResp := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 400},
		Body:         []byte(`{"result":"error","message":"boom other"}`),
	}
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(otherResp, nil)
	mock.When(suite.shareService.ListShares()).ThenReturn([]dto.SharedResource{}, nil)

	mounts, err := suite.supervisorService.NetworkGetAllMounted(context.Background())

	suite.Require().Error(err)
	suite.Nil(mounts)
	suite.Contains(err.Error(), "400")
	suite.Contains(err.Error(), "boom other")
}

// TestNetworkUnmountAllShares_SupervisorShutdown_SkipsWithoutErrorAndStopHookSafe
// verifies the addon-stop path (FX OnStop -> NetworkUnmountAllShares): with
// the Supervisor in the shutdown state every share is skipped at Warn level,
// no RemoveMount is attempted, and the stop hook itself stays silent.
func (suite *SupervisorServiceSuite) TestNetworkUnmountAllShares_SupervisorShutdown_SkipsWithoutErrorAndStopHookSafe() {
	shares := []dto.SharedResource{
		{Name: "media1", Usage: "media", Status: &dto.SharedResourceStatus{IsValid: true}},
		{Name: "backup3", Usage: "backup", Status: &dto.SharedResourceStatus{IsValid: true}},
	}
	mock.When(suite.shareService.ListShares()).
		ThenReturn(shares, nil).
		ThenReturn(shares, nil)
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(supervisorShutdownGetMountsResponse(), nil)

	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(old)

	err := suite.supervisorService.NetworkUnmountAllShares(context.Background())
	suite.Require().NoError(err)
	suite.Contains(buf.String(), `"level":"WARN"`)
	suite.Contains(buf.String(), "Supervisor is shutting down")
	suite.NotContains(buf.String(), `"level":"ERROR"`, "shutdown during unmount-all must not log at Error level")

	// FX OnStop runs NetworkUnmountAllShares again; it must stay safe and
	// silent at Error level. A second RequireStop in TearDownTest is a no-op.
	suite.app.RequireStop()
	suite.NotContains(buf.String(), `"level":"ERROR"`, "stop hook must not log the shutdown-state 400 at Error level")
	_, _ = mock.Verify(suite.mountClient, matchers.Times(0)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
}

// TestNetworkUnmountAllShares_Other400_StillErrorsAtErrorLevel verifies the
// shutdown downgrade is narrow: unrelated 400s on the unmount-all path still
// return an error and log at Error level.
func (suite *SupervisorServiceSuite) TestNetworkUnmountAllShares_Other400_StillErrorsAtErrorLevel() {
	shares := []dto.SharedResource{
		{Name: "backup3", Usage: "backup", Status: &dto.SharedResourceStatus{IsValid: true}},
	}
	otherResp := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 400},
		Body:         []byte(`{"result":"error","message":"boom other"}`),
	}
	mock.When(suite.shareService.ListShares()).
		ThenReturn(shares, nil).
		ThenReturn([]dto.SharedResource{}, nil)
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(otherResp, nil)

	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(old)

	err := suite.supervisorService.NetworkUnmountAllShares(context.Background())

	suite.Require().Error(err)
	suite.Contains(err.Error(), "400")
	suite.Contains(err.Error(), "boom other")
	out := buf.String()
	suite.Contains(out, `"level":"ERROR"`, "unrelated 400s must keep logging at Error level")
	suite.Contains(out, "backup3")
	_, _ = mock.Verify(suite.mountClient, matchers.Times(0)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
}

// TestNetworkMountShare_SupervisorShutdown_SkipsWithoutError verifies the
// mount path also downgrades only the shutdown-state 400: no create/remove
// attempt and no Error-level log while the Supervisor is shutting down.
func (suite *SupervisorServiceSuite) TestNetworkMountShare_SupervisorShutdown_SkipsWithoutError() {
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(supervisorShutdownGetMountsResponse(), nil)
	mock.When(suite.shareService.ListShares()).ThenReturn([]dto.SharedResource{}, nil)

	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(old)

	err := suite.supervisorService.NetworkMountShare(context.Background(), dto.SharedResource{
		Name:  "test-share",
		Usage: "media",
	})

	suite.Require().NoError(err)
	suite.NotContains(buf.String(), `"level":"ERROR"`, "shutdown-state 400 on the mount path must not log at Error level")
	suite.Contains(buf.String(), "Supervisor is shutting down")
	_, _ = mock.Verify(suite.mountClient, matchers.Times(0)).CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())
	_, _ = mock.Verify(suite.mountClient, matchers.Times(0)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
}

// TestNetworkMountAllShares_SupervisorShutdown_SkipsLostSharesWithoutError
// verifies the lost-shares sweep hit during mount-all also skips the
// shutdown-state 400 instead of surfacing an Error-level failure.
func (suite *SupervisorServiceSuite) TestNetworkMountAllShares_SupervisorShutdown_SkipsLostSharesWithoutError() {
	shares := []dto.SharedResource{
		{Name: "media1", Usage: "media", Status: &dto.SharedResourceStatus{IsValid: true}},
	}
	mock.When(suite.shareService.ListShares()).
		ThenReturn(shares, nil).
		ThenReturn(shares, nil).
		ThenReturn([]dto.SharedResource{}, nil)
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).ThenReturn(supervisorShutdownGetMountsResponse(), nil)

	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(old)

	err := suite.supervisorService.NetworkMountAllShares(context.Background())

	suite.Require().NoError(err)
	out := buf.String()
	suite.NotContains(out, `"level":"ERROR"`, "shutdown-state 400 during mount-all must not log at Error level")
	suite.Contains(out, "skipping unmount of lost shares")
	_, _ = mock.Verify(suite.mountClient, matchers.Times(0)).CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())
	_, _ = mock.Verify(suite.mountClient, matchers.Times(0)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
}

// TestNetworkMountAllShares_LostSharesSkipsDisabledAndLogsUnmountError
// covers the lost-shares sweep branches the shutdown fix touched: disabled
// shares are skipped, eligible shares are removed from the mount set, and a
// failing orphan unmount still logs at Error level (no broad swallowing).
func (suite *SupervisorServiceSuite) TestNetworkMountAllShares_LostSharesSkipsDisabledAndLogsUnmountError() {
	disabled := new(true)
	mountShares := []dto.SharedResource{
		{Name: "media1", Usage: "media", Status: &dto.SharedResourceStatus{IsValid: true}},
	}
	lostShares := []dto.SharedResource{
		{Name: "disabled-share", Usage: "media", Disabled: disabled, Status: &dto.SharedResourceStatus{IsValid: true}},
		{Name: "media1", Usage: "media", Status: &dto.SharedResourceStatus{IsValid: true}},
	}
	emptyResp := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{Data: &struct {
			DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
			Mounts             *[]mount.Mount `json:"mounts,omitempty"`
		}{Mounts: &[]mount.Mount{}}},
	}
	lostResp := &mount.GetMountsResponse{
		HTTPResponse: &http.Response{StatusCode: 200},
		Body:         []byte(`{"result":"ok","data":{"mounts":[]}}`),
		JSON200: &struct {
			Data *struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			} `json:"data,omitempty"`
			Result *mount.GetMounts200Result `json:"result,omitempty"`
		}{
			Data: &struct {
				DefaultBackupMount *string        `json:"default_backup_mount,omitempty"`
				Mounts             *[]mount.Mount `json:"mounts,omitempty"`
			}{
				Mounts: &[]mount.Mount{
					{Name: new("media1"), Server: new("172.30.32.1")},
					{Name: new("orphan"), Server: new("172.30.32.1")},
				},
			},
		},
	}
	mock.When(suite.shareService.ListShares()).
		ThenReturn(mountShares, nil).
		ThenReturn(lostShares, nil).
		ThenReturn([]dto.SharedResource{}, nil)
	mock.When(suite.mountClient.GetMountsWithResponse(mock.Any[context.Context]())).
		ThenReturn(emptyResp, nil). // mount media1
		ThenReturn(lostResp, nil).  // lost-shares sweep
		ThenReturn(lostResp, nil)   // NetworkUnmountShare confirmation for orphan
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.CreateMountResponse{HTTPResponse: &http.Response{StatusCode: 200}, Body: []byte(`{"result":"ok"}`)}, nil)
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())).
		ThenReturn(&mount.RemoveMountResponse{HTTPResponse: &http.Response{StatusCode: 500}, Body: []byte(`{"result":"error"}`)}, nil)

	var buf bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	defer slog.SetDefault(old)

	err := suite.supervisorService.NetworkMountAllShares(context.Background())

	suite.Require().NoError(err)
	out := buf.String()
	suite.Contains(out, `"level":"ERROR"`, "a failing orphan unmount must keep logging at Error level")
	suite.Contains(out, "orphan")
	_, _ = mock.Verify(suite.mountClient, matchers.Times(1)).CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())
	_, _ = mock.Verify(suite.mountClient, matchers.Times(1)).RemoveMountWithResponse(mock.Any[context.Context](), mock.Any[string]())
}

func (suite *SupervisorServiceSuite) TestCreateDiskMount_Success() {
	name := "ha_disk"
	userPath := "/media/ha_disk"
	captor := mock.Captor[mount.Mount]()
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), captor.Capture())).
		ThenReturn(&mount.CreateMountResponse{
			HTTPResponse: &http.Response{StatusCode: 200},
			JSON200: &struct {
				Data   *mount.Mount                `json:"data,omitempty"`
				Result *mount.CreateMount200Result `json:"result,omitempty"`
			}{Data: &mount.Mount{Name: &name, UserPath: &userPath}},
		}, nil)

	gotName, gotPath, err := suite.supervisorService.CreateDiskMount(context.Background(), dto.HAMountBackendRequest{
		Name:     "ha_disk",
		HaUsage:  dto.HAMountBackendUsageMedia,
		Device:   "/dev/sda1",
		ReadOnly: true,
	})

	suite.Require().NoError(err)
	suite.Equal(name, gotName)
	suite.Equal(userPath, gotPath)
	captured := captor.Last()
	suite.Require().NotNil(captured.Type)
	suite.Equal(mount.Disk, *captured.Type)
	suite.Require().NotNil(captured.Device)
	suite.Equal("/dev/sda1", *captured.Device)
	suite.Require().NotNil(captured.ReadOnly)
	suite.True(*captured.ReadOnly)
}

func (suite *SupervisorServiceSuite) TestCreateDiskMount_RequiresDevice() {
	_, _, err := suite.supervisorService.CreateDiskMount(context.Background(), dto.HAMountBackendRequest{
		Name:    "ha_disk",
		HaUsage: dto.HAMountBackendUsageMedia,
	})

	suite.Require().Error(err)
	suite.Contains(err.Error(), "either uuid or device")
}

func (suite *SupervisorServiceSuite) TestCreateDiskMount_SupervisorError() {
	mock.When(suite.mountClient.CreateMountWithResponse(mock.Any[context.Context](), mock.Any[mount.Mount]())).
		ThenReturn(&mount.CreateMountResponse{
			HTTPResponse: &http.Response{StatusCode: 400},
			Body:         []byte(`{"error_key":"other_error","message":"boom"}`),
		}, nil)

	_, _, err := suite.supervisorService.CreateDiskMount(context.Background(), dto.HAMountBackendRequest{
		Name:    "ha_disk",
		HaUsage: dto.HAMountBackendUsageMedia,
		UUID:    "1234-ABCD",
	})

	suite.Require().Error(err)
	suite.Contains(err.Error(), "400")
}

func (suite *SupervisorServiceSuite) TestRemoveDiskMount_Success() {
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Exact("ha_disk"))).
		ThenReturn(&mount.RemoveMountResponse{HTTPResponse: &http.Response{StatusCode: 200}}, nil)

	suite.Require().NoError(suite.supervisorService.RemoveDiskMount(context.Background(), "ha_disk"))
}

func (suite *SupervisorServiceSuite) TestRemoveDiskMount_Error() {
	mock.When(suite.mountClient.RemoveMountWithResponse(mock.Any[context.Context](), mock.Exact("ha_disk"))).
		ThenReturn(&mount.RemoveMountResponse{HTTPResponse: &http.Response{StatusCode: 500}}, nil)

	suite.Require().Error(suite.supervisorService.RemoveDiskMount(context.Background(), "ha_disk"))
}
