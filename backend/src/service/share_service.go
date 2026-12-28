package service

import (
	"context"
	"log/slog"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/dianlight/srat/converter"
	"github.com/dianlight/srat/dbom"
	"github.com/dianlight/srat/dbom/g"
	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/internal/osutil"
	"github.com/dianlight/srat/service/volume"
	"github.com/dianlight/tlog"
	"gitlab.com/tozd/go/errors"
	"go.uber.org/fx"
	"gorm.io/gorm"
)

var internalShares = map[string]dto.SharedResource{
	"/config": {
		Name:  "config",
		Usage: dto.UsageAsInternal,
	},
	"/addons": {
		Name:  "addons",
		Usage: dto.UsageAsInternal,
	},
	"/ssl": {
		Name:  "ssl",
		Usage: dto.UsageAsInternal,
	},
	"/share": {
		Name:  "share",
		Usage: dto.UsageAsInternal,
	},
	"/backup": {
		Name:  "backup",
		Usage: dto.UsageAsInternal,
	},
	"/media": {
		Name:  "media",
		Usage: dto.UsageAsInternal,
	},
	"/addon_configs": {
		Name:  "addon_configs",
		Usage: dto.UsageAsInternal,
	},
	"/local_apps": {
		Name:  "local_apps",
		Usage: dto.UsageAsInternal,
	},
	"/app_configs": {
		Name:  "app_configs",
		Usage: dto.UsageAsInternal,
	},
}

// legacyInternalShareDirs maps legacy standard share names to the new
// application-based directories they expose (issue #898). The old and new
// names point to the same directory.
var legacyInternalShareDirs = map[string]string{
	"addons":        "/local_apps",
	"addon_configs": "/app_configs",
}

// osStat is mockable so tests can simulate missing directories.
var osStat = os.Stat

// MockOsStat allows overriding os.Stat in tests.
func MockOsStat(fn func(string) (os.FileInfo, error)) {
	osStat = fn
}

// isMounted is mockable so tests can simulate the OS mount table.
var isMounted = osutil.IsMounted

// MockIsMounted allows overriding the OS mount-table check in tests. The
// returned function restores the previous override.
func MockIsMounted(fn func(string) (bool, error)) (restore func()) {
	old := isMounted
	isMounted = fn
	return func() { isMounted = old }
}

/*
ShareServiceInterface defines the interface for managing shared resources.

Copilot file rules:
- Always preload related data when fetching shares.

*/

type ShareServiceInterface interface {
	//	SaveAll(*[]dto.SharedResource) errors.E
	ListShares() ([]dto.SharedResource, errors.E)
	GetShare(name string) (*dto.SharedResource, errors.E)
	CreateShare(share dto.SharedResource) (*dto.SharedResource, errors.E)
	UpdateShare(name string, share dto.SharedResource) (*dto.SharedResource, errors.E)
	DeleteShare(name string) errors.E
	DisableShare(name string) (*dto.SharedResource, errors.E)
	EnableShare(name string) (*dto.SharedResource, errors.E)
	GetShareFromPath(path string) (*dto.SharedResource, errors.E)
	GetSharesByDeviceID(deviceID string) ([]dto.SharedResource, errors.E)
	ReassociateShareMount(shareName, path, root, deviceID string) errors.E
	SetShareFromPathEnabled(path string, enabled bool) (*dto.SharedResource, errors.E)
	//NotifyClient()
	VerifyShare(share *dto.SharedResource) errors.E
	ListVolumeFolders(mountPath, subfolder string) (*dto.VolumeFolders, errors.E)
	SetSupervisorService(s SupervisorServiceInterface)
}

type ShareService struct {
	ctx                context.Context
	db                 *gorm.DB
	disks              *dto.DiskMap
	supervisor_service SupervisorServiceInterface
	//exported_share_repo repository.ExportedShareRepositoryInterface
	user_service UserServiceInterface
	//mount_repo          repository.MountPointPathRepositoryInterface
	eventBus         events.EventBusInterface
	sharesQueueMutex *sync.RWMutex
	shareFolderMu    *sync.RWMutex
	dbomConv         converter.DtoToDbomConverterImpl
	settingService   SettingServiceInterface
	// stdShareNamesMode caches the standard_share_names setting so ListShares
	// (and every other annotating call) does not pay for a full settings-table
	// Load on every request. It is refreshed from SettingEvents emitted by
	// UpdateSettings; an empty cache falls back to a single Load.
	stdShareNamesMode atomic.Value // stores dto.StandardShareNamesMode
	// haNativeStorageMode caches the ha_native_storage_mode setting so the HA
	// path guard does not pay for a settings Load on every annotation.
	haNativeStorageMode atomic.Value // stores dto.HaNativeStorageMode
	//defaultConfig    *config.DefaultConfig
}

type ShareServiceParams struct {
	fx.In
	Ctx   context.Context
	Db    *gorm.DB
	Disks *dto.DiskMap `optional:"true"`
	//	SupervisorService SupervisorServiceInterface `optional:"true"`
	//ExportedShareRepo repository.ExportedShareRepositoryInterface
	UserService UserServiceInterface
	//MountRepo         repository.MountPointPathRepositoryInterface
	EventBus events.EventBusInterface
	//DefaultConfig *config.DefaultConfig
	SettingService SettingServiceInterface `optional:"true"`
}

