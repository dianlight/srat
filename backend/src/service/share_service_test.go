package service_test

import (
	"context"
	"crypto/rand"
	"os"
	"sync"
	"testing"

	"github.com/dianlight/srat/dbom"
	"github.com/dianlight/srat/dbom/g"
	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/homeassistant/mount"
	"github.com/dianlight/srat/internal/ctxkeys"
	"github.com/dianlight/srat/service"
	"github.com/ovechkin-dm/mockio/v2/matchers"
	"github.com/ovechkin-dm/mockio/v2/mock"
	"github.com/stretchr/testify/suite"
	"gitlab.com/tozd/go/errors"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
	"gorm.io/gorm"
)

type ShareServiceSuite struct {
	suite.Suite
	shareService service.ShareServiceInterface
	userService  service.UserServiceInterface
	//exported_share_repo repository.ExportedShareRepositoryInterface
	app      *fxtest.App
	db       *gorm.DB
	disks    *dto.DiskMap
	eventBus events.EventBusInterface
}

func TestShareServiceSuite(t *testing.T) {
	suite.Run(t, new(ShareServiceSuite))
}

func (suite *ShareServiceSuite) SetupTest() {
	// Set mock mode to skip OnStart initialization that tries to access real paths
	os.Setenv("SRAT_MOCK", "true")

	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) {
				return context.WithCancel(context.WithValue(context.Background(), ctxkeys.WaitGroup, &sync.WaitGroup{}))
			},
			func() *dto.ContextState {
				sharedResources := dto.ContextState{
					DockerInterface: "hassio",
					DockerNet:       "172.30.32.0/23"}
				var err error
				sharedResources.Template, err = os.ReadFile("../templates/smb.gtpl")
				if err != nil {
					suite.T().Errorf("Cant read template file %s", err)
				}
				sharedResources.DatabasePath = "file::memory:?cache=shared&_pragma=foreign_keys(1)"
				return &sharedResources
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
			dbom.NewDB,
			func() *dto.DiskMap { return dto.NewDiskMap() },
			service.NewShareService,
			mock.Mock[service.BroadcasterServiceInterface],
			mock.Mock[service.UserServiceInterface],
			mock.Mock[events.EventBusInterface],
		),
		fx.Populate(&suite.shareService),
		//fx.Populate(&suite.exported_share_repo),
		fx.Populate(&suite.userService),
		fx.Populate(&suite.db),
		fx.Populate(&suite.disks),
		fx.Populate(&suite.eventBus),
	)

	mock.When(suite.userService.ListUsers()).ThenReturn([]dto.User{
		{Username: "homeassistant"},
	}, nil)

	suite.app.RequireStart()
}

func (suite *ShareServiceSuite) TearDownTest() {
	suite.app.RequireStop()
}

func (suite *ShareServiceSuite) TestListShares() {
	suite.Require().NoError(suite.db.Create(&dbom.ExportedShare{
		Name:               "test_xx",
		MountPointDataPath: new("/test_xx"),
		MountPointData: dbom.MountPointPath{
			Path:     "/test_xx",
			Type:     "ADDON",
			DeviceId: "test_xx_deviceId",
		},
	}).Error)

	count, err := gorm.G[dbom.ExportedShare](suite.db).Count(suite.T().Context(), g.ExportedShare.Name.Column().Name)
	suite.Require().NoError(err, "Count shares should not error", "error", err)

	shares, err := suite.shareService.ListShares()

	suite.NoError(err)
	suite.NotNil(shares)
	suite.Len(shares, int(count))
}

// TestVerifyShareHAManagedVolume verifies that a share on an HA-managed mount
// is valid and annotated as HA-mounted.
func (suite *ShareServiceSuite) TestVerifyShareHAManagedVolume() {
	diskID, partID := "disk-ha-share", "part-ha-share"
	disk := dto.Disk{Id: &diskID, Partitions: &map[string]dto.Partition{
		partID: {Id: &partID, DiskId: &diskID},
	}}
	suite.Require().NoError(suite.disks.AddOrUpdate(&disk))
	suite.Require().NoError(suite.disks.AddOrUpdateMountPoint(diskID, partID, dto.MountPointData{
		Path:        "/share/usb",
		DeviceId:    partID,
		IsMounted:   true,
		IsHAMounted: true,
	}))

	share := &dto.SharedResource{
		Name: "ha-share",
		MountPointData: &dto.MountPointData{
			Path:     "/share/usb",
			DeviceId: partID,
		},
	}

	suite.Require().NoError(suite.shareService.VerifyShare(share))
	suite.NotNil(share.Status)
	suite.True(share.Status.IsValid)
	suite.True(share.Status.IsHAMounted)
	suite.True(share.MountPointData.IsHAMounted)
}

// TestVerifyShareWithMountedRWVolume tests share verification with mounted RW volume
func (suite *ShareServiceSuite) TestVerifyShareWithMountedRWVolume() {
	isWriteSupported := true
	share := &dto.SharedResource{
		Name:     "test-rw-share",
		Disabled: new(false),
		Users: []dto.User{
			{
				Username: "testuser",
				RwShares: []string{"test-rw-share"},
			},
		},
		MountPointData: &dto.MountPointData{
			Path:             "/mnt/test",
			IsMounted:        true,
			IsWriteSupported: &isWriteSupported,
		},
	}

	err := suite.shareService.VerifyShare(share)

	suite.NoError(err)
	suite.NotNil(share.Status)
	suite.True(share.Status.IsValid, "RW mounted volume should be marked as valid")
	suite.False(*share.Disabled, "Share should remain enabled as per DB value")
	suite.Len(share.Users[0].RwShares, 1, "RW permissions should be preserved")
}

// TestVerifyShareWithMountedROVolume tests share verification with mounted RO volume
func (suite *ShareServiceSuite) TestVerifyShareWithMountedROVolume() {
	isWriteSupported := false
	share := &dto.SharedResource{
		Name:     "test-ro-share",
		Disabled: new(false),
		Users: []dto.User{
			{
				Username: "testuser",
				RwShares: []string{"test-ro-share", "other-share"},
			},
		},
		RoUsers: []dto.User{
			{
				Username: "rouser",
			},
		},
		MountPointData: &dto.MountPointData{
			Path:             "/mnt/test-ro",
			IsMounted:        true,
			IsWriteSupported: &isWriteSupported,
		},
	}

	err := suite.shareService.VerifyShare(share)

	suite.NoError(err)
	suite.NotNil(share.Status)
	suite.True(share.Status.IsValid, "RO mounted volume should be marked as valid")
	suite.False(*share.Disabled, "Share should remain enabled")
	suite.Len(share.Users[0].RwShares, 1, "RW permission for this share should be removed")
	suite.Equal("other-share", share.Users[0].RwShares[0], "Other RW shares should be preserved")
	suite.Len(share.RoUsers, 1, "RO users should be preserved")
}

// TestVerifyShareWithNotMountedVolume tests share verification with unmounted volume
func (suite *ShareServiceSuite) TestVerifyShareWithNotMountedVolume() {
	isWriteSupported := true
	share := &dto.SharedResource{
		Name:     "test-unmounted-share",
		Disabled: new(false), // Was active in DB
		Users: []dto.User{
			{
				Username: "testuser",
				RwShares: []string{"test-unmounted-share"},
			},
		},
		MountPointData: &dto.MountPointData{
			Path:             "/mnt/test-unmounted",
			IsMounted:        false, // Not mounted
			IsWriteSupported: &isWriteSupported,
		},
	}

	err := suite.shareService.VerifyShare(share)

	suite.NoError(err)
	suite.NotNil(share.Status)
	suite.False(share.Status.IsValid, "Unmounted volume should be marked as invalid")
}

// TestVerifyShareWithNonExistentVolume tests share verification when volume doesn't exist
func (suite *ShareServiceSuite) TestVerifyShareWithNonExistentVolume() {
	share := &dto.SharedResource{
		Name:     "test-nonexistent-share",
		Disabled: new(false), // Was active in DB
		Users: []dto.User{
			{
				Username: "testuser",
				RwShares: []string{"test-nonexistent-share"},
			},
		},
		MountPointData: &dto.MountPointData{
			Path:      "/mnt/nonexistent",
			IsMounted: false,
			IsInvalid: true, // Volume doesn't exist
		},
	}

	err := suite.shareService.VerifyShare(share)

	suite.NoError(err)
	suite.NotNil(share.Status)
	suite.False(share.Status.IsValid, "Non-existent volume should be marked as invalid")
}

// TestVerifyShareWithNoMountPointData tests share verification with no mount point data
func (suite *ShareServiceSuite) TestVerifyShareWithNoMountPointData() {
	share := &dto.SharedResource{
		Name:           "test-no-mount",
		Disabled:       new(false),
		MountPointData: nil, // No mount point
	}

	err := suite.shareService.VerifyShare(share)

	suite.NoError(err)
	suite.NotNil(share.Status)
	suite.False(share.Status.IsValid, "Share without mount point should be marked as invalid")
}

