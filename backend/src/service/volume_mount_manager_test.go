// Package service_test contains tests for the service layer.
package service_test

import (
	"context"
	"sync"
	"testing"

	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/internal/ctxkeys"
	"github.com/dianlight/srat/internal/darwinstubs/mount"
	"github.com/dianlight/srat/service"
	"github.com/ovechkin-dm/mockio/v2/matchers"
	"github.com/ovechkin-dm/mockio/v2/mock"
	"github.com/stretchr/testify/suite"
	"gitlab.com/tozd/go/errors"
	"go.uber.org/fx"
	"go.uber.org/fx/fxtest"
)

// VolumeMountManagerTestSuite exercises the OS-level unmount flag mapping in
// volumeMountManager.Unmount (H6): a normal unmount must pass no flags so a
// busy filesystem surfaces the real error, and a force unmount must detach
// lazily (MNT_DETACH) so it always succeeds.
type VolumeMountManagerTestSuite struct {
	suite.Suite
	app       *fxtest.App
	mounter   service.VolumeMountManagerInterface
	mockFsSvc service.FilesystemServiceInterface
	ctrl      *matchers.MockController
	ctx       context.Context
	cancel    context.CancelFunc
	disks     *dto.DiskMap
	eventBus  events.EventBusInterface
}

func TestVolumeMountManagerTestSuite(t *testing.T) {
	suite.Run(t, new(VolumeMountManagerTestSuite))
}

func (suite *VolumeMountManagerTestSuite) SetupTest() {
	suite.app = fxtest.New(suite.T(),
		fx.Provide(
			func() *matchers.MockController { return mock.NewMockController(suite.T()) },
			func() (context.Context, context.CancelFunc) {
				return context.WithCancel(context.WithValue(context.Background(), ctxkeys.WaitGroup, &sync.WaitGroup{}))
			},
			func() *dto.ContextState {
				return &dto.ContextState{DatabasePath: "file::memory:?cache=shared&_pragma=foreign_keys(1)"}
			},
			func() *dto.DiskMap { return dto.NewDiskMap() },
			events.NewEventBus,
			service.NewVolumeMountManager,
			mock.Mock[service.FilesystemServiceInterface],
		),
		fx.Populate(&suite.mounter),
		fx.Populate(&suite.mockFsSvc),
		fx.Populate(&suite.ctrl),
		fx.Populate(&suite.ctx),
		fx.Populate(&suite.cancel),
		fx.Populate(&suite.disks),
		fx.Populate(&suite.eventBus),
	)
	suite.app.RequireStart()
}

func (suite *VolumeMountManagerTestSuite) TearDownTest() {
	if suite.cancel != nil {
		suite.cancel()
	}
	if suite.ctx != nil {
		if wg := suite.ctx.Value(ctxkeys.WaitGroup); wg != nil {
			wg.(*sync.WaitGroup).Wait()
		}
	}
	if suite.app != nil {
		suite.app.RequireStop()
	}
}

// seedMountPoint registers a disk/partition/mount point in the cache so the
// manager can update it after a successful unmount.
func (suite *VolumeMountManagerTestSuite) seedMountPoint() *dto.MountPointData {
	diskID := "disk-h6"
	partID := "part-h6"
	devicePath := "/dev/h6"
	fsType := "ext4"

	disk := &dto.Disk{
		Id: &diskID,
		Partitions: &map[string]dto.Partition{
			partID: {Id: &partID, DiskId: &diskID, DevicePath: &devicePath},
		},
	}
	suite.Require().NoError(suite.disks.AddOrUpdate(disk))

	md := &dto.MountPointData{
		Path:      "/mnt/h6",
		DeviceId:  partID,
		IsMounted: true,
		FSType:    &fsType,
		Partition: &dto.Partition{
			Id:     &partID,
			DiskId: &diskID,
		},
	}
	suite.Require().NoError(suite.disks.AddOrUpdateMountPoint(diskID, partID, *md))
	return md
}