func NewShareService(lc fx.Lifecycle, in ShareServiceParams) ShareServiceInterface {
	s := &ShareService{
		//exported_share_repo: in.ExportedShareRepo,
		user_service: in.UserService,
		//mount_repo:          in.MountRepo,
		//		supervisor_service: in.SupervisorService,
		ctx:      in.Ctx,
		db:       in.Db,
		disks:    in.Disks,
		eventBus: in.EventBus,
		//defaultConfig:    in.DefaultConfig,
		sharesQueueMutex: &sync.RWMutex{},
		shareFolderMu:    &sync.RWMutex{},
		dbomConv:         converter.DtoToDbomConverterImpl{},
		settingService:   in.SettingService,
	}
	unsubscribeMount := s.eventBus.OnMountPoint(func(ctx context.Context, event events.MountPointEvent) errors.E {
		slog.InfoContext(ctx, "Received MountPointEvent", "type", event.Type, "mountpoint", event.MountPoint)
		shares, err := s.getSharesFromPath(event.MountPoint.Path)
		if err != nil && !errors.Is(err, dto.ErrorShareNotFound) {
			return err
		}
		// A volume can carry several shares, one per subfolder (issue #184):
		// all of them follow its mount state.
		notified := make(map[string]bool, len(shares))
		for i := range shares {
			_ = s.eventBus.EmitShare(events.ShareEvent{
				Type:  events.EventTypes.UPDATE,
				Share: &shares[i], // Let subscribers fetch the share if needed
			})
			notified[shares[i].Name] = true
		}
		// An HA or addon remount can move the same device to a different
		// path. Notify shares still keyed to an old path so the dirty-data
		// pipeline regenerates smb.conf with the live mount path. This also
		// runs when other shares of the device already moved, so a share whose
		// reassociation failed is retried on the next event.
		byDevice, devErr := s.GetSharesByDeviceID(event.MountPoint.DeviceId)
		if devErr != nil {
			return devErr
		}
		for i := range byDevice {
			if notified[byDevice[i].Name] {
				continue
			}
			if event.MountPoint.IsMounted && !event.MountPoint.IsInvalid && byDevice[i].MountPointData != nil {
				if err := s.ReassociateShareMount(byDevice[i].Name, event.MountPoint.Path, event.MountPoint.Root, event.MountPoint.DeviceId); err != nil {
					slog.WarnContext(ctx, "Failed to reassociate share mount", "share", byDevice[i].Name, "path", event.MountPoint.Path, "err", err)
				} else {
					byDevice[i].MountPointData.Path = event.MountPoint.Path
				}
			}
			_ = s.eventBus.EmitShare(events.ShareEvent{
				Type:  events.EventTypes.UPDATE,
				Share: &byDevice[i], // Let subscribers fetch the share if needed
			})
			notified[byDevice[i].Name] = true
		}
		if len(notified) > 0 {
			return nil
		}
		if ensureErr := s.ensureInternalShare(ctx, event.MountPoint.Path, event.MountPoint); ensureErr != nil {
			return ensureErr
		}
		tlog.TraceContext(ctx, "No share found for mount point", "path", event.MountPoint.Path)
		return nil
	})

	// Keep the cached standard_share_names mode fresh without a DB round-trip:
	// UpdateSettings emits the full Settings, so the mode update is free.
	unsubscribeSetting := s.eventBus.OnSetting(func(_ context.Context, event events.SettingEvent) errors.E {
		if event.Setting != nil {
			s.setStandardShareNamesMode(event.Setting.StandardShareNames)
			s.setHaNativeStorageMode(event.Setting.HaNativeStorageMode)
		}
		return nil
	})

	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			// Test-only bypass: SRAT_MOCK=true skips host-touching seed in unit tests.
			// Defaults to off in production; never set in release environment.
			if os.Getenv("SRAT_MOCK") == "true" {
				return nil
			}
			for path := range internalShares {
				if err := s.ensureInternalShare(ctx, path, nil); err != nil {
					return err
				}
			}
			return nil
		},
		OnStop: func(_ context.Context) error {
			if unsubscribeMount != nil {
				unsubscribeMount()
			}
			if unsubscribeSetting != nil {
				unsubscribeSetting()
			}
			return nil
		},
	})
	return s
}

func (s *ShareService) ensureInternalShare(ctx context.Context, path string, mountPoint *dto.MountPointData) errors.E {
	share, ok := internalShares[path]
	if !ok {
		return nil
	}

	_, err := s.GetShareFromPath(path)
	if err == nil {
		return nil
	}
	if !errors.Is(err, dto.ErrorShareNotFound) {
		return err
	}

	if mountPoint != nil {
		share.MountPointData = mountPoint
	} else {
		share.MountPointData = &dto.MountPointData{
			Path:      path,
			Type:      "ADDON",
			DeviceId:  "internal:" + share.Name,
			IsMounted: true,
		}
	}

	admin, adminErr := s.user_service.GetAdmin()
	if adminErr != nil {
		slog.ErrorContext(ctx, "Error getting admin user for default share creation", "name", share.Name, "err", adminErr)
		return errors.WithStack(adminErr)
	}

	share.Users = []dto.User{*admin}
	slog.DebugContext(ctx, "Creating default share", "name", share.Name, "path", path)
	_, createErr := s.CreateShare(share)
	if createErr != nil {
		slog.ErrorContext(ctx, "Error creating default share", "name", share.Name, "path", path, "err", createErr)
		return createErr
	}

	return nil
}

func (s *ShareService) ListShares() ([]dto.SharedResource, errors.E) {
	shares, err := gorm.G[dbom.ExportedShare](s.db).
		Preload("MountPointData", nil).
		Preload("Users", nil).
		Preload("RoUsers", nil).
		Find(s.ctx)
	if err != nil {
		return nil, errors.Errorf("failed to list shares from repository: %w", err)
	}
	var conv converter.DtoToDbomConverterImpl
	var dtoShares []dto.SharedResource
	mode := s.currentStandardShareNamesMode()
	for _, share := range shares {
		dtoShare, err := conv.ExportedShareToSharedResource(share)
		if err != nil {
			return nil, errors.Wrap(err, "failed to convert share")
		}

		// Verify share validity
		err = s.VerifyShare(&dtoShare)
		if err != nil {
			slog.Error("Error verifying share", "share", dtoShare.Name, "err", err)
			continue
		}

		s.annotateStandardShareHiddenWithMode(&dtoShare, mode)

		dtoShares = append(dtoShares, dtoShare)
	}
	return dtoShares, nil
}

