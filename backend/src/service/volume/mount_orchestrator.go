// Package volume: mount orchestration (validation, mount/unmount delegation,
// automount retry guard and mount settings patches).
package volume

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/dianlight/srat/converter"
	"github.com/dianlight/srat/dbom"
	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/internal/osutil"
	"github.com/dianlight/srat/repository"
	"github.com/shomali11/util/xhashes"
	"gitlab.com/tozd/go/errors"
	"golang.org/x/sync/singleflight"
)

// FilesystemOps is the subset of FilesystemServiceInterface used by the
// orchestrator: flag conversion for mount syscalls, adapter-declared
// default flags, and label reads.
type FilesystemOps interface {
	MountFlagsToSyscallFlagAndData(inputFlags []dto.MountFlag) (uintptr, string, errors.E)
	GetDefaultMountFlags(fsType string) ([]dto.MountFlag, errors.E)
	GetPartitionLabel(ctx context.Context, devicePath, fsType string) (string, errors.E)
	FsTypeFromDevice(devicePath string) (string, errors.E)
}

// Mounter performs the OS-level mount work (VolumeMountManagerInterface
// method set, redeclared here so this package never imports service).
type Mounter interface {
	Mount(md *dto.MountPointData, flags uintptr, data, mountFsType string) errors.E
	Unmount(md *dto.MountPointData, force bool) errors.E
}

// HAProvisioner creates and removes Home Assistant disk mounts through the
// Supervisor mount API (implemented by service.SupervisorService).
type HAProvisioner interface {
	CreateDiskMount(ctx context.Context, req dto.HAMountBackendRequest) (mountName string, userPath string, err errors.E)
	RemoveDiskMount(ctx context.Context, mountName string) errors.E
}

// Notifier raises Home Assistant persistent notifications (nil-allowed).
type Notifier interface {
	CreatePersistentNotification(notificationID, title, message string) error
	DismissPersistentNotification(notificationID string) error
}

// automountRetryState tracks how many times an automount attempt for a given
// mount path has failed and when the next attempt is allowed.
type automountRetryState struct {
	attempts    int
	nextRetryAt time.Time
}

// OrchestratorParams wires a MountOrchestrator. HA may be nil (notifications
// are skipped). ResetAfter zero disables retry-budget reset (used by tests).
type OrchestratorParams struct {
	Ctx        context.Context
	Disks      *dto.DiskMap
	Filesystem FilesystemOps
	Mounter    Mounter
	HA         Notifier
	EventBus   events.EventBusInterface
	Repo       repository.MountPointPathRepositoryInterface
	// HAProvisioner provisions local disks through the Home Assistant mount
	// API when the user picks the HA backend (nil disables that backend).
	HAProvisioner HAProvisioner
	// HaNativeStorage reports the effective HA-native storage mode and whether
	// the detected HA versions support it. Nil defaults to auto/unsupported.
	HaNativeStorage func() (dto.HaNativeStorageMode, bool)
	ProtectedMode   func() bool
	Volumes         func() ([]*dto.Disk, errors.E)
	BackoffBase     time.Duration
	MaxAttempts     int
	ResetAfter      time.Duration
}

// MountOrchestrator owns mount/unmount operations, the automount retry guard
// and mount settings patches. It never touches *gorm.DB: writes go through
// the repository, cache state through *dto.DiskMap.
type MountOrchestrator struct {
	ctx      context.Context
	disks    *dto.DiskMap
	fs       FilesystemOps
	mounter  Mounter
	ha       Notifier
	eventBus events.EventBusInterface
	repo     repository.MountPointPathRepositoryInterface
	conv     converter.DtoToDbomConverterImpl

	protectedMode   func() bool
	volumes         func() ([]*dto.Disk, errors.E)
	haProvisioner   HAProvisioner
	haNativeStorage func() (dto.HaNativeStorageMode, bool)

	// Automount retry guard: bounds repeated mount attempts for the same
	// mount path. When the OS-level mount succeeds but the converter or
	// cache write fails, the emitted event can carry a stale IsMounted=false,
	// which re-enters the mount point handler and would otherwise loop
	// forever with one mount(2) per iteration. Attempts per path are capped
	// with exponential backoff between failures.
	automountBackoffBase time.Duration
	maxAutomountAttempts int
	// automountResetAfter is the cooldown after which an exhausted path's retry
	// budget is released, so a transient failure burst does not disable
	// automount for that path until the process restarts. Zero disables it.
	automountResetAfter time.Duration
	automountRetryMu    sync.Mutex
	automountRetries    map[string]automountRetryState

	// mountSf coalesces concurrent MountVolume calls for the same
	// device+path (e.g. a udev add storm) into a single OS mount attempt.
	mountSf singleflight.Group
}