// TestVerifyShareWithEmptyPath tests share verification with empty path
func (suite *ShareServiceSuite) TestVerifyShareWithEmptyPath() {
	share := &dto.SharedResource{
		Name:     "test-empty-path",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			Path: "", // Empty path
		},
	}

	err := suite.shareService.VerifyShare(share)

	suite.NoError(err)
	suite.NotNil(share.Status)
	suite.False(share.Status.IsValid, "Share with empty path should be marked as invalid")
}

// TestVerifyShareWithNotHAMounted tests share verification when HA reports unmounted
func (suite *ShareServiceSuite) TestVerifyShareWithNotHAMounted() {
	isWriteSupported := true
	share := &dto.SharedResource{
		Name:     "test-ha-unmounted",
		Disabled: new(false),
		Usage:    "backup", // Not internal or none
		Status: &dto.SharedResourceStatus{
			IsHAMounted: false,
		},
		MountPointData: &dto.MountPointData{
			Path:             "/mnt/test-ha",
			IsMounted:        true,
			IsWriteSupported: &isWriteSupported,
		},
	}

	err := suite.shareService.VerifyShare(share)

	suite.NoError(err)
	suite.NotNil(share.Status)
	// Note: Current implementation doesn't check HA mount status in VerifyShare
	// This test may need revision based on actual business logic
	suite.True(share.Status.IsValid, "Share should be valid when volume is mounted")
}

// TestVerifyShareInternalUsageIgnoresHAMount tests internal shares ignore HA mount status
func (suite *ShareServiceSuite) TestVerifyShareInternalUsageIgnoresHAMount() {
	isWriteSupported := true
	share := &dto.SharedResource{
		Name:     "test-internal",
		Disabled: new(false),
		Usage:    "internal", // Internal usage
		Status: &dto.SharedResourceStatus{
			IsHAMounted: false,
		},
		MountPointData: &dto.MountPointData{
			Path:             "/mnt/test-internal",
			IsMounted:        true,
			IsWriteSupported: &isWriteSupported,
		},
	}

	err := suite.shareService.VerifyShare(share)

	suite.NoError(err)
	suite.NotNil(share.Status)
	suite.True(share.Status.IsValid, "Internal share should be valid when volume is mounted")
	suite.False(*share.Disabled, "Internal share should remain enabled")
}

// TestVerifyShareNilShare tests that nil share returns error
func (suite *ShareServiceSuite) TestVerifyShareNilShare() {
	err := suite.shareService.VerifyShare(nil)

	suite.Error(err)
	suite.Contains(err.Error(), "share cannot be nil")
}

// TestVerifyShareStandardShareMissingDirectory tests that a standard share is
// marked invalid when the directory it exposes does not exist (issue #898).
func (suite *ShareServiceSuite) TestVerifyShareStandardShareMissingDirectory() {
	service.MockOsStat(func(string) (os.FileInfo, error) { return nil, os.ErrNotExist })
	suite.T().Cleanup(func() { service.MockOsStat(os.Stat) })

	isWriteSupported := true
	share := &dto.SharedResource{
		Name:     "addons",
		Disabled: new(false),
		Usage:    "internal",
		MountPointData: &dto.MountPointData{
			Path:             "/local_apps",
			IsMounted:        true,
			IsWriteSupported: &isWriteSupported,
		},
	}

	err := suite.shareService.VerifyShare(share)

	suite.NoError(err)
	suite.NotNil(share.Status)
	suite.False(share.Status.IsValid, "Standard share with missing directory should be marked as invalid")
}

// TestVerifyShareStandardShareExistingDirectory tests that a standard share
// stays valid when the directory it exposes exists (issue #898).
func (suite *ShareServiceSuite) TestVerifyShareStandardShareExistingDirectory() {
	fi, err := os.Stat(suite.T().TempDir())
	suite.Require().NoError(err)
	service.MockOsStat(func(string) (os.FileInfo, error) { return fi, nil })
	suite.T().Cleanup(func() { service.MockOsStat(os.Stat) })

	isWriteSupported := true
	share := &dto.SharedResource{
		Name:     "addons",
		Disabled: new(false),
		Usage:    "internal",
		MountPointData: &dto.MountPointData{
			Path:             "/local_apps",
			IsMounted:        true,
			IsWriteSupported: &isWriteSupported,
		},
	}

	err = suite.shareService.VerifyShare(share)

	suite.NoError(err)
	suite.NotNil(share.Status)
	suite.True(share.Status.IsValid, "Standard share with existing directory should stay valid")
}

// TestVerifyShareNonStandardShareSkipsStatCheck tests that the directory
// existence check only applies to standard shares (issue #898).
func (suite *ShareServiceSuite) TestVerifyShareNonStandardShareSkipsStatCheck() {
	statCalls := 0
	service.MockOsStat(func(string) (os.FileInfo, error) {
		statCalls++
		return nil, os.ErrNotExist
	})
	suite.T().Cleanup(func() { service.MockOsStat(os.Stat) })

	isWriteSupported := true
	share := &dto.SharedResource{
		Name:     "test-rw-share",
		Disabled: new(false),
		Usage:    "internal",
		MountPointData: &dto.MountPointData{
			Path:             "/mnt/test-rw",
			IsMounted:        true,
			IsWriteSupported: &isWriteSupported,
		},
	}

	err := suite.shareService.VerifyShare(share)

	suite.NoError(err)
	suite.True(share.Status.IsValid)
	suite.Equal(0, statCalls, "os.Stat must not be called for non-standard shares")
}

// TestVerifyShareStandardShareValidDespiteInvalidMountData tests that a
// standard share whose mount data is flagged invalid (e.g. the legacy
// addons/addon_configs volumes) stays valid when the standard directory
// exists, so it can be exported and reach the preexec deprecation warning
// (issue #900).
func (suite *ShareServiceSuite) TestVerifyShareStandardShareValidDespiteInvalidMountData() {
	fi, err := os.Stat(suite.T().TempDir())
	suite.Require().NoError(err)
	service.MockOsStat(func(string) (os.FileInfo, error) { return fi, nil })
	suite.T().Cleanup(func() { service.MockOsStat(os.Stat) })

	isWriteSupported := true
	share := &dto.SharedResource{
		Name:     "addons",
		Disabled: new(false),
		Usage:    "internal",
		MountPointData: &dto.MountPointData{
			Path:             "/addons",
			IsMounted:        false,
			IsInvalid:        true,
			IsWriteSupported: &isWriteSupported,
		},
	}

	err = suite.shareService.VerifyShare(share)

	suite.NoError(err)
	suite.True(share.Status.IsValid, "Standard share with existing standard directory should stay valid despite invalid mount data")
}

// ============================================================================
// GetShare Tests
// ============================================================================

func (suite *ShareServiceSuite) TestGetShareNotFound() {
	// Execute
	share, err := suite.shareService.GetShare("nonexistent-share")

	// Assert
	suite.Error(err)
	suite.Nil(share)
	suite.True(errors.Is(err, dto.ErrorShareNotFound))
}

// ============================================================================
// CreateShare Tests
// ============================================================================

func (suite *ShareServiceSuite) TestCreateShareSuccess() {
	// Setup
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	newShare := dto.SharedResource{
		Name:        "new-share",
		Disabled:    new(false),
		GuestOk:     new(true),
		TimeMachine: new(false),
		RecycleBin:  new(true),
		Usage:       "media",
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/new",
			DeviceId:  "newdev123",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{
				Username: "homeassistant",
			},
		},
	}

	// Execute
	created, err := suite.shareService.CreateShare(newShare)

	// Assert
	suite.Require().NoError(err)
	suite.Require().NotNil(created)
	suite.Equal("new-share", created.Name)
	suite.False(*created.Disabled)
	suite.True(*created.GuestOk)
	suite.Len(created.Users, 1)
}

// TestCreateShareDuplicateActiveReturnsConflict pins #003.020: creating a
// share whose name is already active must return the domain Conflict error
// (HTTP 409), not a raw GORM unique-constraint failure (HTTP 500).
func (suite *ShareServiceSuite) TestCreateShareDuplicateActiveReturnsConflict() {
	newShare := dto.SharedResource{
		Name:     "dup-active-share",
		Disabled: new(false),
		Usage:    "media",
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/dup-active-1",
			DeviceId:  "dupdev-1",
			Type:      "ADDON",
		},
		Users: []dto.User{{Username: "homeassistant"}},
	}
	created, err := suite.shareService.CreateShare(newShare)
	suite.Require().NoError(err)
	suite.Require().NotNil(created)

	duplicate := newShare
	duplicate.MountPointData = &dto.MountPointData{
		IsMounted: true,
		Path:      "/mnt/dup-active-2",
		DeviceId:  "dupdev-2",
		Type:      "ADDON",
	}
	dupCreated, err := suite.shareService.CreateShare(duplicate)
	suite.Nil(dupCreated)
	suite.Require().Error(err)
	suite.True(errors.Is(err, dto.ErrorShareAlreadyExists), "expected ErrorShareAlreadyExists, got %v", err)
}