func (s *ShareService) GetShare(name string) (*dto.SharedResource, errors.E) {
	share, err := gorm.G[dbom.ExportedShare](s.db).
		Preload("MountPointData", nil).
		Preload("Users", nil).
		Preload("RoUsers", nil).
		Where(g.ExportedShare.Name.Eq(name)).First(s.ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.WithStack(dto.ErrorShareNotFound)
		}
		return nil, errors.Wrap(err, "failed to get share")
	}
	var conv converter.DtoToDbomConverterImpl
	dtoShare, errS := conv.ExportedShareToSharedResource(share)

	if errS != nil {
		return nil, errors.Wrap(errS, "failed to convert share")
	}

	if err := s.VerifyShare(&dtoShare); err != nil {
		slog.Warn("Share verification failed", "share", dtoShare.Name, "err", err)
	}

	s.annotateStandardShareHidden(&dtoShare)

	return &dtoShare, nil
}

// validateShareData validates a share payload before it reaches the database,
// turning DB constraint failures into a clean client error (issues #901-#903).
// requireMountData enforces that a share must carry a mount point with a path
// (used on create; updates may keep the existing mount point).
var shareNamePattern = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

func validateShareData(share dto.SharedResource, requireMountData bool) errors.E {
	if requireMountData && share.Name == "" {
		return errors.WithStack(dto.ErrorShareValidation)
	}
	if share.Name != "" {
		if len(share.Name) > 128 {
			return errors.WithStack(dto.ErrorShareValidation)
		}
		if !shareNamePattern.MatchString(share.Name) {
			return errors.WithStack(dto.ErrorShareValidation)
		}
	}
	if requireMountData && (share.MountPointData == nil || share.MountPointData.Path == "") {
		return errors.WithStack(dto.ErrorShareValidation)
	}
	if share.MountPointData != nil && share.MountPointData.Path != "" {
		if share.MountPointData.Type == "" || share.MountPointData.DeviceId == "" {
			return errors.WithStack(dto.ErrorShareValidation)
		}
		// Issue #1162: refuse shares pointing at volumes that are not mounted
		// (or are marked invalid) instead of creating is_valid:false shares
		// that spam "Share volume does not exist" warnings on every pass.
		// Updates that keep the existing mount point carry no mount data and
		// are unaffected; internal provisioning always passes mounted data.
		if share.MountPointData.IsInvalid || !share.MountPointData.IsMounted {
			return errors.WithStack(dto.ErrorShareValidation)
		}
	}
	return nil
}

// normalizeShareSubfolder cleans the share's subfolder in place (issue #184).
// A nil subfolder stays nil: on update it keeps the stored value.
func normalizeShareSubfolder(share *dto.SharedResource) errors.E {
	if share.Subfolder == nil {
		return nil
	}
	clean, err := dto.CleanShareSubfolder(*share.Subfolder)
	if err != nil {
		return err
	}
	share.Subfolder = &clean
	return nil
}

// activeShareFolders lists the subfolders exposed by the enabled shares on
// mountPath other than excludeName (issue #184). A NULL disabled column is an
// enabled share. A disabled share does not reserve its folder; enabling it
// checks the folder again (checkShareFolderFree).
func (s *ShareService) activeShareFolders(mountPath, excludeName string) ([]string, errors.E) {
	var others []string
	if err := s.db.WithContext(s.ctx).Model(&dbom.ExportedShare{}).
		Where("mount_point_data_path = ? AND name <> ? AND (disabled IS NULL OR disabled = ?)", mountPath, excludeName, false).
		Pluck("subfolder", &others).Error; err != nil {
		return nil, errors.Wrap(err, "failed to check whether the share folder is in use")
	}
	return others, nil
}

// checkShareFolderFree refuses to enable a share whose folder another enabled
// share exposed while it was disabled. It never creates folders.
func (s *ShareService) checkShareFolderFree(name string, mountPath *string, subfolder string, usage dto.HAMountUsage) errors.E {
	if usage == dto.UsageAsInternal || mountPath == nil || *mountPath == "" {
		return nil
	}
	others, err := s.activeShareFolders(*mountPath, name)
	if err != nil {
		return err
	}
	if slices.Contains(others, subfolder) || sameDirectoryAsAny(*mountPath, subfolder, others) {
		return errors.WithDetails(dto.ErrorShareFolderInUse, "Path", dto.ShareDirectory(*mountPath, subfolder))
	}
	return nil
}

// validateShareFolder checks the directory share `name` is about to expose
// (issue #184): no other enabled share may expose the same folder, also
// through a symlink inside the volume, and a subfolder must resolve inside its
// mounted volume (it is created when missing). excludeName is the share's
// stored name. Internal and standard-named shares keep their fixed directory:
// they cannot use a subfolder, and internal shares are not checked against
// other shares, so system provisioning can never be blocked.
func (s *ShareService) validateShareFolder(name, excludeName, mountPath, subfolder string, usage dto.HAMountUsage) errors.E {
	if _, standard := standardShareDir(name); subfolder != "" && (usage == dto.UsageAsInternal || standard) {
		return errors.WithDetails(dto.ErrorShareValidation, "Message", "internal and standard shares cannot use a subfolder")
	}
	if usage == dto.UsageAsInternal {
		return nil
	}
	others, errQ := s.activeShareFolders(mountPath, excludeName)
	if errQ != nil {
		return errQ
	}
	inUse := errors.WithDetails(dto.ErrorShareFolderInUse, "Path", dto.ShareDirectory(mountPath, subfolder))
	if slices.Contains(others, subfolder) {
		return inUse
	}
	if _, err := resolveShareDirectory(mountPath, subfolder, true); err != nil {
		return err
	}
	if sameDirectoryAsAny(mountPath, subfolder, others) {
		return inUse
	}
	return nil
}

