package volume_test

import (
	"context"
	"testing"

	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/service/volume"
	"github.com/stretchr/testify/suite"
	"gitlab.com/tozd/go/errors"
)

// fakeHAProvisioner records Home Assistant mount API calls.
type fakeHAProvisioner struct {
	created    []dto.HAMountBackendRequest
	removed    []string
	createErr  errors.E
	removeErr  errors.E
	mountName  string
	userPath   string
	createCall int
	removeCall int
}

func (f *fakeHAProvisioner) CreateDiskMount(_ context.Context, req dto.HAMountBackendRequest) (string, string, errors.E) {
	f.createCall++
	f.created = append(f.created, req)
	if f.createErr != nil {
		return "", "", f.createErr
	}
	name := f.mountName
	if name == "" {
		name = req.Name
	}
	return name, f.userPath, nil
}

func (f *fakeHAProvisioner) RemoveDiskMount(_ context.Context, mountName string) errors.E {
	f.removeCall++
	f.removed = append(f.removed, mountName)
	return f.removeErr
}

type HANativeStorageSuite struct {
	volumeTestFixture
	orchestrator *volume.MountOrchestrator
	mounter      *fakeOrchestratorMounter
	provisioner  *fakeHAProvisioner
	mode         dto.HaNativeStorageMode
	supported    bool
}

func TestHANativeStorageSuite(t *testing.T) {
	suite.Run(t, new(HANativeStorageSuite))
}

func (s *HANativeStorageSuite) SetupTest() {
	s.volumeTestFixture.SetupTest()
	s.mounter = &fakeOrchestratorMounter{}
	s.provisioner = &fakeHAProvisioner{userPath: "/media/ha_disk"}
	s.mode = dto.HaNativeStorageModeAuto
	s.supported = true
	s.orchestrator = volume.NewMountOrchestrator(volume.OrchestratorParams{
		Ctx:           s.ctx,
		Disks:         s.disks,
		Filesystem:    &fakeOrchestratorFS{},
		Mounter:       s.mounter,
		EventBus:      s.eventBus,
		Repo:          s.mountRepoIf,
		HAProvisioner: s.provisioner,
		HaNativeStorage: func() (dto.HaNativeStorageMode, bool) {
			return s.mode, s.supported
		},
		ProtectedMode: func() bool { return false },
		Volumes:       func() ([]*dto.Disk, errors.E) { return s.disks.All(), nil },
	})
}

func (s *HANativeStorageSuite) TestMountHAVolumeProvisionsAndPersists() {
	s.seedDiskWithPartition("disk-ha", "part-ha", "/dev/sda1")

	md := &dto.MountPointData{
		DeviceId: "part-ha",
		HAMountBackend: &dto.HAMountBackendRequest{
			Name:    "ha_disk",
			HaUsage: dto.HAMountBackendUsageMedia,
		},
	}

	err := s.orchestrator.MountVolume(md)

	s.Require().NoError(err)
	s.Equal(1, s.provisioner.createCall)
	s.Equal("/media/ha_disk", md.Path)
	s.Require().NotNil(md.HaMountName)
	s.Equal("ha_disk", *md.HaMountName)
	s.True(md.IsHAMounted)
	s.Equal("HOST", md.Type)
	s.Zero(s.mounter.mountCalls, "the local mounter must not run for an HA backend mount")

	rows, repoErr := s.mountRepoIf.FindByPath(s.ctx, "/media/ha_disk", "/")
	s.Require().NoError(repoErr)
	s.Require().Len(rows, 1)
	s.Require().NotNil(rows[0].HaMountName)
	s.Equal("ha_disk", *rows[0].HaMountName)
}

func (s *HANativeStorageSuite) TestMountHAVolumeRejectedWhenModeRequiresSupport() {
	s.mode = dto.HaNativeStorageModeOn
	s.supported = false

	err := s.orchestrator.MountVolume(&dto.MountPointData{
		DeviceId:       "part-ha",
		HAMountBackend: &dto.HAMountBackendRequest{Name: "ha_disk", HaUsage: dto.HAMountBackendUsageMedia},
	})

	s.Require().Error(err)
	s.Zero(s.provisioner.createCall)
}