// TestMount_SuccessUpdatesCacheAndEmits verifies the happy path still works:
// the converter result is cached as mounted and a MountPointEvent is
// emitted after the cache update.
func (suite *VolumeMountManagerTestSuite) TestMount_SuccessUpdatesCacheAndEmits() {
	diskID := "disk-mount-ok"
	partID := "part-mount-ok"
	devicePath := "/dev/mount-ok"
	fsType := "ext4"

	suite.Require().NoError(suite.disks.AddOrUpdate(&dto.Disk{
		Id: &diskID,
		Partitions: &map[string]dto.Partition{
			partID: {Id: &partID, DiskId: &diskID, DevicePath: &devicePath},
		},
	}))
	md := &dto.MountPointData{
		Path:      "/mnt/mount-ok",
		DeviceId:  partID,
		Root:      "/",
		FSType:    &fsType,
		Flags:     &dto.MountFlags{},
		Partition: &dto.Partition{Id: &partID, DiskId: &diskID, DevicePath: &devicePath},
	}
	suite.Require().NoError(suite.disks.AddOrUpdateMountPoint(diskID, partID, *md))

	mock.When(suite.mockFsSvc.MountPartition(
		mock.AnyContext(), mock.Any[string](), mock.Any[string](), mock.Any[string](), mock.Any[string](), mock.Any[uintptr](), mock.Any[func() error](),
	)).ThenReturn(&mount.MountPoint{Path: "/mnt/mount-ok", Device: devicePath, FSType: "ext4"}, nil)

	var emitted int
	unregister := suite.eventBus.OnMountPoint(func(_ context.Context, _ events.MountPointEvent) errors.E {
		emitted++
		return nil
	})
	defer unregister()

	errE := suite.mounter.Mount(md, 0, "", "ext4")
	suite.Require().NoError(errE)
	suite.True(md.IsMounted)
	suite.Equal(1, emitted)

	cached, ok := suite.disks.GetMountPointByPath("/mnt/mount-ok")
	suite.Require().True(ok)
	suite.True(cached.IsMounted)
}

// TestMount_GenericFailureWrappedAsMountFail verifies an unexpected mount
// error keeps the ErrorMountFail contract with device/path/fstype context.
func (suite *VolumeMountManagerTestSuite) TestMount_GenericFailureWrappedAsMountFail() {
	md := suite.seedMountPoint()
	md.Partition.DevicePath = new("/dev/h6")

	mock.When(suite.mockFsSvc.MountPartition(
		mock.AnyContext(), mock.Any[string](), mock.Any[string](), mock.Any[string](), mock.Any[string](), mock.Any[uintptr](), mock.Any[func() error](),
	)).ThenReturn(nil, errors.New("mount /mnt/h6: no such device"))

	errE := suite.mounter.Mount(md, 0, "", "ext4")
	suite.Require().Error(errE)
	suite.ErrorIs(errE, dto.ErrorMountFail)
}

// TestMount_UnknownFilesystemPassesThrough verifies an unknown/unsupported
// filesystem keeps its domain error instead of being wrapped as Mount Fail
// (SRAT-BACKEND-1E), so it is not reported to Sentry as an unexpected error.
func (suite *VolumeMountManagerTestSuite) TestMount_UnknownFilesystemPassesThrough() {
	md := suite.seedMountPoint()
	md.Partition.DevicePath = new("/dev/h6")

	mock.When(suite.mockFsSvc.MountPartition(
		mock.AnyContext(), mock.Any[string](), mock.Any[string](), mock.Any[string](), mock.Any[string](), mock.Any[uintptr](), mock.Any[func() error](),
	)).ThenReturn(nil, errors.WithDetails(dto.ErrorUnknownFilesystem,
		"Device", "/dev/h6",
		"Message", dto.UnknownFilesystemMountHint,
	))

	errE := suite.mounter.Mount(md, 0, "", "")

	suite.Require().Error(errE)
	suite.ErrorIs(errE, dto.ErrorUnknownFilesystem)
	suite.NotErrorIs(errE, dto.ErrorMountFail)
}