// TestCreateShareMissingMountPointType asserts that a share without a mount
// point type is rejected with a validation error instead of a DB constraint
// failure (issue #901).
func (suite *ShareServiceSuite) TestCreateShareMissingMountPointType() {
	newShare := dto.SharedResource{
		Name:     "missing-type-share",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/x",
			DeviceId:  "some-device",
		},
	}

	created, err := suite.shareService.CreateShare(newShare)

	suite.Nil(created)
	suite.Error(err)
	suite.True(errors.Is(err, dto.ErrorShareValidation), "expected ErrorShareValidation, got %v", err)
}

// TestCreateShareMissingDeviceId asserts that a share without a mount point
// device id is rejected with a validation error (issue #901).
func (suite *ShareServiceSuite) TestCreateShareMissingDeviceId() {
	newShare := dto.SharedResource{
		Name:     "missing-device-share",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/x",
			Type:      "ADDON",
		},
	}

	created, err := suite.shareService.CreateShare(newShare)

	suite.Nil(created)
	suite.Error(err)
	suite.True(errors.Is(err, dto.ErrorShareValidation), "expected ErrorShareValidation, got %v", err)
}

// TestCreateShareWithoutMountPoint asserts that a path-less share is rejected
// instead of being silently created as an unusable share (issue #902).
func (suite *ShareServiceSuite) TestCreateShareWithoutMountPoint() {
	newShare := dto.SharedResource{
		Name:     "no-mount-share",
		Disabled: new(false),
	}

	created, err := suite.shareService.CreateShare(newShare)

	suite.Nil(created)
	suite.Error(err)
	suite.True(errors.Is(err, dto.ErrorShareValidation), "expected ErrorShareValidation, got %v", err)
}

// TestCreateShareUnmountedVolumeRejected asserts that a share pointing at a
// volume that is not mounted is rejected with a validation error instead of
// being silently created as an unusable share (issue #1162).
func (suite *ShareServiceSuite) TestCreateShareUnmountedVolumeRejected() {
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	newShare := dto.SharedResource{
		Name:     "unmounted-share",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			Path:      "/mnt/unmounted",
			Type:      "ADDON",
			DeviceId:  "unmounted123",
			IsMounted: false,
		},
	}

	created, err := suite.shareService.CreateShare(newShare)

	suite.Nil(created)
	suite.Error(err)
	suite.True(errors.Is(err, dto.ErrorShareValidation), "expected ErrorShareValidation, got %v", err)
}

// TestCreateShareInvalidVolumeRejected asserts that a share pointing at a
// volume marked invalid is rejected with a validation error (issue #1162).
func (suite *ShareServiceSuite) TestCreateShareInvalidVolumeRejected() {
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	newShare := dto.SharedResource{
		Name:     "invalid-share",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			Path:      "/mnt/invalid",
			Type:      "ADDON",
			DeviceId:  "invalid123",
			IsMounted: true,
			IsInvalid: true,
		},
	}

	created, err := suite.shareService.CreateShare(newShare)

	suite.Nil(created)
	suite.Error(err)
	suite.True(errors.Is(err, dto.ErrorShareValidation), "expected ErrorShareValidation, got %v", err)
}

// TestCreateShareEmptyName asserts that an empty share name is rejected
// (issue #903).
func (suite *ShareServiceSuite) TestCreateShareEmptyName() {
	newShare := dto.SharedResource{
		Name:     "",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/x",
			Type:      "ADDON",
			DeviceId:  "device",
		},
	}

	created, err := suite.shareService.CreateShare(newShare)

	suite.Nil(created)
	suite.Error(err)
	suite.True(errors.Is(err, dto.ErrorShareValidation), "expected ErrorShareValidation, got %v", err)
}

// TestCreateShareNameTooLong asserts that a share name longer than 128 chars
// is rejected, preventing shares that can never be deleted via the API
// (issue #903).
func (suite *ShareServiceSuite) TestCreateShareNameTooLong() {
	newShare := dto.SharedResource{
		Name:     string(make([]byte, 129)),
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/x",
			Type:      "ADDON",
			DeviceId:  "device",
		},
	}

	created, err := suite.shareService.CreateShare(newShare)

	suite.Nil(created)
	suite.Error(err)
	suite.True(errors.Is(err, dto.ErrorShareValidation), "expected ErrorShareValidation, got %v", err)
}

// TestCreateShareNamePatternEdgeCases covers shareNamePattern validation
// (issue #E01): empty, Unicode, uppercase, max-length, and slash/space/special chars.
func (suite *ShareServiceSuite) TestCreateShareNamePatternEdgeCases() {
	maxValid128 := func() string {
		b := make([]byte, 128)
		for i := range b {
			b[i] = 'A'
		}
		return string(b)
	}()
	tooLong129 := maxValid128 + "A"
	tests := []struct {
		name       string
		shareName  string
		shouldPass bool
	}{
		{"empty rejected", "", false},
		{"unicode rejected", "tëst_üñîcode", false},
		{"unicode chinese rejected", "测试共享", false},
		{"uppercase allowed", "TEST_UPPERCASE", true},
		{"lowercase allowed", "test_lowercase", true},
		{"mixed case with hyphen allowed", "Test-Valid_123", true},
		{"slash rejected", "a/b", false},
		{"space rejected", "test share", false},
		{"dollar rejected", "test$share", false},
		{"colon rejected", "test:share", false},
		{"max length 128 valid pattern", maxValid128, true},
		{"129 rejected", tooLong129, false},
	}
	for _, tc := range tests {
		// Setup mock for passing cases before CreateShare
		if tc.shouldPass {
			mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{Username: "homeassistant"}, nil)
		}
		share := dto.SharedResource{
			Name:     tc.shareName,
			Disabled: new(false),
			MountPointData: &dto.MountPointData{
				IsMounted: true,
				Path:      "/mnt/x",
				Type:      "ADDON",
				DeviceId:  "device",
			},
		}
		created, err := suite.shareService.CreateShare(share)
		if tc.shouldPass {
			suite.Require().NoError(err, "expected success for %q", tc.shareName)
			suite.Require().NotNil(created)
			suite.Equal(tc.shareName, created.Name)
			// cleanup valid shares to avoid polluting DB for other tests
			_ = suite.shareService.DeleteShare(tc.shareName)
		} else {
			suite.Nil(created)
			suite.Error(err)
			suite.True(errors.Is(err, dto.ErrorShareValidation), "expected ErrorShareValidation for %q, got %v", tc.shareName, err)
		}
	}
}

func (suite *ShareServiceSuite) TestCreateShareWithoutExplicitUsers() {
	// Setup: Mock GetAdmin to return the admin user
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	newShare := dto.SharedResource{
		Name:     "admin-auto-share",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/auto",
			DeviceId:  "auto123",
			Type:      "ADDON",
		},
		Users: []dto.User{}, // Empty users list
	}

	// Execute
	created, err := suite.shareService.CreateShare(newShare)

	// Assert
	suite.NoError(err)
	suite.NotNil(created)
	// Admin user should be automatically added
	suite.Len(created.Users, 1)
	suite.Equal("homeassistant", created.Users[0].Username)
}

func (suite *ShareServiceSuite) TestCreateShareWithMultipleProperties() {
	// Setup
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	newShare := dto.SharedResource{
		Name:               "feature-rich-share",
		Disabled:           new(false),
		GuestOk:            new(true),
		TimeMachine:        new(true),
		RecycleBin:         new(true),
		TimeMachineMaxSize: new("500G"),
		Usage:              "backup",
		VetoFiles:          []string{"*.exe", "*.dll"},
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/backup",
			DeviceId:  "backup123",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{
				Username: "homeassistant",
				RwShares: []string{"feature-rich-share"},
			},
		},
		RoUsers: []dto.User{
			{
				Username: "readonly-user",
			},
		},
	}

	// Execute
	created, err := suite.shareService.CreateShare(newShare)

	// Assert
	suite.NoError(err)
	suite.NotNil(created)
	suite.Equal("feature-rich-share", created.Name)
	suite.True(*created.GuestOk)
	suite.True(*created.TimeMachine)
	suite.True(*created.RecycleBin)
	suite.Equal("500G", *created.TimeMachineMaxSize)
	suite.Len(created.VetoFiles, 2)
	suite.Len(created.Users, 1)
	suite.Len(created.RoUsers, 1)
}

// ============================================================================
// UpdateShare Tests
// ============================================================================