func (s *ShareService) CreateShare(share dto.SharedResource) (*dto.SharedResource, errors.E) {
	if err := validateShareData(share, true); err != nil {
		return nil, err
	}
	// On create an absent subfolder means the volume root. Making it explicit
	// also covers restoring a deleted share below: its stored subfolder is
	// replaced and re-checked instead of silently kept.
	if share.Subfolder == nil {
		share.Subfolder = new("")
	}
	if err := normalizeShareSubfolder(&share); err != nil {
		return nil, err
	}
	// Hold the shared folder lock so a concurrent enable cannot take this
	// folder between the validation check and the insert (issue #184).
	s.shareFolderMu.Lock()
	defer s.shareFolderMu.Unlock()
	if err := s.validateShareFolder(share.Name, share.Name, share.MountPointData.Path, share.SubfolderOrRoot(), share.Usage); err != nil {
		return nil, err
	}

	checkRes := s.db.WithContext(s.ctx).Unscoped().Model(&dbom.ExportedShare{}).Where("name = ? and deleted_at IS NOT NULL", share.Name).Update("deleted_at", nil)
	if checkRes.Error != nil {
		slog.Error("Failed to check for existing share", "share_name", share.Name, "error", checkRes.Error)
		return nil, errors.Wrapf(checkRes.Error, "failed to check for existing share: %s", checkRes.Error.Error())
	} else if checkRes.RowsAffected > 0 {
		return s.UpdateShare(share.Name, share)
	}

	// An active share with the same name must surface as a clean Conflict
	// (409), not as a raw GORM unique-constraint failure (500). The soft-delete
	// restore above only handles deleted rows; active duplicates fall through
	// here. The Create-time ErrDuplicatedKey mapping below is the race fallback.
	var activeCount int64
	if err := s.db.WithContext(s.ctx).Model(&dbom.ExportedShare{}).
		Where("name = ? AND deleted_at IS NULL", share.Name).Count(&activeCount).Error; err != nil {
		return nil, errors.Wrapf(err, "failed to check for existing active share %s", share.Name)
	}
	if activeCount > 0 {
		return nil, errors.WithStack(dto.ErrorShareAlreadyExists)
	}

	var conv converter.DtoToDbomConverterImpl
	var dbShare dbom.ExportedShare
	err := conv.SharedResourceToExportedShare(share, &dbShare)
	if err != nil {
		return nil, errors.Wrap(err, "failed to convert share")
	}

	if len(dbShare.Users) == 0 {
		admin, err := s.user_service.GetAdmin()
		if err != nil {
			return nil, errors.Wrap(err, "failed to get admin user")
		}
		var dbomAdmin dbom.SambaUser
		err = s.dbomConv.UserToSambaUser(*admin, &dbomAdmin)
		if err != nil {
			return nil, errors.Wrap(err, "failed to convert admin user to dbom.SambaUser")
		}
		dbShare.Users = []dbom.SambaUser{dbomAdmin}
	}

	if errC := gorm.G[dbom.ExportedShare](s.db).Create(s.ctx, &dbShare); errC != nil {
		// Duplicate share names must surface as a clean Conflict (409) via
		// dto.ErrorShareAlreadyExists, not leak a raw GORM unique-constraint
		// failure out as a 500. Active duplicates hit the DB unique index;
		// soft-deleted ones were already restored above via UpdateShare.
		if errors.Is(errC, gorm.ErrDuplicatedKey) {
			return nil, errors.WithStack(dto.ErrorShareAlreadyExists)
		}
		return nil, errors.Errorf("failed to save share '%s' to repository: %w", share.Name, errC)
	}

	var convOut converter.DtoToDbomConverterImpl
	dtoShare, errS := convOut.ExportedShareToSharedResource(dbShare)
	if errS != nil {
		return nil, errors.Wrap(errS, "failed to convert share")
	}

	if err := s.VerifyShare(&dtoShare); err != nil {
		slog.Warn("Share verification failed", "share", dtoShare.Name, "err", err)
	}

	s.annotateStandardShareHidden(&dtoShare)

	_ = s.eventBus.EmitShare(events.ShareEvent{
		Type:  events.EventTypes.ADD,
		Share: &dtoShare,
	})

	return &dtoShare, nil
}