// TestMount_BusyDowngradedToAlreadyMounted verifies an EBUSY mount failure
// is returned as ErrorAlreadyMounted (#1359) so callers skip quietly instead
// of reporting a Mount Fail to Sentry.
func (suite *VolumeMountManagerTestSuite) TestMount_BusyDowngradedToAlreadyMounted() {
	md := suite.seedMountPoint()
	md.Partition.DevicePath = new("/dev/h6")

	mock.When(suite.mockFsSvc.MountPartition(
		mock.AnyContext(), mock.Any[string](), mock.Any[string](), mock.Any[string](), mock.Any[string](), mock.Any[uintptr](), mock.Any[func() error](),
	)).ThenReturn(nil, errors.New("mount /mnt/h6: device or resource busy"))

	errE := suite.mounter.Mount(md, 0, "", "ext4")
	suite.Require().Error(errE)
	suite.ErrorIs(errE, dto.ErrorAlreadyMounted)
}

// TestMount_InvalidOptionNamedAsInvalidParameter verifies an EINVAL mount
// failure names the offending option set as ErrorInvalidParameter (#1359)
// instead of a generic Mount Fail.
func (suite *VolumeMountManagerTestSuite) TestMount_InvalidOptionNamedAsInvalidParameter() {
	md := suite.seedMountPoint()
	md.Partition.DevicePath = new("/dev/h6")

	mock.When(suite.mockFsSvc.MountPartition(
		mock.AnyContext(), mock.Any[string](), mock.Any[string](), mock.Any[string](), mock.Any[string](), mock.Any[uintptr](), mock.Any[func() error](),
	)).ThenReturn(nil, errors.New("mount /mnt/h6 (fs type ntfs3): invalid argument"))

	errE := suite.mounter.Mount(md, 0, "fmask=000,dmask=000", "ntfs3")
	suite.Require().Error(errE)
	suite.ErrorIs(errE, dto.ErrorInvalidParameter)
	details := errors.Details(errE)
	suite.Require().NotNil(details)
	suite.Contains(details["Message"], "fmask")
}

// TestUnmount_NormalPassesNoFlags verifies a normal (non-force) unmount calls
// UnmountPartition with (force=false, lazy=false): no MNT_DETACH, so a busy
// filesystem returns the real error instead of silently detaching.
func (suite *VolumeMountManagerTestSuite) TestUnmount_NormalPassesNoFlags() {
	md := suite.seedMountPoint()

	var capturedForce, capturedLazy bool
	mock.When(suite.mockFsSvc.UnmountPartition(
		mock.AnyContext(), mock.Exact(md.Path), mock.Exact("ext4"), mock.Any[bool](), mock.Any[bool](),
	)).
		ThenAnswer(matchers.Answer(func(args []any) []any {
			capturedForce = args[3].(bool)
			capturedLazy = args[4].(bool)
			return []any{nil}
		}))

	errE := suite.mounter.Unmount(md, false)
	suite.Require().NoError(errE)
	suite.False(capturedForce, "normal unmount must not set MNT_FORCE")
	suite.False(capturedLazy, "normal unmount must not set MNT_DETACH")
	suite.False(md.IsMounted, "successful unmount must mark the mount point as unmounted")
}

// TestUnmount_ForceDetachesLazily verifies a force unmount calls
// UnmountPartition with (force=false, lazy=true): MNT_DETACH guarantees the
// detach succeeds even when files are still open.
func (suite *VolumeMountManagerTestSuite) TestUnmount_ForceDetachesLazily() {
	md := suite.seedMountPoint()

	var capturedForce, capturedLazy bool
	mock.When(suite.mockFsSvc.UnmountPartition(
		mock.AnyContext(), mock.Exact(md.Path), mock.Exact("ext4"), mock.Any[bool](), mock.Any[bool](),
	)).
		ThenAnswer(matchers.Answer(func(args []any) []any {
			capturedForce = args[3].(bool)
			capturedLazy = args[4].(bool)
			return []any{nil}
		}))

	errE := suite.mounter.Unmount(md, true)
	suite.Require().NoError(errE)
	suite.False(capturedForce, "force unmount must not set MNT_FORCE")
	suite.True(capturedLazy, "force unmount must set MNT_DETACH (lazy)")
	suite.False(md.IsMounted, "successful unmount must mark the mount point as unmounted")
}