func (suite *ShareServiceSuite) TestUpdateShareNotFound() {
	// Setup: Mock GetAdmin
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	// Execute
	updatedShare := dto.SharedResource{
		Name:     "nonexistent-share",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/missing",
			DeviceId:  "missing123",
			Type:      "ADDON",
		},
	}

	result, err := suite.shareService.UpdateShare("nonexistent-share", updatedShare)

	// Assert
	suite.Error(err)
	suite.Nil(result)
	suite.True(errors.Is(err, dto.ErrorShareNotFound))
}

// TestUpdateShareUnmountedVolumeRejected asserts that moving a share onto a
// volume that is not mounted is rejected with a validation error instead of
// silently producing an unusable share (issue #1162).
func (suite *ShareServiceSuite) TestUpdateShareUnmountedVolumeRejected() {
	// Setup: Create a share first
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	initialShare := dto.SharedResource{
		Name:     "unmounted-update-share",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			Path:      "/mnt/unmounted-update",
			DeviceId:  "unmountedupdate123",
			Type:      "ADDON",
			IsMounted: true,
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	created, err := suite.shareService.CreateShare(initialShare)
	suite.Require().NoError(err)
	suite.Require().NotNil(created)

	// Execute: point the share at an unmounted volume
	updatedShare := dto.SharedResource{
		Name:     "unmounted-update-share",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			Path:      "/mnt/unmounted-update",
			DeviceId:  "unmountedupdate123",
			Type:      "ADDON",
			IsMounted: false,
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	result, err := suite.shareService.UpdateShare("unmounted-update-share", updatedShare)

	// Assert
	suite.Error(err)
	suite.Nil(result)
	suite.True(errors.Is(err, dto.ErrorShareValidation), "expected ErrorShareValidation, got %v", err)
}

func (suite *ShareServiceSuite) TestUpdateShareSuccess() {
	// Setup: Create a share first
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	initialShare := dto.SharedResource{
		Name:        "update-test-share",
		Disabled:    new(false),
		GuestOk:     new(false),
		TimeMachine: new(false),
		RecycleBin:  new(false),
		Usage:       "media",
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/update-test",
			DeviceId:  "updatedev123",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	created, err := suite.shareService.CreateShare(initialShare)
	suite.Require().NoError(err)
	suite.Require().NotNil(created)

	// Execute: Update the share with new values
	updatedShare := dto.SharedResource{
		Name:        "update-test-share",
		Disabled:    new(false),
		GuestOk:     new(true), // Changed
		TimeMachine: new(true), // Changed
		RecycleBin:  new(true), // Changed
		Usage:       "backup",  // Changed
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/update-test",
			DeviceId:  "updatedev123",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	result, err := suite.shareService.UpdateShare("update-test-share", updatedShare)

	// Assert
	suite.NoError(err)
	suite.NotNil(result)
	suite.Equal("update-test-share", result.Name)
	suite.True(*result.GuestOk)
	suite.True(*result.TimeMachine)
	suite.True(*result.RecycleBin)
	suite.Equal(dto.HAMountUsage("backup"), result.Usage)
}

func (suite *ShareServiceSuite) TestUpdateShareChangeUsers() {
	// Setup: Create a share first
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	initialShare := dto.SharedResource{
		Name:     "user-update-share",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/user-update",
			DeviceId:  "userupdatedev",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	created, err := suite.shareService.CreateShare(initialShare)
	suite.Require().NoError(err)
	suite.Require().NotNil(created)

	// Execute: Update with different users
	updatedShare := dto.SharedResource{
		Name:     "user-update-share",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/user-update",
			DeviceId:  "userupdatedev",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: "homeassistant"},
			{Username: "newuser"},
		},
		RoUsers: []dto.User{
			{Username: "readonly"},
		},
	}

	result, err := suite.shareService.UpdateShare("user-update-share", updatedShare)

	// Assert
	suite.NoError(err)
	suite.NotNil(result)
	suite.Len(result.Users, 2)
	suite.Len(result.RoUsers, 1)
}

func (suite *ShareServiceSuite) TestUpdateShareWithEmptyUsersAddsAdmin() {
	// Setup: Create a share first with users
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	initialShare := dto.SharedResource{
		Name:     "empty-users-update-share",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/empty-users-update",
			DeviceId:  "emptyusersdev",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	created, err := suite.shareService.CreateShare(initialShare)
	suite.Require().NoError(err)
	suite.Require().NotNil(created)

	// Execute: Update with empty users - should auto-add admin
	updatedShare := dto.SharedResource{
		Name:     "empty-users-update-share",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/empty-users-update",
			DeviceId:  "emptyusersdev",
			Type:      "ADDON",
		},
		Users: []dto.User{}, // Empty users
	}

	result, err := suite.shareService.UpdateShare("empty-users-update-share", updatedShare)

	// Assert
	suite.NoError(err)
	suite.NotNil(result)
	suite.Len(result.Users, 1)
	suite.Equal("homeassistant", result.Users[0].Username)
}

func (suite *ShareServiceSuite) TestUpdateShareVetoFiles() {
	// Setup: Create a share first
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	initialShare := dto.SharedResource{
		Name:      "veto-update-share",
		Disabled:  new(false),
		VetoFiles: []string{"*.tmp"},
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/veto-update",
			DeviceId:  "vetoupdatedev",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	created, err := suite.shareService.CreateShare(initialShare)
	suite.Require().NoError(err)
	suite.Require().NotNil(created)
	suite.Len(created.VetoFiles, 1)

	// Execute: Update veto files
	updatedShare := dto.SharedResource{
		Name:      "veto-update-share",
		Disabled:  new(false),
		VetoFiles: []string{"*.exe", "*.dll", "*.bat"},
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/veto-update",
			DeviceId:  "vetoupdatedev",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	result, err := suite.shareService.UpdateShare("veto-update-share", updatedShare)

	// Assert
	suite.NoError(err)
	suite.NotNil(result)
	suite.Len(result.VetoFiles, 3)
	suite.Contains(result.VetoFiles, "*.exe")
	suite.Contains(result.VetoFiles, "*.dll")
	suite.Contains(result.VetoFiles, "*.bat")
}

// ============================================================================
// EnableShare Tests
// ============================================================================

func (suite *ShareServiceSuite) TestEnableShareSuccess() {
	// Setup: Create a disabled share
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	disabledShare := dto.SharedResource{
		Name:     "enable-test-share",
		Disabled: new(true), // Start disabled
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/enable-test",
			DeviceId:  "enabletestdev",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	created, err := suite.shareService.CreateShare(disabledShare)
	suite.Require().NoError(err)
	suite.Require().NotNil(created)
	suite.True(*created.Disabled)

	// Execute: Enable the share
	result, err := suite.shareService.EnableShare("enable-test-share")

	// Assert
	suite.NoError(err)
	suite.NotNil(result)
	suite.False(*result.Disabled, "Share should be enabled")
	suite.Equal("enable-test-share", result.Name)
}

func (suite *ShareServiceSuite) TestEnableShareNotFound() {
	// Execute
	result, err := suite.shareService.EnableShare("nonexistent-enable-share")

	// Assert
	suite.Error(err)
	suite.Nil(result)
	suite.True(errors.Is(err, dto.ErrorShareNotFound))
}

func (suite *ShareServiceSuite) TestEnableAlreadyEnabledShare() {
	// Setup: Create an enabled share
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	enabledShare := dto.SharedResource{
		Name:     "already-enabled-share",
		Disabled: new(false), // Already enabled
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/already-enabled",
			DeviceId:  "alreadyenableddev",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	created, err := suite.shareService.CreateShare(enabledShare)
	suite.Require().NoError(err)
	suite.Require().NotNil(created)
	suite.False(*created.Disabled)

	// Execute: Enable an already enabled share
	result, err := suite.shareService.EnableShare("already-enabled-share")

	// Assert: Should succeed without error
	suite.NoError(err)
	suite.NotNil(result)
	suite.False(*result.Disabled)
}

// ============================================================================
// DisableShare Tests
// ============================================================================

func (suite *ShareServiceSuite) TestDisableShareSuccess() {
	// Setup: Create an enabled share
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	enabledShare := dto.SharedResource{
		Name:     "disable-test-share",
		Disabled: new(false), // Start enabled
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/disable-test",
			DeviceId:  "disabletestdev",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	created, err := suite.shareService.CreateShare(enabledShare)
	suite.Require().NoError(err)
	suite.Require().NotNil(created)
	suite.False(*created.Disabled)

	// Execute: Disable the share
	result, err := suite.shareService.DisableShare("disable-test-share")

	// Assert
	suite.NoError(err)
	suite.NotNil(result)
	suite.True(*result.Disabled, "Share should be disabled")
	suite.Equal("disable-test-share", result.Name)
}

func (suite *ShareServiceSuite) TestDisableShareNotFound() {
	// Execute
	result, err := suite.shareService.DisableShare("nonexistent-disable-share")

	// Assert
	suite.Error(err)
	suite.Nil(result)
	suite.True(errors.Is(err, dto.ErrorShareNotFound))
}

func (suite *ShareServiceSuite) TestDisableAlreadyDisabledShare() {
	// Setup: Create a disabled share
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	disabledShare := dto.SharedResource{
		Name:     "already-disabled-share",
		Disabled: new(true), // Already disabled
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/already-disabled",
			DeviceId:  "alreadydisableddev",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	created, err := suite.shareService.CreateShare(disabledShare)
	suite.Require().NoError(err)
	suite.Require().NotNil(created)
	suite.True(*created.Disabled)

	// Execute: Disable an already disabled share
	result, err := suite.shareService.DisableShare("already-disabled-share")

	// Assert: Should succeed without error
	suite.Require().NoError(err)
	suite.Require().NotNil(result)
	suite.True(*result.Disabled)
}

func (suite *ShareServiceSuite) TestEnableDisableToggle() {
	// Setup: Create a share
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	share := dto.SharedResource{
		Name:     "toggle-share",
		Disabled: new(false), // Start enabled
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/toggle",
			DeviceId:  "toggledev",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	created, err := suite.shareService.CreateShare(share)
	suite.Require().NoError(err)
	suite.Require().NotNil(created)
	suite.False(*created.Disabled)

	// Execute: Toggle disable -> enable -> disable
	// Disable
	result, err := suite.shareService.DisableShare("toggle-share")
	suite.NoError(err)
	suite.True(*result.Disabled, "Share should be disabled after DisableShare")

	// Enable
	result, err = suite.shareService.EnableShare("toggle-share")
	suite.NoError(err)
	suite.False(*result.Disabled, "Share should be enabled after EnableShare")

	// Disable again
	result, err = suite.shareService.DisableShare("toggle-share")
	suite.NoError(err)
	suite.True(*result.Disabled, "Share should be disabled after second DisableShare")
}

// ============================================================================
// SetShareFromPathEnabled Tests
// ============================================================================

func (suite *ShareServiceSuite) TestSetShareFromPathEnabled_Toggle() {
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	share := dto.SharedResource{
		Name:     "path-toggle-share",
		Disabled: new(false), // Start enabled
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/path-toggle",
			DeviceId:  "pathtoggledev",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	created, err := suite.shareService.CreateShare(share)
	suite.Require().NoError(err)
	suite.Require().NotNil(created)
	suite.False(*created.Disabled)

	// Execute: Disable by mount path
	disabled, err := suite.shareService.SetShareFromPathEnabled("/mnt/path-toggle", false)
	suite.Require().NoError(err)
	suite.Require().NotNil(disabled)
	suite.True(*disabled.Disabled, "Share should be disabled")

	// Execute: Disabling again is a no-op success
	noop, err := suite.shareService.SetShareFromPathEnabled("/mnt/path-toggle", false)
	suite.Require().NoError(err)
	suite.Require().NotNil(noop)
	suite.True(*noop.Disabled)

	// Execute: Re-enable by mount path
	enabled, err := suite.shareService.SetShareFromPathEnabled("/mnt/path-toggle", true)
	suite.Require().NoError(err)
	suite.Require().NotNil(enabled)
	suite.False(*enabled.Disabled, "Share should be enabled")
}

func (suite *ShareServiceSuite) TestSetShareFromPathEnabled_NotFound() {
	result, err := suite.shareService.SetShareFromPathEnabled("/mnt/path-nope", true)
	suite.Error(err)
	suite.Nil(result)
	suite.True(errors.Is(err, dto.ErrorShareNotFound))
}

// ============================================================================
// DeleteShare Tests
// ============================================================================

func (suite *ShareServiceSuite) TestDeleteShareSuccess() {
	// Setup: Create a share
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	share := dto.SharedResource{
		Name:     "delete-test-share",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/delete-test",
			DeviceId:  "deletetestdev",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	created, err := suite.shareService.CreateShare(share)
	suite.Require().NoError(err)
	suite.Require().NotNil(created)

	// Verify it exists
	retrieved, err := suite.shareService.GetShare("delete-test-share")
	suite.NoError(err)
	suite.NotNil(retrieved)

	// Execute: Delete the share
	err = suite.shareService.DeleteShare("delete-test-share")

	// Assert
	suite.NoError(err)

	// Verify it's gone
	retrieved, err = suite.shareService.GetShare("delete-test-share")
	suite.Error(err)
	suite.Nil(retrieved)
	suite.True(errors.Is(err, dto.ErrorShareNotFound))
}

func (suite *ShareServiceSuite) TestCreateDeleteAndRecreateShare() {
	adminUserName := "homeassistant%" + rand.Text()[:5]
	username := "testuser%" + rand.Text()[:5]

	// Setup: allow auto-adding admin user on empty user list
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: adminUserName,
	}, nil)

	// First, create actual users in the database to test foreign key constraints
	suite.Require().NoError(suite.db.Create(&dbom.SambaUser{
		Username: adminUserName,
		Password: "test123",
		IsAdmin:  true,
	}).Error)
	suite.Require().NoError(suite.db.Create(&dbom.SambaUser{
		Username: username,
		Password: "test456",
		IsAdmin:  false,
	}).Error)

	share := dto.SharedResource{
		Name:     "recreate-share",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/recreate",
			DeviceId:  "recreatedev",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: adminUserName},
			{Username: username},
		},
		RoUsers: []dto.User{
			{Username: username},
		},
	}

	created, err := suite.shareService.CreateShare(share)
	suite.Require().NoError(err)
	suite.Require().NotNil(created)
	suite.Len(created.Users, 2)
	suite.Equal(adminUserName, created.Users[0].Username)

	// Delete the share - this should clear all associations
	err = suite.shareService.DeleteShare("recreate-share")
	suite.Require().NoError(err)

	// Verify the share is soft-deleted
	var deletedShare dbom.ExportedShare
	dbErr := suite.db.Unscoped().Where("name = ?", "recreate-share").First(&deletedShare).Error
	suite.NoError(dbErr)
	suite.True(deletedShare.DeletedAt.Valid, "Share should be soft-deleted")

	// Verify associations were cleared from join tables
	var rwCount int64
	suite.db.Table("user_rw_share").Where("exported_share_name = ?", "recreate-share").Count(&rwCount)
	suite.Equal(int64(0), rwCount, "RW associations should be cleared")

	var roCount int64
	suite.db.Table("user_ro_share").Where("exported_share_name = ?", "recreate-share").Count(&roCount)
	suite.Equal(int64(0), roCount, "RO associations should be cleared")

	// Recreate the same share name should succeed after deletion without FK violations
	recreateShare := dto.SharedResource{
		Name:     "recreate-share",
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/recreate",
			DeviceId:  "recreatedev",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: adminUserName},
		},
	}

	recreated, err := suite.shareService.CreateShare(recreateShare)
	suite.Require().NoError(err)
	suite.Require().NotNil(recreated)
	suite.Equal("recreate-share", recreated.Name)
	suite.False(*recreated.Disabled)
	suite.Len(recreated.Users, 1)
	suite.Equal(adminUserName, recreated.Users[0].Username)

	// Verify the share is no longer soft-deleted
	var restoredShare dbom.ExportedShare
	dbErr = suite.db.Where("name = ?", "recreate-share").First(&restoredShare).Error
	suite.NoError(dbErr)
	suite.False(restoredShare.DeletedAt.Valid, "Share should be restored (not soft-deleted)")
}

func (suite *ShareServiceSuite) TestDeleteShareNotFound() {
	// Execute
	err := suite.shareService.DeleteShare("nonexistent-delete-share")

	// Assert
	suite.Error(err)
	suite.True(errors.Is(err, dto.ErrorShareNotFound))
}

// TestCreateAndUpdateShareWithNumericPrefix tests issue #416:
// Create and update a share with a name starting with numbers (e.g., "500G")
// This test verifies:
// 1. Share names with numeric prefixes are properly preserved during creation
// 2. Share updates don't cause foreign key constraint violations
// 3. User associations are properly managed during updates
func (suite *ShareServiceSuite) TestCreateAndUpdateShareWithNumericPrefix() {
	// Setup
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
		IsAdmin:  true,
	}, nil)

	// Create a share with numeric prefix (issue #416 scenario)
	initialShare := dto.SharedResource{
		Name:        "500G",
		Disabled:    new(false),
		GuestOk:     new(false),
		TimeMachine: new(false),
		RecycleBin:  new(false),
		Usage:       "share",
		MountPointData: &dto.MountPointData{
			Path:             "/mnt/500G",
			DeviceId:         "usb-500g-dev",
			Type:             "ADDON",
			IsWriteSupported: new(true),
			IsMounted:        true,
			IsInvalid:        false,
		},
		Users: []dto.User{
			{Username: "homeassistant"},
			{Username: "testuser"},
		},
		RoUsers: []dto.User{
			{Username: "rouser"},
		},
	}

	// Execute: Create the share
	created, err := suite.shareService.CreateShare(initialShare)

	// Assert: Share is created with correct name
	suite.Require().NoError(err, "Should create share with numeric prefix")
	suite.Require().NotNil(created)
	suite.Equal("500G", created.Name, "Share name should be preserved as '500G'")
	suite.Equal(dto.UsageAsShare, created.Usage)
	suite.Len(created.Users, 2, "Should have 2 users")

	// Verify in database that the share was created with correct name
	var dbShare dbom.ExportedShare
	dbErr := suite.db.Where("name = ?", "500G").First(&dbShare).Error
	suite.NoError(dbErr, "Share should exist in database with name '500G'")
	suite.Equal("500G", dbShare.Name)

	// Execute: Update the share with different users (tests association clearing)
	updatedShare := dto.SharedResource{
		Name:        "500G",
		Disabled:    new(false),
		GuestOk:     new(true),
		TimeMachine: new(false),
		RecycleBin:  new(true),
		Usage:       "backup",
		MountPointData: &dto.MountPointData{
			Path:             "/mnt/500G",
			DeviceId:         "usb-500g-dev",
			Type:             "ADDON",
			IsWriteSupported: new(true),
			IsMounted:        true,
			IsInvalid:        false,
		},
		Users: []dto.User{
			{Username: "homeassistant"},
			{Username: "newuser"},
		},
		RoUsers: []dto.User{},
	}

	// Execute: Update the share
	result, err := suite.shareService.UpdateShare("500G", updatedShare)

	// Assert: Update succeeds without foreign key constraint violation
	suite.Require().NoError(err, "Should update share without foreign key constraint error")
	suite.NotNil(result)
	suite.Equal("500G", result.Name, "Share name should remain '500G' after update")
	suite.True(*result.GuestOk, "GuestOk should be updated to true")
	suite.True(*result.RecycleBin, "RecycleBin should be updated to true")
	suite.Equal(dto.HAMountUsage("backup"), result.Usage)
	suite.Len(result.Users, 2, "Should have 2 users after update")

	// Verify in database that associations were properly updated
	var updatedDbShare dbom.ExportedShare
	dbErr = suite.db.
		Preload("Users").
		Preload("RoUsers").
		Where("name = ?", "500G").
		First(&updatedDbShare).Error
	suite.NoError(dbErr, "Updated share should exist in database")
	suite.Equal("500G", updatedDbShare.Name)
	suite.Len(updatedDbShare.Users, 2, "Users associations should be updated")
	suite.Empty(updatedDbShare.RoUsers, "RoUsers associations should be cleared")

	// Execute: Update again with different users to ensure multiple updates work
	secondUpdate := dto.SharedResource{
		Name:        "500G",
		Disabled:    new(true),
		GuestOk:     new(false),
		TimeMachine: new(false),
		RecycleBin:  new(false),
		Usage:       "internal",
		MountPointData: &dto.MountPointData{
			Path:             "/mnt/500G",
			DeviceId:         "usb-500g-dev",
			Type:             "ADDON",
			IsWriteSupported: new(true),
			IsMounted:        true,
			IsInvalid:        false,
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
		RoUsers: []dto.User{
			{Username: "viewer"},
		},
	}

	// Execute: Second update
	result2, err := suite.shareService.UpdateShare("500G", secondUpdate)

	// Assert: Second update also succeeds
	suite.Require().NoError(err, "Second update should also succeed without constraint violation")
	suite.NotNil(result2)
	suite.Equal("500G", result2.Name)
	suite.True(*result2.Disabled)
	suite.Len(result2.Users, 1, "Should have 1 user after second update")
}

func (suite *ShareServiceSuite) TestUpdateShareRenamePreservesRwAndRoAssociations() {
	adminUserName := "homeassistant%" + rand.Text()[:5]
	rwUserName := "rwuser%" + rand.Text()[:5]
	roUserName := "rouser%" + rand.Text()[:5]

	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: adminUserName,
		IsAdmin:  true,
	}, nil)

	suite.Require().NoError(suite.db.Create(&dbom.SambaUser{
		Username: adminUserName,
		Password: "test-admin",
		IsAdmin:  true,
	}).Error)
	suite.Require().NoError(suite.db.Create(&dbom.SambaUser{
		Username: rwUserName,
		Password: "test-rw",
		IsAdmin:  false,
	}).Error)
	suite.Require().NoError(suite.db.Create(&dbom.SambaUser{
		Username: roUserName,
		Password: "test-ro",
		IsAdmin:  false,
	}).Error)

	oldName := "rename-share-old"
	newName := "rename-share-new"

	created, err := suite.shareService.CreateShare(dto.SharedResource{
		Name:     oldName,
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/rename-share",
			DeviceId:  "rename-device",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: adminUserName},
			{Username: rwUserName},
		},
		RoUsers: []dto.User{
			{Username: roUserName},
		},
	})
	suite.Require().NoError(err)
	suite.Require().NotNil(created)

	renamePayload := dto.SharedResource{
		Name:     newName,
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/rename-share",
			DeviceId:  "rename-device",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: adminUserName},
			{Username: rwUserName},
		},
		RoUsers: []dto.User{
			{Username: roUserName},
		},
	}

	result, err := suite.shareService.UpdateShare(oldName, renamePayload)

	suite.Require().NoError(err, "Renaming a share should not fail with foreign key constraints")
	suite.Require().NotNil(result)
	suite.Equal(newName, result.Name)
	suite.Len(result.Users, 2)
	suite.Len(result.RoUsers, 1)

	oldShare, oldErr := suite.shareService.GetShare(oldName)
	suite.Error(oldErr)
	suite.Nil(oldShare)
	suite.True(errors.Is(oldErr, dto.ErrorShareNotFound))

	newShare, newErr := suite.shareService.GetShare(newName)
	suite.Require().NoError(newErr)
	suite.Require().NotNil(newShare)
	suite.Equal(newName, newShare.Name)
	suite.Len(newShare.Users, 2)
	suite.Len(newShare.RoUsers, 1)

	var oldRWCount int64
	suite.Require().NoError(
		suite.db.Table("user_rw_share").Where("exported_share_name = ?", oldName).Count(&oldRWCount).Error,
	)
	suite.Equal(int64(0), oldRWCount)

	var oldROCount int64
	suite.Require().NoError(
		suite.db.Table("user_ro_share").Where("exported_share_name = ?", oldName).Count(&oldROCount).Error,
	)
	suite.Equal(int64(0), oldROCount)

	var newRWCount int64
	suite.Require().NoError(
		suite.db.Table("user_rw_share").Where("exported_share_name = ?", newName).Count(&newRWCount).Error,
	)
	suite.Equal(int64(2), newRWCount)

	var newROCount int64
	suite.Require().NoError(
		suite.db.Table("user_ro_share").Where("exported_share_name = ?", newName).Count(&newROCount).Error,
	)
	suite.Equal(int64(1), newROCount)
}