func (s *ShareService) UpdateShare(name string, share dto.SharedResource) (*dto.SharedResource, errors.E) {
	if err := validateShareData(share, false); err != nil {
		return nil, err
	}
	if err := normalizeShareSubfolder(&share); err != nil {
		return nil, err
	}

	dbShare, err := gorm.G[dbom.ExportedShare](s.db).
		Preload("MountPointData", nil).
		Preload("Users", nil).
		Preload("RoUsers", nil).
		Where(g.ExportedShare.Name.Eq(name)).First(s.ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.WithStack(dto.ErrorShareNotFound)
		}
		return nil, errors.Wrap(err, "failed to get share")
	}
	originalName := dbShare.Name
	originalPath, originalSubfolder := "", dbShare.Subfolder
	if dbShare.MountPointDataPath != nil {
		originalPath = *dbShare.MountPointDataPath
	}
	wasDisabled := dbShare.Disabled != nil && *dbShare.Disabled

	var conv converter.DtoToDbomConverterImpl
	err = conv.SharedResourceToExportedShare(share, &dbShare)
	if err != nil {
		return nil, errors.Wrap(err, "failed to convert share")
	}
	updatedName := dbShare.Name
	if dbShare.MountPointDataRoot != nil && *dbShare.MountPointDataRoot == "" {
		dbShare.MountPointDataRoot = nil
	}

	// Only a changed folder is checked, so editing other settings of a share
	// keeps working while its volume is unmounted.
	updatedPath := originalPath
	if dbShare.MountPointDataPath != nil {
		updatedPath = *dbShare.MountPointDataPath
	}
	folderChanged := updatedPath != originalPath || dbShare.Subfolder != originalSubfolder
	_, standardName := standardShareDir(updatedName)
	if folderChanged || (dbShare.Subfolder != "" && (dbShare.Usage == dto.UsageAsInternal || standardName)) {
		if err := s.validateShareFolder(updatedName, originalName, updatedPath, dbShare.Subfolder, dbShare.Usage); err != nil {
			return nil, err
		}
	} else if wasDisabled && (dbShare.Disabled == nil || !*dbShare.Disabled) {
		// Enabled again by this update: its folder may have been taken meanwhile.
		if err := s.checkShareFolderFree(originalName, dbShare.MountPointDataPath, dbShare.Subfolder, dbShare.Usage); err != nil {
			return nil, err
		}
	}

	if len(dbShare.Users) == 0 {
		adminUser, adminErr := s.user_service.GetAdmin()
		if adminErr != nil {
			return nil, errors.Wrap(adminErr, "failed to get admin user for new share")
		}
		var dbomAdmin dbom.SambaUser
		errS := s.dbomConv.UserToSambaUser(*adminUser, &dbomAdmin)
		if errS != nil {
			return nil, errors.Wrap(errS, "failed to convert admin user to dbom.SambaUser")
		}
		dbShare.Users = append(dbShare.Users, dbomAdmin)
	}

	txErr := s.db.WithContext(s.ctx).Transaction(func(tx *gorm.DB) error {
		if originalName != updatedName {
			var existingCount int64
			if err := tx.Model(&dbom.ExportedShare{}).Where("name = ?", updatedName).Count(&existingCount).Error; err != nil {
				return errors.Wrap(err, "failed to check target share name availability")
			}
			if existingCount > 0 {
				return errors.Errorf("share '%s' already exists", updatedName)
			}
		}

		var currentShare dbom.ExportedShare
		if err := tx.Where("name = ?", originalName).First(&currentShare).Error; err != nil {
			return errors.Wrapf(err, "failed to load current share '%s' for update", originalName)
		}

		// Clear associations before updating PK fields to avoid FK violations during rename.
		if err := tx.Model(&currentShare).Association("Users").Clear(); err != nil {
			return errors.Wrap(err, "failed to clear Users associations during update")
		}
		if err := tx.Model(&currentShare).Association("RoUsers").Clear(); err != nil {
			return errors.Wrap(err, "failed to clear RoUsers associations during update")
		}

		// Select the scalar columns explicitly so zero-values (e.g. false
		// booleans, empty strings) are persisted. GORM Updates with a struct
		// value skips zero-value fields, which made boolean share flags
		// (GuestOk, TimeMachine, RecycleBin) enable-only (issue #1191).
		if err := tx.Model(&currentShare).
			Omit("Users", "RoUsers").
			Select("Name", "Disabled", "VetoFiles", "TimeMachine", "RecycleBin", "GuestOk", "TimeMachineMaxSize", "Usage", "Subfolder", "MountPointDataPath", "MountPointDataRoot").
			Updates(&dbShare).Error; err != nil {
			return err
		}

		var reloadedShare dbom.ExportedShare
		if err := tx.Where("name = ?", updatedName).First(&reloadedShare).Error; err != nil {
			return errors.Wrapf(err, "failed to reload updated share '%s'", updatedName)
		}

		if err := tx.Model(&reloadedShare).Association("Users").Replace(dbShare.Users); err != nil {
			return errors.Wrap(err, "failed to update Users associations during update")
		}
		if err := tx.Model(&reloadedShare).Association("RoUsers").Replace(dbShare.RoUsers); err != nil {
			return errors.Wrap(err, "failed to update RoUsers associations during update")
		}

		return nil
	})
	if txErr != nil {
		return nil, errors.Wrapf(txErr, "failed to update share '%s' err %v", updatedName, txErr)
	}

	updatedDbShare, err := gorm.G[dbom.ExportedShare](s.db).
		Preload("MountPointData", nil).
		Preload("Users", nil).
		Preload("RoUsers", nil).
		Where(g.ExportedShare.Name.Eq(updatedName)).First(s.ctx)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to load updated share '%s'", updatedName)
	}

	createdDtoShare, errS := conv.ExportedShareToSharedResource(updatedDbShare)
	if errS != nil {
		return nil, errors.Wrapf(errS, "failed to convert created dbom.ExportedShare back to dto.SharedResource for share '%s'", updatedDbShare.Name)
	}

	if err := s.VerifyShare(&createdDtoShare); err != nil {
		slog.Warn("New share verification failed", "share", createdDtoShare.Name, "err", err)
	}

	s.annotateStandardShareHidden(&createdDtoShare)

	_ = s.eventBus.EmitShare(events.ShareEvent{
		Type:  events.EventTypes.UPDATE,
		Share: &createdDtoShare,
	})

	return &createdDtoShare, nil
}

// DeleteShare deletes a shared resource by its name.
func (s *ShareService) DeleteShare(name string) errors.E {
	var ashare *dto.SharedResource
	ashare, err := s.GetShare(name)
	if err != nil { // Leverage GetShare for not-found check
		return err
	}

	// Retrieve the share with associations to clear them before soft delete
	var dbShare dbom.ExportedShare
	if err := s.db.WithContext(s.ctx).
		Preload("Users").
		Preload("RoUsers").
		Where("name = ?", name).First(&dbShare).Error; err != nil {
		return errors.Wrap(err, "failed to retrieve share for deletion")
	}

	// Clear associations to avoid foreign key issues on recreation
	if err := s.db.WithContext(s.ctx).Model(&dbShare).Association("Users").Clear(); err != nil {
		return errors.Wrap(err, "failed to clear Users associations")
	}
	if err := s.db.WithContext(s.ctx).Model(&dbShare).Association("RoUsers").Clear(); err != nil {
		return errors.Wrap(err, "failed to clear RoUsers associations")
	}

	// Now perform the soft delete
	_, errS := gorm.G[dbom.ExportedShare](s.db).
		Where(g.ExportedShare.Name.Eq(name)).Delete(s.ctx)
	if errS != nil {
		return errors.Wrap(errS, "failed to delete share")
	}

	// Emit after the mutation so subscribers observing the event (e.g.
	// BroadcasterService re-listing shares) see the post-delete state
	// (issue #1197, same staleness class as #971).
	_ = s.eventBus.EmitShare(events.ShareEvent{
		Type:  events.EventTypes.REMOVE,
		Share: ashare,
	})
	return nil
}

// GetShareFromPath returns the share on a mount path. When subfolder shares
// split the volume (issue #184), the share of the volume root wins.
func (s *ShareService) GetShareFromPath(path string) (*dto.SharedResource, errors.E) {
	shares, err := s.getSharesFromPath(path)
	if err != nil {
		return nil, err
	}
	return &shares[0], nil
}