// TestUnmount_GenericErrorPropagates verifies a non-busy error from the
// filesystem layer is surfaced as ErrorUnmountFail for a normal unmount.
func (suite *VolumeMountManagerTestSuite) TestUnmount_GenericErrorPropagates() {
	md := suite.seedMountPoint()

	mock.When(suite.mockFsSvc.UnmountPartition(
		mock.AnyContext(), mock.Exact(md.Path), mock.Exact("ext4"), mock.Any[bool](), mock.Any[bool](),
	)).
		ThenReturn(errors.New("i/o error while unmounting"))

	errE := suite.mounter.Unmount(md, false)
	suite.Require().Error(errE)
	suite.ErrorIs(errE, dto.ErrorUnmountFail)
	suite.NotErrorIs(errE, dto.ErrorUnmountBusy)
	suite.True(md.IsMounted, "failed unmount must leave the mount point marked as mounted")
}

// TestUnmount_BusyClassifiedAsUnmountBusy verifies an EBUSY unmount failure
// is classified as ErrorUnmountBusy with the actionable hint (#1808) instead
// of the generic ErrorUnmountFail.
func (suite *VolumeMountManagerTestSuite) TestUnmount_BusyClassifiedAsUnmountBusy() {
	md := suite.seedMountPoint()

	mock.When(suite.mockFsSvc.UnmountPartition(
		mock.AnyContext(), mock.Exact(md.Path), mock.Exact("ext4"), mock.Any[bool](), mock.Any[bool](),
	)).
		ThenReturn(errors.New(`umount "/mnt/h6" flags 8: device or resource busy`))

	errE := suite.mounter.Unmount(md, false)
	suite.Require().Error(errE)
	suite.ErrorIs(errE, dto.ErrorUnmountBusy)
	suite.NotErrorIs(errE, dto.ErrorUnmountFail)
	details := errors.Details(errE)
	suite.Require().NotNil(details)
	suite.Equal(dto.UnmountBusyHint, details["Detail"])
	suite.True(md.IsMounted, "failed unmount must leave the mount point marked as mounted")
}

// TestUnmount_TargetTextDoesNotClassifyBusy verifies the busy classification
// ignores the mount target metadata: a non-busy failure whose path contains
// busy wording must stay ErrorUnmountFail (#1808 review).
func (suite *VolumeMountManagerTestSuite) TestUnmount_TargetTextDoesNotClassifyBusy() {
	md := suite.seedMountPoint()

	mock.When(suite.mockFsSvc.UnmountPartition(
		mock.AnyContext(), mock.Exact(md.Path), mock.Exact("ext4"), mock.Any[bool](), mock.Any[bool](),
	)).
		ThenReturn(errors.WithDetails(errors.New("permission denied"),
			"Target", "/mnt/device or resource busy", "Force", false, "Lazy", false))

	errE := suite.mounter.Unmount(md, false)
	suite.Require().Error(errE)
	suite.ErrorIs(errE, dto.ErrorUnmountFail)
	suite.NotErrorIs(errE, dto.ErrorUnmountBusy)
}

// TestUnmount_NilMountPoint verifies a nil mount point is rejected.
func (suite *VolumeMountManagerTestSuite) TestUnmount_NilMountPoint() {
	errE := suite.mounter.Unmount(nil, false)
	suite.Require().Error(errE)
	suite.ErrorIs(errE, dto.ErrorInvalidParameter)
}