func (suite *ShareServiceSuite) TestUpdateShareRenameToExistingNameReturnsConflict() {
	adminUserName := "homeassistant%" + rand.Text()[:5]

	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: adminUserName,
		IsAdmin:  true,
	}, nil)

	suite.Require().NoError(suite.db.Create(&dbom.SambaUser{
		Username: adminUserName,
		Password: "test-admin",
		IsAdmin:  true,
	}).Error)

	firstShareName := "rename-conflict-first"
	secondShareName := "rename-conflict-second"

	firstCreated, firstErr := suite.shareService.CreateShare(dto.SharedResource{
		Name:     firstShareName,
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/rename-conflict-first",
			DeviceId:  "rename-conflict-first-device",
			Type:      "ADDON",
		},
		Users: []dto.User{{Username: adminUserName}},
	})
	suite.Require().NoError(firstErr)
	suite.Require().NotNil(firstCreated)

	secondCreated, secondErr := suite.shareService.CreateShare(dto.SharedResource{
		Name:     secondShareName,
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/rename-conflict-second",
			DeviceId:  "rename-conflict-second-device",
			Type:      "ADDON",
		},
		Users: []dto.User{{Username: adminUserName}},
	})
	suite.Require().NoError(secondErr)
	suite.Require().NotNil(secondCreated)

	_, err := suite.shareService.UpdateShare(firstShareName, dto.SharedResource{
		Name:     secondShareName,
		Disabled: new(false),
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/rename-conflict-first",
			DeviceId:  "rename-conflict-first-device",
			Type:      "ADDON",
		},
		Users: []dto.User{{Username: adminUserName}},
	})

	suite.Require().Error(err)
	suite.Contains(err.Error(), "already exists")

	firstShare, firstGetErr := suite.shareService.GetShare(firstShareName)
	suite.Require().NoError(firstGetErr)
	suite.Require().NotNil(firstShare)
	suite.Equal(firstShareName, firstShare.Name)

	secondShare, secondGetErr := suite.shareService.GetShare(secondShareName)
	suite.Require().NoError(secondGetErr)
	suite.Require().NotNil(secondShare)
	suite.Equal(secondShareName, secondShare.Name)
}