// getSharesFromPath returns every share on a mount path, the volume root
// share first, or dto.ErrorShareNotFound when there is none.
func (s *ShareService) getSharesFromPath(path string) ([]dto.SharedResource, errors.E) {
	rows, err := gorm.G[dbom.ExportedShare](s.db).
		Preload("MountPointData", nil).
		Preload("Users", nil).
		Preload("RoUsers", nil).
		Where(g.ExportedShare.MountPointDataPath.Eq(path)).
		Order("subfolder, name").
		Find(s.ctx)
	if err != nil {
		return nil, errors.Wrap(err, "failed to get shares by mount path")
	}
	if len(rows) == 0 {
		return nil, errors.WithStack(dto.ErrorShareNotFound)
	}
	var conv converter.DtoToDbomConverterImpl
	shares := make([]dto.SharedResource, 0, len(rows))
	for _, row := range rows {
		dtoShare, errS := conv.ExportedShareToSharedResource(row)
		if errS != nil {
			return nil, errors.Wrap(errS, "failed to convert share")
		}
		if err := s.VerifyShare(&dtoShare); err != nil {
			slog.Warn("Share verification failed", "share", dtoShare.Name, "err", err)
		}
		s.annotateStandardShareHidden(&dtoShare)
		shares = append(shares, dtoShare)
	}
	return shares, nil
}

// GetSharesByDeviceID returns every share whose mount row belongs to a device.
// Mount ownership changes (addon /mnt paths versus HA /media, /share, /backup
// paths) change the persisted path while the device stays the same, so the
// path-only GetShareFromPath lookup cannot find those shares. Related data is
// always preloaded, as required by the share service contract.
func (s *ShareService) GetSharesByDeviceID(deviceID string) ([]dto.SharedResource, errors.E) {
	if strings.TrimSpace(deviceID) == "" {
		return nil, nil
	}

	var rows []dbom.ExportedShare
	if err := s.db.WithContext(s.ctx).
		Preload("MountPointData", nil).
		Preload("Users", nil).
		Preload("RoUsers", nil).
		Joins("JOIN mount_point_paths ON mount_point_paths.path = exported_shares.mount_point_data_path AND mount_point_paths.root = exported_shares.mount_point_data_root").
		Where("mount_point_paths.device_id = ? AND exported_shares.deleted_at IS NULL", deviceID).
		Find(&rows).Error; err != nil {
		return nil, errors.Wrap(err, "failed to get shares by device id")
	}

	var conv converter.DtoToDbomConverterImpl
	shares := make([]dto.SharedResource, 0, len(rows))
	for _, row := range rows {
		dtoShare, errS := conv.ExportedShareToSharedResource(row)
		if errS != nil {
			return nil, errors.Wrap(errS, "failed to convert share")
		}
		if err := s.VerifyShare(&dtoShare); err != nil {
			slog.Warn("Share verification failed", "share", dtoShare.Name, "err", err)
		}
		s.annotateStandardShareHidden(&dtoShare)
		shares = append(shares, dtoShare)
	}
	return shares, nil
}

// ReassociateShareMount repoints a share to the live mount path after its
// device changed owners (addon /mnt path versus HA /media, /share, /backup).
// It only moves shares that are no longer served by their old path, in one
// transaction, and keeps the old mount row when another share still uses it.
func (s *ShareService) ReassociateShareMount(shareName, path, root, deviceID string) errors.E {
	if shareName == "" || path == "" {
		return nil
	}
	if root == "" {
		root = "/"
	}

	errTx := s.db.WithContext(s.ctx).Transaction(func(tx *gorm.DB) error {
		var share dbom.ExportedShare
		if err := tx.Preload("MountPointData", nil).Where(g.ExportedShare.Name.Eq(shareName)).First(&share).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return err
		}

		oldPath, oldRoot := "", "/"
		if share.MountPointDataPath != nil {
			oldPath = *share.MountPointDataPath
		}
		if share.MountPointDataRoot != nil {
			oldRoot = *share.MountPointDataRoot
		}
		if oldPath == path && oldRoot == root {
			return nil
		}
		if mp, ok := s.disks.GetMountPointByPath(oldPath); ok && mp != nil && mp.IsMounted && !mp.IsInvalid {
			// The DiskMap can lag behind the OS: a persisted row may still
			// read mounted after Home Assistant unmounted the disk (#1670),
			// which would block the re-association forever. When the mount
			// table is readable it is authoritative; keep the cache as the
			// fallback where it is not.
			if stillMounted, err := isMounted(oldPath); err != nil || stillMounted {
				// The share is still served where it is; never move it away.
				return nil
			}
		}

		var existing int64
		if err := tx.Model(&dbom.MountPointPath{}).
			Where("path = ? AND root = ?", path, root).Count(&existing).Error; err != nil {
			return err
		}
		if existing == 0 {
			mountType := "ADDON"
			if volume.IsHAManagedMountPathForMode(path, s.currentHaNativeStorageMode()) {
				mountType = "HOST"
			}
			newMount := dbom.MountPointPath{
				Path:               path,
				Root:               &root,
				Type:               mountType,
				DeviceId:           deviceID,
				FSType:             share.MountPointData.FSType,
				Flags:              share.MountPointData.Flags,
				Data:               share.MountPointData.Data,
				IsToMountAtStartup: share.MountPointData.IsToMountAtStartup,
			}
			if err := tx.Create(&newMount).Error; err != nil {
				return err
			}
		} else if deviceID != "" {
			// Use an unmodelled table update: GORM would otherwise invoke the
			// MountPointPath BeforeSave hook on the zero-value model and reject
			// it with "path cannot be empty".
			if err := tx.Table("mount_point_paths").
				Where("path = ? AND root = ?", path, root).Update("device_id", deviceID).Error; err != nil {
				return err
			}
		}

		if err := tx.Model(&dbom.ExportedShare{}).
			Where(g.ExportedShare.Name.Eq(shareName)).
			Updates(map[string]any{"mount_point_data_path": path, "mount_point_data_root": root}).Error; err != nil {
			return err
		}

		// Do not hard-delete the old mount row: exported_shares has a real
		// foreign key on (path, root), and soft-deleted shares still hold that
		// reference, so deletion fails with a constraint violation. The stale
		// row is harmless and is reconciled by the volume layer.
		return nil
	})
	if errTx != nil {
		return errors.Wrap(errTx, "failed to reassociate share mount")
	}
	return nil
}