// TestUnmount_UpdatesCacheBeforeEventEmission reproduces issue #971: the
// broadcaster serializes the shared DiskMap when the MountPointEvent is
// delivered (event bus dispatch is synchronous), so the cache must already
// reflect the unmounted state at emission time. Otherwise every WebSocket
// subscriber receives a stale is_mounted=true payload while REST stays
// correct, freezing the UI until reload.
func (suite *VolumeMountManagerTestSuite) TestUnmount_UpdatesCacheBeforeEventEmission() {
	md := suite.seedMountPoint()
	diskID := *md.Partition.DiskId
	partID := *md.Partition.Id

	var mountedAtEmission *bool
	unregister := suite.eventBus.OnMountPoint(func(_ context.Context, _ events.MountPointEvent) errors.E {
		for _, mp := range suite.disks.GetMountPointsForPartition(diskID, partID) {
			if mp.Path == md.Path {
				v := mp.IsMounted
				mountedAtEmission = &v
			}
		}
		return nil
	})
	defer unregister()

	mock.When(suite.mockFsSvc.UnmountPartition(
		mock.AnyContext(), mock.Exact(md.Path), mock.Exact("ext4"), mock.Any[bool](), mock.Any[bool](),
	)).ThenReturn(nil)

	errE := suite.mounter.Unmount(md, false)
	suite.Require().NoError(errE)

	suite.Require().NotNil(mountedAtEmission, "MountPointEvent must be emitted on unmount")
	suite.False(*mountedAtEmission,
		"DiskMap cache must be updated BEFORE MountPointEvent emission so WS broadcasts carry fresh data (#971)")
}

// TestMount_BusyInDetails verifies busy signals carried in error details
// (rather than the message) are also downgraded to AlreadyMounted.
func (suite *VolumeMountManagerTestSuite) TestMount_BusyInDetails() {
	newBusyMD := func() *dto.MountPointData {
		devicePath := "/dev/busy-details"
		partID := "part-busy-d"
		diskID := "disk-busy-d"
		fsType := "ntfs3"
		return &dto.MountPointData{
			Path:     "/mnt/busy-details",
			DeviceId: partID,
			FSType:   &fsType,
			Partition: &dto.Partition{
				Id: &partID, DiskId: &diskID, DevicePath: &devicePath,
			},
		}
	}
	stubBusy := func(err errors.E) {
		mock.When(suite.mockFsSvc.MountPartition(
			mock.AnyContext(), mock.Any[string](), mock.Any[string](), mock.Any[string](),
			mock.Any[string](), mock.Any[uintptr](), mock.Any[func() error](),
		)).
			ThenReturn((*mount.MountPoint)(nil), err)
	}

	stubBusy(errors.WithDetails(errors.New("mount failed"), "Error", "device or resource busy"))
	errE := suite.mounter.Mount(newBusyMD(), 0, "", "ntfs3")
	suite.Require().Error(errE)
	suite.ErrorIs(errE, dto.ErrorAlreadyMounted)
}

// TestMount_BusyNestedInDetails verifies a busy error nested inside details
// is also downgraded to AlreadyMounted.
func (suite *VolumeMountManagerTestSuite) TestMount_BusyNestedInDetails() {
	devicePath := "/dev/busy-nested"
	partID := "part-busy-n"
	diskID := "disk-busy-n"
	fsType := "ntfs3"
	md := &dto.MountPointData{
		Path:     "/mnt/busy-nested",
		DeviceId: partID,
		FSType:   &fsType,
		Partition: &dto.Partition{
			Id: &partID, DiskId: &diskID, DevicePath: &devicePath,
		},
	}

	mock.When(suite.mockFsSvc.MountPartition(
		mock.AnyContext(), mock.Any[string](), mock.Any[string](), mock.Any[string](),
		mock.Any[string](), mock.Any[uintptr](), mock.Any[func() error](),
	)).
		ThenReturn((*mount.MountPoint)(nil),
			errors.WithDetails(errors.New("mount failed"), "Error", errors.New("device or resource busy")))

	errE := suite.mounter.Mount(md, 0, "", "ntfs3")
	suite.Require().Error(errE)
	suite.ErrorIs(errE, dto.ErrorAlreadyMounted)
}