// TestUpdateShareDisablesBooleanFlags asserts that boolean share flags can be
// turned back OFF via UpdateShare (issue #1191). GORM Updates with a struct
// value skips zero-values, silently dropping false booleans.
func (suite *ShareServiceSuite) TestUpdateShareDisablesBooleanFlags() {
	mock.When(suite.userService.GetAdmin()).ThenReturn(&dto.User{
		Username: "homeassistant",
	}, nil)

	initialShare := dto.SharedResource{
		Name:        "bool-toggle-share-1191",
		Disabled:    new(false),
		GuestOk:     new(true),
		TimeMachine: new(true),
		RecycleBin:  new(true),
		Usage:       "media",
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/bool-toggle-1191",
			DeviceId:  "booltoggle1191dev",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	created, err := suite.shareService.CreateShare(initialShare)
	suite.Require().NoError(err)
	suite.Require().NotNil(created)
	suite.Require().True(*created.GuestOk)
	suite.Require().True(*created.TimeMachine)
	suite.Require().True(*created.RecycleBin)

	updatedShare := dto.SharedResource{
		Name:        "bool-toggle-share-1191",
		Disabled:    new(false),
		GuestOk:     new(false),
		TimeMachine: new(false),
		RecycleBin:  new(false),
		Usage:       "media",
		MountPointData: &dto.MountPointData{
			IsMounted: true,
			Path:      "/mnt/bool-toggle-1191",
			DeviceId:  "booltoggle1191dev",
			Type:      "ADDON",
		},
		Users: []dto.User{
			{Username: "homeassistant"},
		},
	}

	result, err := suite.shareService.UpdateShare("bool-toggle-share-1191", updatedShare)
	suite.Require().NoError(err)
	suite.Require().NotNil(result)
	suite.False(*result.GuestOk, "GuestOk should be updated to false")
	suite.False(*result.TimeMachine, "TimeMachine should be updated to false")
	suite.False(*result.RecycleBin, "RecycleBin should be updated to false")

	reloaded, err := suite.shareService.GetShare("bool-toggle-share-1191")
	suite.Require().NoError(err)
	suite.Require().NotNil(reloaded)
	suite.False(*reloaded.GuestOk, "GuestOk should persist false on reload")
	suite.False(*reloaded.TimeMachine, "TimeMachine should persist false on reload")
	suite.False(*reloaded.RecycleBin, "RecycleBin should persist false on reload")
}

// Helper functions
//
//go:fix inline
func boolPtr(b bool) *bool {
	return new(b)
}

//go:fix inline
func stringPtr(s string) *string {
	return new(s)
}

type ShareServiceStartupSeedingSuite struct {
	suite.Suite
}

func TestShareServiceStartupSeedingSuite(t *testing.T) {
	suite.Run(t, new(ShareServiceStartupSeedingSuite))
}

func (suite *ShareServiceStartupSeedingSuite) buildShareServiceApp(dbPath string) (*fxtest.App, service.ShareServiceInterface) {
	var shareService service.ShareServiceInterface
	var userService service.UserServiceInterface

	app := fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) {
				return context.WithCancel(context.WithValue(context.Background(), ctxkeys.WaitGroup, &sync.WaitGroup{}))
			},
			func() *dto.ContextState {
				sharedResources := dto.ContextState{
					DockerInterface: "hassio",
					DockerNet:       "172.30.32.0/23"}
				var err error
				sharedResources.Template, err = os.ReadFile("../templates/smb.gtpl")
				if err != nil {
					suite.T().Errorf("Cant read template file %s", err)
				}
				sharedResources.DatabasePath = dbPath
				return &sharedResources
			},
			dbom.NewDB,
			service.NewShareService,
			events.NewEventBus,
			mock.Mock[service.UserServiceInterface],
		),
		fx.Populate(&shareService),
		fx.Populate(&userService),
	)

	mock.When(userService.GetAdmin()).ThenReturn(&dto.User{Username: "homeassistant"}, nil)

	app.RequireStart()

	return app, shareService
}