func (s *ShareService) SetShareFromPathEnabled(path string, enabled bool) (*dto.SharedResource, errors.E) {
	share, err := gorm.G[dbom.ExportedShare](s.db).
		Preload("MountPointData", nil).
		Preload("Users", nil).
		Preload("RoUsers", nil).
		Where(g.ExportedShare.MountPointDataPath.Eq(path)).First(s.ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.WithStack(dto.ErrorShareNotFound)
		}
		return nil, errors.Wrap(err, "failed to get share by mount path")
	}
	if share.Disabled != nil && *share.Disabled == !enabled {
		// No change needed
		tlog.Debug("No update on Share", "path", path, "share", share)
		var conv converter.DtoToDbomConverterImpl
		dtoShare, err := conv.ExportedShareToSharedResource(share)
		if err != nil {
			return nil, errors.Wrap(err, "failed to convert share")
		}
		return &dtoShare, nil
	}

	disabled := !enabled
	share.Disabled = &disabled
	if res := s.db.WithContext(s.ctx).Where("name = ?", share.Name).Updates(&share); res.Error != nil {
		return nil, errors.Wrap(res.Error, "failed to save share")
	}

	if *share.Disabled && (share.Usage == dto.UsageAsMedia || share.Usage == dto.UsageAsBackup || share.Usage == dto.UsageAsShare) {
		// Umount the volume if the share is being disabled and is of type media/backup/share
		errE := s.supervisor_service.NetworkUnmountShare(s.ctx, share.Name)
		if errE != nil {
			slog.Error("Failed to unmount volume for disabled share", "share", share.Name, "error", errE)
		}
	}

	var conv converter.DtoToDbomConverterImpl
	dtoShare, errS := conv.ExportedShareToSharedResource(share)
	if errS != nil {
		return nil, errors.Wrap(errS, "failed to convert share")
	}
	_ = s.eventBus.EmitShare(events.ShareEvent{
		Type:  events.EventTypes.UPDATE,
		Share: &dtoShare,
	})

	return &dtoShare, nil
}

func (s *ShareService) setShareEnabled(name string, enabled bool) (*dto.SharedResource, errors.E) {
	share, err := gorm.G[dbom.ExportedShare](s.db).
		Preload("MountPointData", nil).
		Preload("Users", nil).
		Preload("RoUsers", nil).
		Where(g.ExportedShare.Name.Eq(name)).First(s.ctx)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.WithStack(dto.ErrorShareNotFound)
		}
		return nil, errors.Wrap(err, "failed to get share")
	}

	// Serialize the folder check and the enabling write so a concurrent
	// create or enable cannot take the folder in between (issue #184).
	s.shareFolderMu.Lock()
	defer s.shareFolderMu.Unlock()

	// A disabled share does not reserve its folder (issue #184): another
	// share may have taken it meanwhile.
	if enabled && share.Disabled != nil && *share.Disabled {
		if err := s.checkShareFolderFree(share.Name, share.MountPointDataPath, share.Subfolder, share.Usage); err != nil {
			return nil, err
		}
	}
	disabled := !enabled
	share.Disabled = &disabled
	if res := s.db.WithContext(s.ctx).Where("name = ?", share.Name).Updates(&share); res.Error != nil {
		return nil, errors.Errorf("failed to save share %w", res.Error)
	}
	var conv converter.DtoToDbomConverterImpl
	dtoShare, errS := conv.ExportedShareToSharedResource(share)
	if errS != nil {
		return nil, errors.Wrap(errS, "failed to convert share")
	}
	if err := s.VerifyShare(&dtoShare); err != nil {
		return nil, errors.Wrap(err, "failed to verify share")
	}
	s.annotateStandardShareHidden(&dtoShare)
	_ = s.eventBus.EmitShare(events.ShareEvent{
		Type:  events.EventTypes.UPDATE,
		Share: &dtoShare,
	})
	return &dtoShare, nil
}

func (s *ShareService) DisableShare(name string) (*dto.SharedResource, errors.E) {
	return s.setShareEnabled(name, false)
}

func (s *ShareService) EnableShare(name string) (*dto.SharedResource, errors.E) {
	return s.setShareEnabled(name, true)
}

// standardShareDir returns the directory exposed by a standard share name,
// resolving legacy names to the new application-based directories (issue #898).
func standardShareDir(name string) (string, bool) {
	if dir, ok := legacyInternalShareDirs[name]; ok {
		return dir, true
	}
	switch name {
	case "local_apps", "app_configs":
		return "/" + name, true
	}
	return "", false
}

// currentStandardShareNamesMode loads the mode best-effort; failures and a
// missing setting service default to both (visible) so listing never fails
// because of annotation (issue #1142).
// The mode is cached after the first Load and refreshed from SettingEvents,
// so steady-state ListShares calls avoid the full settings-table Load
// (a transaction over all properties plus conversion and defaults).
func (s *ShareService) currentStandardShareNamesMode() dto.StandardShareNamesMode {
	if cached, ok := s.stdShareNamesMode.Load().(dto.StandardShareNamesMode); ok {
		return cached
	}
	if s.settingService == nil {
		return dto.StandardShareNamesModeBoth
	}
	settings, err := s.settingService.Load()
	if err != nil || settings == nil {
		return dto.StandardShareNamesModeBoth
	}
	s.stdShareNamesMode.Store(settings.StandardShareNames)
	return settings.StandardShareNames
}

// setStandardShareNamesMode refreshes the cached standard_share_names mode,
// e.g. from SettingEvents, so readers never pay for a settings Load.
func (s *ShareService) setStandardShareNamesMode(mode dto.StandardShareNamesMode) {
	s.stdShareNamesMode.Store(mode)
}

// currentHaNativeStorageMode loads the storage mode best-effort; failures and
// a missing setting service default to auto so the HA path guard stays on.
func (s *ShareService) currentHaNativeStorageMode() dto.HaNativeStorageMode {
	if cached, ok := s.haNativeStorageMode.Load().(dto.HaNativeStorageMode); ok {
		return cached
	}
	if s.settingService == nil {
		return dto.HaNativeStorageModeAuto
	}
	settings, err := s.settingService.Load()
	if err != nil || settings == nil {
		return dto.HaNativeStorageModeAuto
	}
	s.haNativeStorageMode.Store(settings.HaNativeStorageMode)
	return settings.HaNativeStorageMode
}