// NewMountOrchestrator creates a MountOrchestrator, applying production
// retry defaults for non-positive BackoffBase/MaxAttempts.
func NewMountOrchestrator(in OrchestratorParams) *MountOrchestrator {
	backoff := in.BackoffBase
	if backoff <= 0 {
		backoff = 2 * time.Second
	}
	maxAttempts := in.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = 5
	}
	return &MountOrchestrator{
		ctx:                  in.Ctx,
		disks:                in.Disks,
		fs:                   in.Filesystem,
		mounter:              in.Mounter,
		ha:                   in.HA,
		eventBus:             in.EventBus,
		repo:                 in.Repo,
		haProvisioner:        in.HAProvisioner,
		haNativeStorage:      in.HaNativeStorage,
		protectedMode:        in.ProtectedMode,
		volumes:              in.Volumes,
		automountBackoffBase: backoff,
		maxAutomountAttempts: maxAttempts,
		automountResetAfter:  in.ResetAfter,
		automountRetries:     map[string]automountRetryState{},
	}
}

// IsProtectedMode reports whether mount/unmount operations are currently
// blocked by Protected mode. Handlers consult it to skip automount attempts
// early (#1340) instead of calling MountVolume and logging the expected
// guard error.
func (o *MountOrchestrator) IsProtectedMode() bool {
	return o != nil && o.protectedMode != nil && o.protectedMode()
}