func (s *HANativeStorageSuite) TestMountHAVolumeRollsBackWhenUserPathMissing() {
	s.provisioner.userPath = ""
	s.seedDiskWithPartition("disk-ha", "part-ha", "/dev/sda1")

	err := s.orchestrator.MountVolume(&dto.MountPointData{
		DeviceId:       "part-ha",
		HAMountBackend: &dto.HAMountBackendRequest{Name: "ha_disk", HaUsage: dto.HAMountBackendUsageMedia},
	})

	s.Require().Error(err)
	s.Equal(1, s.provisioner.removeCall)
}

func (s *HANativeStorageSuite) TestUnmountOwnedHAMountRemovesIt() {
	s.seedDiskWithPartition("disk-ha", "part-ha", "/dev/sda1")
	name := "ha_disk"
	owned := dto.MountPointData{
		Path:        "/media/ha_disk",
		Root:        "/",
		Type:        "HOST",
		DeviceId:    "part-ha",
		IsHAMounted: true,
		HaMountName: &name,
	}
	s.Require().NoError(s.mountRepoIf.Upsert(s.ctx, owned))
	s.Require().NoError(s.disks.AddOrUpdateMountPoint("disk-ha", "part-ha", owned))

	err := s.orchestrator.UnmountVolume("/media/ha_disk", false)

	s.Require().NoError(err)
	s.Equal([]string{"ha_disk"}, s.provisioner.removed)
	s.Zero(s.mounter.unmountCalls, "an owned HA mount is removed via the Supervisor, not umount(2)")
}

func (s *HANativeStorageSuite) TestUnmountForeignHAMountIsRejected() {
	err := s.orchestrator.UnmountVolume("/media/foreign_disk", false)

	s.Require().Error(err)
	s.ErrorIs(err, dto.ErrorHAManagedVolume)
	s.Zero(s.provisioner.removeCall)
}

func (s *HANativeStorageSuite) TestUnmountOwnedHAMountSurfacesSupervisorError() {
	s.seedDiskWithPartition("disk-ha", "part-ha", "/dev/sda1")
	name := "ha_disk"
	owned := dto.MountPointData{Path: "/media/ha_disk", Root: "/", Type: "HOST", DeviceId: "part-ha", HaMountName: &name}
	s.Require().NoError(s.mountRepoIf.Upsert(s.ctx, owned))
	s.Require().NoError(s.disks.AddOrUpdateMountPoint("disk-ha", "part-ha", owned))
	s.provisioner.removeErr = errors.New("supervisor down")

	err := s.orchestrator.UnmountVolume("/media/ha_disk", false)

	s.Require().Error(err)
	s.Zero(s.mounter.unmountCalls)
}

func (s *HANativeStorageSuite) TestShouldSkipAutomountHonorsMode() {
	haPath := &dto.MountPointData{Path: "/media/disk"}

	s.mode = dto.HaNativeStorageModeAuto
	s.True(s.orchestrator.ShouldSkipAutomount(haPath))

	s.mode = dto.HaNativeStorageModeOff
	s.False(s.orchestrator.ShouldSkipAutomount(haPath), "off mode disables HA path detection")

	live := &dto.MountPointData{Path: "/mnt/live", IsHAMounted: true}
	s.True(s.orchestrator.ShouldSkipAutomount(live), "live HA ownership is always respected")
}

func (s *HANativeStorageSuite) seedDiskWithPartition(diskID, partID, devicePath string) {
	diskIDCopy, partIDCopy, devCopy := diskID, partID, devicePath
	parts := map[string]dto.Partition{partID: {Id: &partIDCopy, DiskId: &diskIDCopy, DevicePath: &devCopy}}
	disk := dto.Disk{Id: &diskIDCopy, Partitions: &parts}
	s.Require().NoError(s.disks.AddOrUpdate(&disk))
}