// setHaNativeStorageMode refreshes the cached storage mode from SettingEvents.
func (s *ShareService) setHaNativeStorageMode(mode dto.HaNativeStorageMode) {
	s.haNativeStorageMode.Store(mode)
}

// annotateStandardShareHiddenWithMode marks mode-hidden standard shares.
func (s *ShareService) annotateStandardShareHiddenWithMode(share *dto.SharedResource, mode dto.StandardShareNamesMode) {
	if share == nil {
		return
	}
	if share.Status == nil {
		share.Status = &dto.SharedResourceStatus{}
	}
	share.Status.IsHidden = dto.IsStandardShareHidden(share.Name, mode)
}

// annotateStandardShareHidden loads the mode once and annotates the share.
func (s *ShareService) annotateStandardShareHidden(share *dto.SharedResource) {
	s.annotateStandardShareHiddenWithMode(share, s.currentStandardShareNamesMode())
}

// VerifyShare checks the validity of a share and disables it if invalid
// It handles the following scenarios:
// 1. Volume mounted and RW -> share active or not active as DB value and RW
// 2. Volume mounted and RO -> share active or not active as DB value and RO. No RW users
// 3. Volume not mounted -> share is not active and marked as anomaly (Invalid=true)
// 4. Volume not exists -> share is not active and marked as anomaly (Invalid=true)
func (s *ShareService) VerifyShare(share *dto.SharedResource) errors.E {
	if share == nil {
		return errors.New("share cannot be nil")
	}
	if share.Status == nil {
		share.Status = &dto.SharedResourceStatus{}
	}

	// HA ownership and live mount state are derived from the volume cache;
	// keep the share annotation in sync before validating it.
	enrichSharePartitionFromCache(share, s.disks, s.currentHaNativeStorageMode())
	share.Status.IsHAMounted = share.MountPointData != nil && (share.MountPointData.IsHAMounted || (share.MountPointData.Path != "" && volume.IsHAManagedMountPathForMode(share.MountPointData.Path, s.currentHaNativeStorageMode())))

	// For shares on HA-managed (host) mounts, Usage is owned by Home
	// Assistant: derive it from the Supervisor mount's usage instead of
	// trusting the locally stored value (issue #1646).
	if share.Status.IsHAMounted && s.supervisor_service != nil {
		if mounts, err := s.supervisor_service.NetworkGetAllMounted(s.ctx); err == nil {
			for _, m := range mounts {
				match := false
				if m.Name != nil && (strings.EqualFold(*m.Name, share.Name) || strings.EqualFold(*m.Name, sanitizeSupervisorMountName(share.Name))) {
					match = true
				}
				if !match && m.Share != nil && strings.EqualFold(*m.Share, share.Name) {
					match = true
				}
				if !match && m.Path != nil && share.MountPointData != nil && *m.Path != "" && *m.Path == share.MountPointData.Path {
					match = true
				}
				if match && m.Usage != nil {
					share.Usage = dto.HAMountUsage(*m.Usage)
					break
				}
			}
		}
	}

	// Issue #898/#900: standard share names (legacy and new) expose the new
	// application-based directories. Check directory existence FIRST for
	// standard shares so that legacy shares whose new directory exists stay
	// valid (making the smb.gtpl preexec deprecation warning reachable).
	if dir, ok := standardShareDir(share.Name); ok {
		info, err := osStat(dir)
		if err != nil || !info.IsDir() {
			slog.Warn("Standard share directory does not exist",
				"share", share.Name,
				"path", dir)
			share.Status.IsValid = false
			return nil
		}
		// Standard directory exists: skip the mount-data checks below and
		// fall through to the write-support handling.
	} else {
		// Case 4: Check if MountPointData exists and has a valid path
		if share.MountPointData == nil || share.MountPointData.Path == "" {
			slog.Warn("Share has no valid MountPointData", "share", share.Name)
			share.Status.IsValid = false
			return nil
		}

		// Case 4: Volume doesn't exist (marked as invalid in mount point)
		if share.MountPointData.IsInvalid {
			slog.Warn("Share volume does not exist",
				"share", share.Name,
				"path", share.MountPointData.Path)
			share.Status.IsValid = false
			return nil
		}

		// Case 3: Volume exists but is not mounted
		if !share.MountPointData.IsMounted {
			slog.Warn("Share volume is not mounted",
				"share", share.Name,
				"path", share.MountPointData.Path)
			share.Status.IsValid = false
			return nil
		}

		// Subfolder share (issue #184) whose folder is gone or now points
		// outside the volume: never fall back to exposing the volume root.
		if subfolder := share.SubfolderOrRoot(); subfolder != "" {
			if _, err := resolveShareDirectory(share.MountPointData.Path, subfolder, false); err != nil {
				slog.Warn("Share subfolder is not usable",
					"share", share.Name,
					"subfolder", subfolder,
					"err", err)
				share.Status.IsValid = false
				return nil
			}
		}
	}

	// Cases 1 & 2: Volume is mounted - validate write support vs user permissions
	if share.MountPointData != nil && share.MountPointData.IsWriteSupported != nil {
		if !*share.MountPointData.IsWriteSupported {
			// Case 2: Read-only volume - ensure no RW users
			for i := range share.Users {
				if len(share.Users[i].RwShares) > 0 {
					// Filter out this share from RW shares
					var newRwShares []string
					for _, rwShare := range share.Users[i].RwShares {
						if rwShare != share.Name {
							newRwShares = append(newRwShares, rwShare)
						}
					}
					share.Users[i].RwShares = newRwShares
					slog.Info("Removed RW permission from user on RO volume",
						"share", share.Name,
						"user", share.Users[i].Username,
						"path", share.MountPointData.Path)
				}
			}
		}
		// Case 1: RW volume - share state depends on DB disabled value (already set)
	}
	share.Status.IsValid = true
	return nil
}

func (s *ShareService) SetSupervisorService(svc SupervisorServiceInterface) {
	s.supervisor_service = svc
}