// MountVolume validates a mount request and delegates the OS work to the
// mounter. Validation runs before any state mutation; the mounter updates
// the cache and emits only after the mount completes (#971).
func (o *MountOrchestrator) MountVolume(md *dto.MountPointData) errors.E {
	// Early validation of required fields
	if o.IsProtectedMode() {
		return errors.WithDetails(dto.ErrorOperationNotPermittedInProtectedMode,
			"Operation", "MountVolume",
			"Detail", "Mount operation is not permitted when ProtectedMode is enabled.",
		)
	}

	if md == nil {
		return errors.WithDetails(dto.ErrorInvalidParameter,
			"Message", "MountPointData is nil",
		)
	}

	// HA backend: provision the disk through the Supervisor instead of
	// mounting it locally. The path is assigned from the Supervisor response.
	if md.HAMountBackend != nil {
		return o.mountHAVolume(md)
	}

	if md.Path == "" {
		return errors.WithDetails(dto.ErrorInvalidParameter,
			"DeviceId", md.DeviceId,
			"Path", md.Path,
			"Message", "Mount point path is empty",
		)
	}

	// Home Assistant owns the mount lifecycle for its local disks (2026.11+
	// storage). HA ownership is runtime state, not a property of the path:
	// a persisted HA-usage path must become mountable again once HA has
	// unmounted it and the refresh cleared the cached flag (#1658).
	haManaged := md.IsHAMounted
	mode, supported := o.resolveHaNativeStorage()
	if mode == dto.HaNativeStorageModeOn && !supported {
		return errors.WithDetails(dto.ErrorHAManagedVolume,
			"Operation", "MountVolume",
			"Path", md.Path,
			"Detail", "HA-native storage is required by the current mode but not supported on this Home Assistant version.",
		)
	}
	// The path-prefix guard stays on for auto/on (fail-safe when the version
	// cannot be verified) and is disabled only in explicit off mode.
	if !haManaged && mode.GuardEnabled() {
		if mp, ok := o.disks.GetMountPointByPath(md.Path); ok && mp.IsHAMounted {
			haManaged = true
		}
	}
	// A live HA mount may not have reached the cache yet. The OS mount table
	// is authoritative for whether HA still owns an HA-usage path.
	if !haManaged && mode.GuardEnabled() && IsHAManagedMountPath(md.Path) {
		if mounted, err := osutil.IsMounted(md.Path); err == nil && mounted {
			haManaged = true
		}
	}
	if haManaged {
		md.IsHAMounted = true
		return errors.WithDetails(dto.ErrorHAManagedVolume,
			"Operation", "MountVolume",
			"Path", md.Path,
			"Detail", "Volume is mounted by Home Assistant; manage it in Settings > System > Storage.",
		)
	}

	// Reject paths the database cannot persist before any OS work (#1091).
	// Without this guard a colon path mounts at the OS level, returns
	// success, then fails async persistence and loses state on restart.
	if err := dbom.ValidateMountPointPath(md.Path); err != nil {
		return errors.WithDetails(dto.ErrorInvalidParameter,
			"DeviceId", md.DeviceId,
			"Path", md.Path,
			"Message", err.Error(),
			"SuggestedPath", dbom.SuggestSanitizedMountPointPath(md.Path),
		)
	}

	if md.Root == "" {
		return errors.WithDetails(dto.ErrorInvalidParameter,
			"DeviceId", md.DeviceId,
			"Root", md.Root,
			"Message", "Mount point root is empty",
		)
	}

	if md.DeviceId == "" {
		return errors.WithDetails(dto.ErrorInvalidParameter,
			"DeviceId", md.DeviceId,
			"Path", md.Path,
			"Message", "Source device name is empty in request",
		)
	}

	if md.Partition == nil || md.Partition.Id == nil || *md.Partition.Id == "" {
		findPartition := func() *dto.Partition {
			for _, disk := range o.disks.Snapshot() {
				if disk.Partitions == nil {
					continue
				}
				for _, part := range *disk.Partitions {
					if part.Id != nil && *part.Id == md.DeviceId {
						return &part
					}
				}
			}
			return nil
		}

		if part := findPartition(); part != nil {
			md.Partition = part
		} else if o.volumes != nil {
			// Refresh only when the requested device is missing from a
			// populated cache. Refreshing every mount request would recurse
			// when an event-driven automount calls MountVolume. Errors are
			// ignored so the request is still attempted with cached data.
			if _, errVolumes := o.volumes(); errVolumes != nil {
				slog.DebugContext(o.ctx, "MountVolume: volumes refresh failed, continuing with cached data", "error", errVolumes)
			}
			if part := findPartition(); part != nil {
				md.Partition = part
			}
		}
	}

	if md.Partition == nil {
		return errors.WithDetails(dto.ErrorDeviceNotFound,
			"DeviceId", md.DeviceId,
			"Path", md.Path,
			"Message", "Source device does not exist on the system",
		)
	}

	if md.Partition.DevicePath == nil || *md.Partition.DevicePath == "" {
		return errors.WithDetails(dto.ErrorDeviceNotFound,
			"DeviceId", md.DeviceId,
			"Path", md.Path,
			"Message", "Source device does not exist on the system",
		)
	}

	// Defensive guard (#1342): never attempt mount(2) for HAOS system paths
	// or the "native" pseudo-filesystem. Callers (HandleMountPointEvent,
	// HandlePartitionUdevAddEvent) skip quietly before this point; this
	// covers direct MountVolume callers with a non-retryable error so the
	// failure is not recorded as a mount failure nor reported to Sentry
	// as one.
	if shouldSkipMountRequest(md) {
		return errors.WithDetails(dto.ErrorInvalidParameter,
			"DeviceId", md.DeviceId,
			"Path", md.Path,
			"Message", "Mount skipped: HAOS system path or non-mountable filesystem",
			"FSType", automountFSType(md),
		)
	}

	devicePath := *md.Partition.DevicePath
	mountKey := mountSingleflightKey(devicePath, md.Path)
	mountRes, mountErr, _ := o.mountSf.Do(mountKey, func() (any, error) {
		ok, errS := osutil.IsMounted(md.Path)
		if errS != nil {
			// Note: IsMounted might fail if the path doesn't exist yet, which is fine before mounting.
			// Consider if this check needs refinement based on expected state.
			// For now, we proceed assuming an error here might be ignorable if ok is false.
			if ok { // Only return error if it claims to be mounted but check failed
				return nil, errors.WithDetails(dto.ErrorMountFail, "Detail", "Error checking mount status", "Path", md.Path, "Error", errS)
			}
			slog.DebugContext(o.ctx, "osutil.IsMounted check failed, but path not mounted, proceeding", "path", md.Path, "err", errS)
			ok = false // Ensure ok is false if IsMounted errored
		}

		if ok {
			slog.WarnContext(o.ctx, "Volume already mounted according to OS check", "device", md.DeviceId, "path", md.Path)
			return nil, errors.WithDetails(dto.ErrorAlreadyMounted,
				"Device", md.DeviceId,
				"Path", md.Path,
				"Message", "Volume is already mounted",
			)
		}

		// Device-level pre-check (#1359): the path may be free while the device
		// is already mounted elsewhere. Skip quietly instead of issuing a
		// mount(2) that fails with EBUSY and becomes a Sentry issue.
		if mounted, at, srcErr := osutil.IsSourceMounted(*md.Partition.DevicePath); srcErr != nil {
			slog.DebugContext(o.ctx, "osutil.IsSourceMounted check failed, proceeding", "device", md.DeviceId, "source", *md.Partition.DevicePath, "err", srcErr)
		} else if mounted {
			slog.WarnContext(o.ctx, "Device already mounted elsewhere according to OS check, skipping", "device", md.DeviceId, "source", *md.Partition.DevicePath, "mounted_at", at, "path", md.Path)
			return nil, errors.WithDetails(dto.ErrorAlreadyMounted,
				"Device", md.DeviceId,
				"DevicePath", *md.Partition.DevicePath,
				"Path", md.Path,
				"MountedAt", at,
				"Message", "Device is already mounted",
			)
		}

		// Initialize flags if nil to avoid nil pointer dereference
		if md.Flags == nil {
			md.Flags = &dto.MountFlags{}
			slog.DebugContext(o.ctx, "Initialized nil Flags to empty MountFlags", "device", md.DeviceId, "path", md.Path)
		}

		// Ensure DevicePath exists on the OS before probing its filesystem.
		// (The nil/empty check already returned above — this only verifies
		// OS-level existence.)
		if _, statErr := os.Stat(*md.Partition.DevicePath); statErr != nil {
			if os.IsPermission(statErr) {
				return nil, errors.WithDetails(dto.ErrorOperationNotPermitted,
					"DeviceId", md.DeviceId,
					"Path", md.Path,
					"DevicePath", *md.Partition.DevicePath,
					"Message", "Permission denied to access device",
					"Error", statErr.Error(),
				)
			}
			return nil, errors.WithDetails(dto.ErrorDeviceNotFound,
				"DeviceId", md.DeviceId,
				"Path", md.Path,
				"DevicePath", *md.Partition.DevicePath,
				"Message", "Device path does not exist",
				"Error", statErr.Error(),
			)
		}

		// Resolve the effective fstype before default-flag resolution: an
		// empty or "auto" request must never reach the mount layer as-is.
		// Probe the device with SRAT's signature detection so NTFS/exFAT
		// (unknown to u-root's magic table) mount with a concrete type, and
		// an unidentifiable filesystem fails deterministically before mount.
		effectiveFSType := automountFSType(md)
		if effectiveFSType == "" || strings.EqualFold(effectiveFSType, "auto") {
			detected, detectErr := o.fs.FsTypeFromDevice(*md.Partition.DevicePath)
			if detectErr != nil || strings.TrimSpace(detected) == "" {
				return nil, errors.WithDetails(dto.ErrorUnknownFilesystem,
					"Device", md.DeviceId,
					"DevicePath", *md.Partition.DevicePath,
					"Path", md.Path,
					"RequestedFSType", effectiveFSType,
					"Message", dto.UnknownFilesystemMountHint,
				)
			}
			effectiveFSType = strings.TrimSpace(detected)
		}

		// Merge adapter-declared default mount flags (e.g. NTFS fmask/dmask,
		// exFAT/FAT uid/gid/umask) underneath user-provided flags.
		// User-provided flags win on name collision so explicit configuration
		// is never overridden by defaults.
		effectiveFlags := *md.Flags
		if effectiveFSType != "" {
			if defaults, defaultsErr := o.fs.GetDefaultMountFlags(effectiveFSType); defaultsErr == nil && len(defaults) > 0 {
				present := make(map[string]struct{}, len(effectiveFlags))
				for _, f := range effectiveFlags {
					present[strings.ToLower(strings.TrimSpace(f.Name))] = struct{}{}
				}
				for _, d := range defaults {
					if _, ok := present[strings.ToLower(strings.TrimSpace(d.Name))]; !ok {
						effectiveFlags = append(effectiveFlags, d)
					}
				}
				if len(effectiveFlags) != len(*md.Flags) {
					slog.DebugContext(o.ctx, "Applying filesystem default mount flags", "device", md.DeviceId, "path", md.Path, "fstype", effectiveFSType, "defaults", defaults)
				}
			} else if defaultsErr != nil {
				slog.WarnContext(o.ctx, "Failed to resolve filesystem default mount flags", "device", md.DeviceId, "path", md.Path, "fstype", effectiveFSType, "err", defaultsErr)
			}
		}

		flags, data, err := o.fs.MountFlagsToSyscallFlagAndData(effectiveFlags)
		if err != nil {
			return nil, errors.WithDetails(dto.ErrorInvalidParameter,
				"Device", md.DeviceId,
				"Path", md.Path,
				"Message", "Invalid Flags",
				"Error", err,
			)
		}

		mountFsType := effectiveFSType

		if err := o.mounter.Mount(md, flags, data, mountFsType); err != nil {
			// EBUSY race (#1352, #1359): the device was mounted between the
			// pre-check and the syscall. Treat as already-mounted so callers
			// skip quietly instead of recording a failure or notifying.
			if errors.Is(err, dto.ErrorAlreadyMounted) || osutil.IsMountBusyError(err) {
				slog.WarnContext(o.ctx, "Mount raced with an existing mount, skipping quietly", "device", md.DeviceId, "path", md.Path, "err", err)
				return nil, errors.WithDetails(dto.ErrorAlreadyMounted,
					"Device", md.DeviceId,
					"Path", md.Path,
					"Message", "Volume is already mounted",
					"Error", err.Error(),
				)
			}
			return nil, err
		}

		// Dismiss any existing failure notifications since the mount was successful.
		o.dismissAutomountNotification(md.DeviceId, "automount_failure")
		o.dismissAutomountNotification(md.DeviceId, "unmounted_partition")

		return nil, nil
	})
	_ = mountRes
	if mountErr != nil {
		if mountErrE, ok := errors.AsType[errors.E](mountErr); ok {
			return mountErrE
		}
		return errors.WithStack(mountErr)
	}

	return nil
}