func (suite *ShareServiceStartupSeedingSuite) TestStartupSeedsAllInternalShares() {
	originalMock := os.Getenv("SRAT_MOCK")
	suite.T().Cleanup(func() {
		if originalMock == "" {
			os.Unsetenv("SRAT_MOCK")
			return
		}
		os.Setenv("SRAT_MOCK", originalMock)
	})
	os.Unsetenv("SRAT_MOCK")

	dbPath := suite.T().TempDir() + "/share_startup_seed.db?_pragma=foreign_keys(1)"
	app, shareService := suite.buildShareServiceApp(dbPath)
	suite.T().Cleanup(func() {
		app.RequireStop()
	})

	shares, err := shareService.ListShares()
	suite.Require().NoError(err)
	suite.Len(shares, 9)

	byName := map[string]dto.SharedResource{}
	for _, share := range shares {
		byName[share.Name] = share
	}

	expectedNames := []string{"config", "addons", "ssl", "share", "backup", "media", "addon_configs", "local_apps", "app_configs"}
	for _, name := range expectedNames {
		share, ok := byName[name]
		suite.True(ok, "expected startup seeded internal share %s", name)
		suite.Equal(dto.UsageAsInternal, share.Usage)
	}
}

func (suite *ShareServiceStartupSeedingSuite) TestStartupSeedingIsIdempotentAcrossRestarts() {
	originalMock := os.Getenv("SRAT_MOCK")
	suite.T().Cleanup(func() {
		if originalMock == "" {
			os.Unsetenv("SRAT_MOCK")
			return
		}
		os.Setenv("SRAT_MOCK", originalMock)
	})
	os.Unsetenv("SRAT_MOCK")

	dbPath := suite.T().TempDir() + "/share_startup_seed_idempotent.db?_pragma=foreign_keys(1)"

	firstApp, firstShareService := suite.buildShareServiceApp(dbPath)
	firstShares, err := firstShareService.ListShares()
	suite.Require().NoError(err)
	suite.Len(firstShares, 9)
	firstApp.RequireStop()

	secondApp, secondShareService := suite.buildShareServiceApp(dbPath)
	suite.T().Cleanup(func() {
		secondApp.RequireStop()
	})

	secondShares, err := secondShareService.ListShares()
	suite.Require().NoError(err)
	suite.Len(secondShares, 9)
}

// TestGetSharesByDeviceID pins the device-based fallback used when a mount
// ownership change moves a share to a different path.
func (suite *ShareServiceSuite) TestGetSharesByDeviceID() {
	root := "/"
	pathA, pathB := "/mnt/dev-a", "/mnt/dev-b"
	suite.Require().NoError(suite.db.Create(&dbom.ExportedShare{
		Name:               "share-a",
		MountPointDataPath: &pathA,
		MountPointDataRoot: &root,
		MountPointData:     dbom.MountPointPath{Path: pathA, Root: &root, Type: "ADDON", DeviceId: "dev-a"},
	}).Error)
	suite.Require().NoError(suite.db.Create(&dbom.ExportedShare{
		Name:               "share-b",
		MountPointDataPath: &pathB,
		MountPointDataRoot: &root,
		MountPointData:     dbom.MountPointPath{Path: pathB, Root: &root, Type: "ADDON", DeviceId: "dev-b"},
	}).Error)

	shares, err := suite.shareService.GetSharesByDeviceID("dev-a")
	suite.Require().NoError(err)
	suite.Require().Len(shares, 1)
	suite.Equal("share-a", shares[0].Name)

	empty, err := suite.shareService.GetSharesByDeviceID("")
	suite.Require().NoError(err)
	suite.Empty(empty)
}