// mountSingleflightKey normalizes a device+path pair into a singleflight key
// so concurrent mounts for the same target coalesce to one OS attempt.
func mountSingleflightKey(devicePath, mountPath string) string {
	return strings.TrimSpace(devicePath) + "\x00" + filepath.Clean(strings.TrimSpace(mountPath))
}

// UnmountVolume resolves a mount point from the cache and unmounts it. A
// Home Assistant–mounted share is released via a Share REMOVE event instead.
// Cache invalidation precedes every emit (#971).
func (o *MountOrchestrator) UnmountVolume(path string, force bool) errors.E {
	// Early validation of required fields
	if o.IsProtectedMode() {
		return errors.WithDetails(dto.ErrorOperationNotPermittedInProtectedMode,
			"Operation", "UnmountVolume",
			"Detail", "Unmount operation is not permitted when ProtectedMode is enabled.",
		)
	}

	// Look up mount point data from in-memory cache first
	md, ok := o.disks.GetMountPointByPath(path)
	// An HA mount SRAT provisioned may be removed through the Supervisor API;
	// ownership is the persisted marker, never the path.
	if ok && md.HaMountName != nil {
		return o.removeHAMount(md)
	}
	if (ok && md.IsHAMounted) || IsHAManagedMountPath(path) {
		return errors.WithDetails(dto.ErrorHAManagedVolume,
			"Operation", "UnmountVolume",
			"Path", path,
			"Detail", "Volume is mounted by Home Assistant; unmount it in Settings > System > Storage.",
		)
	}
	if ok && md.Share != nil && md.Share.Status != nil && md.Share.Status.IsHAMounted {
		slog.DebugContext(o.ctx, "Found mount point as HAMounted", "path", path)
		md.IsInvalid = true
		_ = o.eventBus.EmitShare(events.ShareEvent{
			Type:  events.EventTypes.REMOVE,
			Share: md.Share,
		})
	} else if !ok {
		slog.WarnContext(o.ctx, "Mount point not found in cache, try to umount", "path", path)
		md = &dto.MountPointData{Path: path}
	}
	return o.unmountVolume(md, force)
}

func (o *MountOrchestrator) unmountVolume(md *dto.MountPointData, force bool) errors.E {
	return o.mounter.Unmount(md, force)
}

// AllowAutomountAttempt reports whether a new mount attempt for the given
// path is currently permitted. It returns (false, true) when the attempt
// budget is exhausted (terminal state) and (false, false) while backing off.
func (o *MountOrchestrator) AllowAutomountAttempt(path string) (allowed bool, exhausted bool) {
	o.automountRetryMu.Lock()
	defer o.automountRetryMu.Unlock()

	st, ok := o.automountRetries[path]
	if !ok {
		return true, false
	}
	// Release the budget after the cooldown so a transient failure burst does
	// not disable automount for this path until the process restarts. This also
	// deletes the entry, bounding the retry map's growth.
	if o.automountResetAfter > 0 && time.Since(st.nextRetryAt) >= o.automountResetAfter {
		delete(o.automountRetries, path)
		return true, false
	}
	if st.attempts >= o.maxAutomountAttempts {
		return false, true
	}
	if time.Now().Before(st.nextRetryAt) {
		return false, false
	}
	return true, false
}

// RecordAutomountFailure registers one failed mount attempt for the given
// path and schedules the next allowed attempt with exponential backoff.
func (o *MountOrchestrator) RecordAutomountFailure(path string) {
	o.automountRetryMu.Lock()
	defer o.automountRetryMu.Unlock()

	if o.automountRetries == nil {
		o.automountRetries = map[string]automountRetryState{}
	}
	st := o.automountRetries[path]
	st.attempts++
	backoff := o.automountBackoffBase << (st.attempts - 1)
	if backoff <= 0 {
		backoff = o.automountBackoffBase
	}
	st.nextRetryAt = time.Now().Add(backoff)
	o.automountRetries[path] = st
}

// ClearAutomountRetry removes the retry state for the given path after a
// successful mount attempt.
func (o *MountOrchestrator) ClearAutomountRetry(path string) {
	o.automountRetryMu.Lock()
	defer o.automountRetryMu.Unlock()
	delete(o.automountRetries, path)
}

// SetAutomountTuning overrides the retry guard parameters (used by tests).
func (o *MountOrchestrator) SetAutomountTuning(backoffBase time.Duration, maxAttempts int) {
	o.automountRetryMu.Lock()
	defer o.automountRetryMu.Unlock()
	o.automountBackoffBase = backoffBase
	o.maxAutomountAttempts = maxAttempts
}