// TestVerifyShareReassociatesByDeviceAfterOwnershipChange covers both
// transitions: addon mount to HA mount, and HA mount back to addon mount. The
// share keeps its device but its persisted path is stale after the switch.
func (suite *ShareServiceSuite) TestVerifyShareReassociatesByDeviceAfterOwnershipChange() {
	diskID, partID := "disk-transfer", "part-transfer"
	disk := dto.Disk{Id: &diskID, Partitions: &map[string]dto.Partition{
		partID: {Id: &partID, DiskId: &diskID},
	}}
	suite.Require().NoError(suite.disks.AddOrUpdate(&disk))

	// Home Assistant owns the device now, under an HA-managed path.
	suite.Require().NoError(suite.disks.AddOrUpdateMountPoint(diskID, partID, dto.MountPointData{
		Path: "/media/transferred", DeviceId: partID, IsMounted: true, Type: "HOST",
	}))
	haShare := &dto.SharedResource{
		Name:           "transfer-to-ha",
		MountPointData: &dto.MountPointData{Path: "/mnt/old", Root: "/", DeviceId: partID, Type: "ADDON"},
	}
	suite.Require().NoError(suite.shareService.VerifyShare(haShare))
	suite.Require().NotNil(haShare.Status)
	suite.True(haShare.Status.IsValid, "share must stay valid after HA remount")
	suite.Equal("/media/transferred", haShare.MountPointData.Path)
	suite.True(haShare.MountPointData.IsHAMounted)
	suite.Equal("HOST", haShare.MountPointData.Type)

	// The addon owns the same device again, under a new /mnt path.
	suite.Require().True(suite.disks.RemoveMountPoint(diskID, partID, "/media/transferred"))
	suite.Require().NoError(suite.disks.AddOrUpdateMountPoint(diskID, partID, dto.MountPointData{
		Path: "/mnt/transferred", DeviceId: partID, IsMounted: true, Type: "ADDON",
	}))
	addonShare := &dto.SharedResource{
		Name:           "transfer-to-addon",
		MountPointData: &dto.MountPointData{Path: "/media/old", Root: "/", DeviceId: partID, Type: "HOST"},
	}
	suite.Require().NoError(suite.shareService.VerifyShare(addonShare))
	suite.Require().NotNil(addonShare.Status)
	suite.True(addonShare.Status.IsValid, "share must stay valid after addon remount")
	suite.Equal("/mnt/transferred", addonShare.MountPointData.Path)
	suite.False(addonShare.MountPointData.IsHAMounted)
	suite.Equal("ADDON", addonShare.MountPointData.Type)
}

// TestReassociateShareMountPersistsNewPath verifies that the device fallback
// updates the persisted share path in one transaction, and that a share still
// mounted at its original path is never moved.
func (suite *ShareServiceSuite) TestReassociateShareMountPersistsNewPath() {
	restore := service.MockIsMounted(func(p string) (bool, error) { return p == "/mnt/stay-persist", nil })
	suite.T().Cleanup(restore)
	root := "/"
	oldPath, newPath := "/mnt/old-persist", "/media/new-persist"
	stayPath := "/mnt/stay-persist"
	suite.Require().NoError(suite.db.Create(&dbom.ExportedShare{
		Name:               "move-share",
		MountPointDataPath: &oldPath,
		MountPointDataRoot: &root,
		MountPointData:     dbom.MountPointPath{Path: oldPath, Root: &root, Type: "ADDON", DeviceId: "dev-persist"},
	}).Error)
	suite.Require().NoError(suite.db.Create(&dbom.ExportedShare{
		Name:               "stay-share",
		MountPointDataPath: &stayPath,
		MountPointDataRoot: &root,
		MountPointData:     dbom.MountPointPath{Path: stayPath, Root: &root, Type: "ADDON", DeviceId: "dev-stay"},
	}).Error)

	diskID, partID := "disk-persist", "part-persist"
	disk := dto.Disk{Id: &diskID, Partitions: &map[string]dto.Partition{
		partID: {Id: &partID, DiskId: &diskID},
	}}
	suite.Require().NoError(suite.disks.AddOrUpdate(&disk))
	// The original path is stale; the new one is live.
	suite.Require().NoError(suite.disks.AddOrUpdateMountPoint(diskID, partID, dto.MountPointData{
		Path: oldPath, DeviceId: partID, IsMounted: false, IsInvalid: true,
	}))
	suite.Require().NoError(suite.disks.AddOrUpdateMountPoint(diskID, partID, dto.MountPointData{
		Path: newPath, DeviceId: partID, IsMounted: true, IsHAMounted: true,
	}))
	// The other share is still served at its path.
	suite.Require().NoError(suite.disks.AddOrUpdateMountPoint(diskID, partID, dto.MountPointData{
		Path: stayPath, DeviceId: "dev-stay", IsMounted: true,
	}))

	suite.Require().NoError(suite.shareService.ReassociateShareMount("move-share", newPath, root, partID))
	suite.Require().NoError(suite.shareService.ReassociateShareMount("stay-share", "/media/ignored", root, "dev-stay"))

	var moved dbom.ExportedShare
	suite.Require().NoError(suite.db.Where(g.ExportedShare.Name.Eq("move-share")).First(&moved).Error)
	suite.Require().NotNil(moved.MountPointDataPath)
	suite.Equal(newPath, *moved.MountPointDataPath)

	var newRow dbom.MountPointPath
	suite.Require().NoError(suite.db.Where("path = ? AND root = ?", newPath, root).First(&newRow).Error)
	suite.Equal(partID, newRow.DeviceId)

	var staleCount int64
	suite.Require().NoError(suite.db.Unscoped().Model(&dbom.MountPointPath{}).
		Where("path = ? AND root = ?", oldPath, root).Count(&staleCount).Error)
	suite.Equal(int64(1), staleCount, "old mount row is kept: exported_shares has a foreign key on (path, root)")

	var stayed dbom.ExportedShare
	suite.Require().NoError(suite.db.Where(g.ExportedShare.Name.Eq("stay-share")).First(&stayed).Error)
	suite.Require().NotNil(stayed.MountPointDataPath)
	suite.Equal(stayPath, *stayed.MountPointDataPath)
}

// TestReassociateShareMountIgnoresStaleCacheMountedFlag covers the stale
// volume-cache row from #1670: the old path still reads IsMounted=true in the
// DiskMap, but the OS mount table no longer has it, so the share must move to
// the live path instead of being blocked forever.
func (suite *ShareServiceSuite) TestReassociateShareMountIgnoresStaleCacheMountedFlag() {
	restore := service.MockIsMounted(func(string) (bool, error) { return false, nil })
	suite.T().Cleanup(restore)

	root := "/"
	oldPath, newPath := "/media/stale-old", "/mnt/stale-new"
	suite.Require().NoError(suite.db.Create(&dbom.ExportedShare{
		Name:               "stale-share",
		MountPointDataPath: &oldPath,
		MountPointDataRoot: &root,
		MountPointData:     dbom.MountPointPath{Path: oldPath, Root: &root, Type: "HOST", DeviceId: "dev-stale"},
	}).Error)

	diskID, partID := "disk-stale", "part-stale"
	suite.Require().NoError(suite.disks.AddOrUpdate(&dto.Disk{Id: &diskID, Partitions: &map[string]dto.Partition{
		partID: {Id: &partID, DiskId: &diskID},
	}}))
	// The cache still claims the unmounted HA path is mounted; the live addon
	// path is mounted as well, so only the OS table can disambiguate.
	suite.Require().NoError(suite.disks.AddOrUpdateMountPoint(diskID, partID, dto.MountPointData{
		Path: oldPath, DeviceId: partID, IsMounted: true, IsHAMounted: true, Type: "HOST",
	}))
	suite.Require().NoError(suite.disks.AddOrUpdateMountPoint(diskID, partID, dto.MountPointData{
		Path: newPath, DeviceId: partID, IsMounted: true, Type: "ADDON",
	}))

	suite.Require().NoError(suite.shareService.ReassociateShareMount("stale-share", newPath, root, partID))

	var moved dbom.ExportedShare
	suite.Require().NoError(suite.db.Where(g.ExportedShare.Name.Eq("stale-share")).First(&moved).Error)
	suite.Require().NotNil(moved.MountPointDataPath)
	suite.Equal(newPath, *moved.MountPointDataPath, "a stale cached mounted flag must not pin the share")
}

// TestVerifyShare_HAMountedUsageDerivedFromSupervisor verifies that a share on
// an HA-managed mount takes its Usage from the Supervisor mount (issue #1646).
func (suite *ShareServiceSuite) TestVerifyShare_HAMountedUsageDerivedFromSupervisor() {
	controller := mock.NewMockController(suite.T())
	supervisorMock := mock.Mock[service.SupervisorServiceInterface](controller)
	suite.shareService.SetSupervisorService(supervisorMock)

	mounts := map[string]mount.Mount{
		"ha_usbtest": {
			Name:  new("ha_usbtest"),
			Usage: new(mount.MountUsage("media")),
		},
	}
	mock.When(supervisorMock.NetworkGetAllMounted(mock.Any[context.Context]())).ThenReturn(mounts, nil)

	share := dto.SharedResource{
		Name:  "ha_usbtest",
		Usage: dto.UsageAsNone,
		MountPointData: &dto.MountPointData{
			Path:        "/media/ha_usbtest",
			IsMounted:   true,
			IsHAMounted: true,
			Type:        "HOST",
		},
	}

	suite.Require().NoError(suite.shareService.VerifyShare(&share))
	suite.Equal(dto.UsageAsMedia, share.Usage)
}