// InferMountPointType defaults a missing mount point type from its path.
func InferMountPointType(mountPoint *dto.MountPointData) string {
	if mountPoint == nil {
		return "ADDON"
	}
	path := mountPoint.Path
	if path == "" {
		path = mountPoint.Root
	}
	if path == "" {
		return "ADDON"
	}
	if strings.HasPrefix(path, "/mnt") {
		return "ADDON"
	}
	return "HOST"
}

// haosSystemMountPaths are HAOS-provided internal shares (FS "native") that
// must never be automounted as block devices (#1342). Mirrors internalShares
// in service/share_service.go and the default shares in
// config/addon_json_config.go.
var haosSystemMountPaths = map[string]struct{}{
	"/config":        {},
	"/addons":        {},
	"/ssl":           {},
	"/share":         {},
	"/backup":        {},
	"/media":         {},
	"/addon_configs": {},
	"/local_apps":    {},
	"/app_configs":   {},
}

// IsSystemMountPath reports whether path is a known HAOS internal share.
func IsSystemMountPath(path string) bool {
	_, ok := haosSystemMountPaths[strings.TrimSpace(path)]
	return ok
}

// automountFSType returns the effective filesystem type for automount
// decisions, preferring the mount point FSType then the partition FsType.
func automountFSType(md *dto.MountPointData) string {
	if md == nil {
		return ""
	}
	if md.FSType != nil && strings.TrimSpace(*md.FSType) != "" {
		return strings.TrimSpace(*md.FSType)
	}
	if md.Partition != nil && md.Partition.FsType != nil {
		return strings.TrimSpace(*md.Partition.FsType)
	}
	return ""
}

// shouldSkipMountRequest gates explicit MountVolume requests. It deliberately
// does not reuse the path-prefix part of ShouldSkipAutomount: udev-driven
// automount stays conservative and skips HA-usage paths, but an explicit user
// request must be able to reuse such a path after HA unmounts the volume
// (#1658). Active HA mounts are already rejected by MountVolume's runtime
// ownership check.
func shouldSkipMountRequest(md *dto.MountPointData) bool {
	if md == nil {
		return true
	}
	if IsSystemMountPath(md.Path) {
		return true
	}
	return strings.EqualFold(automountFSType(md), "native")
}

// ShouldSkipAutomount reports whether an automount attempt must be skipped
// quietly: HAOS system paths are never block devices, and the "native"
// pseudo-filesystem has no kernel mount module so mount(2) always fails
// with ENODEV ("no such device") (#1342).
func ShouldSkipAutomount(md *dto.MountPointData) bool {
	return shouldSkipAutomount(md, dto.HaNativeStorageModeAuto)
}

// ShouldSkipAutomount honors the effective HA-native storage mode: in off
// mode the HA path-prefix heuristic is disabled (HA ownership from live state
// is still respected).
func (o *MountOrchestrator) ShouldSkipAutomount(md *dto.MountPointData) bool {
	mode, _ := o.resolveHaNativeStorage()
	return shouldSkipAutomount(md, mode)
}

func shouldSkipAutomount(md *dto.MountPointData, mode dto.HaNativeStorageMode) bool {
	if md == nil {
		return true
	}
	// HA-managed mounts are brought up by Home Assistant; SRAT must not
	// attempt its own mount, even when a startup flag is set.
	if md.IsHAMounted {
		return true
	}
	if mode.GuardEnabled() && IsHAManagedMountPath(md.Path) {
		return true
	}
	if IsSystemMountPath(md.Path) {
		return true
	}
	return strings.EqualFold(automountFSType(md), "native")
}

// PatchMountPointSettings applies a partial mount configuration update. The
// row write goes through the repository; the refreshed DTO is then merged
// into the cache and broadcast. Cache mutation precedes the emit (#971).
func (o *MountOrchestrator) PatchMountPointSettings(root string, path string, patchData dto.MountPointData) (*dto.MountPointData, errors.E) {
	dbMountData, err := o.repo.Patch(o.ctx, root, path, patchData)
	if err != nil {
		return nil, err
	}

	currentDto := dto.MountPointData{}
	// The converter uses the volume snapshot only to resolve the partition
	// from the DeviceId. Keep the snapshot even when the refresh fails so the
	// resolved Partition and the cache update stay consistent with the row
	// that was just written.
	var disksContext []*dto.Disk
	if o.volumes != nil {
		var errVolumes errors.E
		disksContext, errVolumes = o.volumes()
		if errVolumes != nil {
			slog.WarnContext(o.ctx, "PatchMountPointSettings: failed to refresh volumes data for partition resolution", "err", errVolumes)
		}
	}
	if convErr := o.conv.MountPointPathToMountPointData(dbMountData, &currentDto, disksContext); convErr != nil {
		return nil, errors.WithStack(convErr)
	}
	// IsHAMounted is runtime-only and is not restored by the converter; keep it across the cache write.
	if mp, ok := o.disks.GetMountPointByPath(path); (ok && mp.IsHAMounted) || IsHAManagedMountPath(path) {
		currentDto.IsHAMounted = true
	}
	// Update cached mount point data
	if currentDto.Partition != nil && currentDto.Partition.DiskId != nil && currentDto.Partition.Id != nil {
		err := o.disks.AddOrUpdateMountPoint(*currentDto.Partition.DiskId, *currentDto.Partition.Id, currentDto)
		if err != nil {
			slog.WarnContext(o.ctx, "Failed to update mount point in cache", "err", err)
		}
	} else {
		// Fallback: partition could not be resolved.
		updated := false
		if existing, ok := o.disks.GetMountPointByPath(path); ok {
			if existing.Partition != nil && existing.Partition.DiskId != nil && existing.Partition.Id != nil {
				existing.IsToMountAtStartup = currentDto.IsToMountAtStartup
				err := o.disks.AddOrUpdateMountPoint(*existing.Partition.DiskId, *existing.Partition.Id, *existing)
				if err != nil {
					slog.WarnContext(o.ctx, "Failed to update mount point in fallback cache update", "err", err)
				}
				updated = true
			}
		}
		if !updated {
			for dk, d := range o.disks.Snapshot() {
				if d.Partitions == nil {
					continue
				}
				for pid, part := range *d.Partitions {
					if part.MountPointData == nil {
						continue
					}
					if existing, ok := (*part.MountPointData)[path]; ok {
						existing.IsToMountAtStartup = currentDto.IsToMountAtStartup
						err := o.disks.AddOrUpdateMountPoint(dk, pid, existing)
						if err != nil {
							slog.WarnContext(o.ctx, "Failed to update mount point in fallback cache update", "err", err)
						}
						updated = true
						break
					}
				}
				if updated {
					break
				}
			}
		}
	}
	_ = o.eventBus.EmitMountPoint(events.MountPointEvent{
		Type:       events.EventTypes.UPDATE,
		MountPoint: &currentDto,
	})
	return &currentDto, nil
}

// GetDevicePathByDeviceID resolves a partition device id to its OS device
// path through the partition map; disk IDs never match here.
func (o *MountOrchestrator) GetDevicePathByDeviceID(deviceID string) (string, errors.E) {
	part, _, ok := o.disks.GetPartitionByID(deviceID)
	if !ok {
		return "", errors.WithDetails(dto.ErrorNotFound,
			"Message", "partition not found",
			"DeviceId", deviceID,
		)
	}
	path := o.disks.GetPartitionDevicePath(part)
	if path == "" {
		return "", errors.WithDetails(dto.ErrorDeviceNotFound,
			"Message", "device path not available",
			"DeviceId", deviceID,
		)
	}
	return path, nil
}

// createAutomountFailureNotification creates a persistent notification for failed automount operations
func (o *MountOrchestrator) createAutomountFailureNotification(mountPath, device string, err errors.E) {
	if o.ha == nil {
		slog.DebugContext(o.ctx, "Home Assistant service not available, skipping automount failure notification")
		return
	}

	notificationID := fmt.Sprintf("srat_automount_failure_%s", xhashes.SHA1(mountPath))
	title := "Automount Failed"

	var message string
	if errors.Is(err, dto.ErrorDeviceNotFound) {
		message = fmt.Sprintf("Device '%s' for mount point '%s' not found during startup. The device may have been removed or disconnected.", device, mountPath)
	} else if errors.Is(err, dto.ErrorMountFail) {
		message = fmt.Sprintf("Failed to mount device '%s' to '%s' during startup. Check device filesystem and permissions.", device, mountPath)
	} else {
		message = fmt.Sprintf("Automount failed for device '%s' to '%s': %s", device, mountPath, err.Error())
	}

	notifyErr := o.ha.CreatePersistentNotification(notificationID, title, message)
	if notifyErr != nil {
		slog.ErrorContext(o.ctx, "Failed to create automount failure notification", "mount_path", mountPath, "device", device, "err", notifyErr)
	} else {
		slog.InfoContext(o.ctx, "Created automount failure notification", "mount_path", mountPath, "device", device, "notification_id", notificationID)
	}
}

// dismissAutomountNotification dismisses an automount-related notification
func (o *MountOrchestrator) dismissAutomountNotification(deviceID string, notificationType string) {
	if o.ha == nil {
		return
	}

	notificationID := fmt.Sprintf("srat_%s_%s", notificationType, xhashes.SHA1(deviceID))

	notifyErr := o.ha.DismissPersistentNotification(notificationID)
	if notifyErr != nil {
		slog.WarnContext(o.ctx, "Failed to dismiss automount notification", "mount_path", deviceID, "notification_type", notificationType, "err", notifyErr)
	} else {
		slog.DebugContext(o.ctx, "Dismissed automount notification", "mount_path", deviceID, "notification_type", notificationType, "notification_id", notificationID)
	}
}

// haNativeStorage resolves the current HA-native storage mode and version
// support. It defaults to auto/unsupported when the gate is not wired (tests,
// standalone use), which keeps the 054 path guard on.
func (o *MountOrchestrator) resolveHaNativeStorage() (dto.HaNativeStorageMode, bool) {
	if o == nil || o.haNativeStorage == nil {
		return dto.HaNativeStorageModeAuto, false
	}
	mode, supported := o.haNativeStorage()
	return mode.Normalized(), supported
}

// HAPathGuardEnabled reports whether the HA path-prefix heuristic is active
// for the effective storage mode (disabled only in explicit "off" mode).
func (o *MountOrchestrator) HAPathGuardEnabled() bool {
	mode, _ := o.resolveHaNativeStorage()
	return mode.GuardEnabled()
}

// mountHAVolume provisions a disk through the Home Assistant mount API and
// records the returned user path as an HA-owned mount point. The Supervisor
// mount name is persisted as the ownership marker; on any failure the HA
// mount is removed again so a retry starts clean.
func (o *MountOrchestrator) mountHAVolume(md *dto.MountPointData) errors.E {
	mode, supported := o.resolveHaNativeStorage()
	if !mode.OffersHABackend(supported) {
		return errors.WithDetails(dto.ErrorInvalidParameter,
			"Operation", "MountVolume",
			"Detail", "Home Assistant storage backend is not available (check the storage mode and HA version).",
		)
	}
	if o.haProvisioner == nil {
		return errors.New("Home Assistant mount backend is not available")
	}

	req := *md.HAMountBackend
	partition := md.Partition
	if partition == nil && md.DeviceId != "" {
		if found, _, ok := o.disks.GetPartitionByID(md.DeviceId); ok {
			partition = found
		}
	}
	if partition != nil && md.Partition == nil {
		md.Partition = partition
	}
	if req.UUID == "" && req.Device == "" && partition != nil {
		if partition.Uuid != nil {
			req.UUID = *partition.Uuid
		}
		if req.UUID == "" {
			req.Device = o.disks.GetPartitionDevicePath(partition)
		}
	}
	name, userPath, err := o.haProvisioner.CreateDiskMount(o.ctx, req)
	if err != nil {
		return errors.WithStack(err)
	}
	if userPath == "" {
		_ = o.haProvisioner.RemoveDiskMount(o.ctx, name)
		return errors.New("Home Assistant returned no user path for the disk mount")
	}

	md.Path = userPath
	if md.Root == "" {
		md.Root = "/"
	}
	md.HaMountName = &name
	md.IsHAMounted = true
	md.IsMounted = true
	md.Type = "HOST"
	md.IsInvalid = false
	if md.IsToMountAtStartup == nil {
		md.IsToMountAtStartup = new(true)
	}
	if err := o.repo.Upsert(o.ctx, *md); err != nil {
		_ = o.haProvisioner.RemoveDiskMount(o.ctx, name)
		return errors.WithStack(err)
	}
	if md.Partition != nil && md.Partition.DiskId != nil && md.Partition.Id != nil {
		if cacheErr := o.disks.AddOrUpdateMountPoint(*md.Partition.DiskId, *md.Partition.Id, *md); cacheErr != nil {
			slog.WarnContext(o.ctx, "Failed to update HA mount point in cache", "err", cacheErr)
		}
	}
	return nil
}

// removeHAMount deletes an HA mount SRAT owns through the Supervisor API and
// then removes the local row and cache entry.
func (o *MountOrchestrator) removeHAMount(md *dto.MountPointData) errors.E {
	if o.haProvisioner == nil {
		return errors.New("Home Assistant mount backend is not available")
	}
	if err := o.haProvisioner.RemoveDiskMount(o.ctx, *md.HaMountName); err != nil {
		return errors.WithStack(err)
	}
	root := md.Root
	if root == "" {
		root = "/"
	}
	if err := o.repo.DeleteHard(o.ctx, md.Path, root); err != nil {
		slog.WarnContext(o.ctx, "Failed to delete local row for removed HA mount", "path", md.Path, "err", err)
	}
	if md.Partition != nil && md.Partition.DiskId != nil && md.Partition.Id != nil {
		o.disks.RemoveMountPoint(*md.Partition.DiskId, *md.Partition.Id, md.Path)
	}
	return nil
}
