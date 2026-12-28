package service

import (
	"context"
	"testing"

	"github.com/dianlight/srat/dbom"
	"github.com/dianlight/srat/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestIsShareNFSExportable_UsesAdapterWhenFsTypeAvailable(t *testing.T) {
	ctx := context.Background()

	share := dto.SharedResource{
		MountPointData: &dto.MountPointData{
			Partition: &dto.Partition{
				FsType: new("ext4"),
				FilesystemInfo: &dto.FilesystemInfo{
					Support: &dto.FilesystemSupport{IsExportable: false},
				},
			},
		},
	}

	assert.True(t, isShareNFSExportable(ctx, share), "ext4 should be exportable via adapter decision")
}

func TestIsShareNFSExportable_ApfsStaysNonExportable(t *testing.T) {
	ctx := context.Background()

	share := dto.SharedResource{
		MountPointData: &dto.MountPointData{
			Partition: &dto.Partition{
				FsType: new("apfs"),
				FilesystemInfo: &dto.FilesystemInfo{
					Support: &dto.FilesystemSupport{IsExportable: true},
				},
			},
		},
	}

	assert.False(t, isShareNFSExportable(ctx, share), "apfs should not be exportable via adapter decision")
}

func TestResolveActualMountPointPath_PrefersMountedPartitionPath(t *testing.T) {
	mountedPath := "/mnt/live"
	fallbackPath := "/mnt/fallback"
	sharePath := ""

	partition := &dto.Partition{
		MountPointData: &map[string]dto.MountPointData{
			"fallback": {Path: fallbackPath, IsMounted: false},
			"live":     {Path: mountedPath, IsMounted: true},
		},
	}

	share := dto.SharedResource{
		MountPointData: &dto.MountPointData{
			Path:      sharePath,
			Partition: partition,
		},
	}

	assert.Equal(t, mountedPath, resolveActualMountPointPath(share))
}

func TestResolveShareExportPathIncludesSubfolder(t *testing.T) {
	share := dto.SharedResource{MountPointData: &dto.MountPointData{Path: "/mnt/DATA1"}}
	assert.Equal(t, "/mnt/DATA1", resolveShareExportPath(share))

	share.Subfolder = new("emperor")
	assert.Equal(t, "/mnt/DATA1/emperor", resolveShareExportPath(share))

	assert.Empty(t, resolveShareExportPath(dto.SharedResource{Subfolder: new("emperor")}))
}

func TestMatchPartitionWithDevName(t *testing.T) {
	partition := &dto.Partition{
		Id:               new("ata-test-part1"),
		LegacyDeviceName: new("sda1"),
		LegacyDevicePath: new("/dev/sda1"),
		DevicePath:       new("/dev/disk/by-id/ata-test-part1"),
	}

	assert.True(t, matchPartitionWithDevName(partition, "sda1"))
	assert.True(t, matchPartitionWithDevName(partition, "/dev/sda1"))
	assert.True(t, matchPartitionWithDevName(partition, "ata-test-part1"))
	assert.False(t, matchPartitionWithDevName(partition, "sdb1"))
}

func TestEnrichSharePartitionFromCache_PopulatesPartitionAndFsType(t *testing.T) {
	partitionID := "part-001"
	diskID := "disk-001"
	fsType := "ext4"
	devPath := "/dev/disk/by-id/test-part-001"

	disk := dto.Disk{
		Id: &diskID,
		Partitions: &map[string]dto.Partition{
			partitionID: {
				Id:         &partitionID,
				DiskId:     &diskID,
				FsType:     &fsType,
				DevicePath: &devPath,
			},
		},
	}
	disks := dto.NewDiskMapFrom(&disk)

	share := dto.SharedResource{MountPointData: &dto.MountPointData{DeviceId: partitionID}}
	enrichSharePartitionFromCache(&share, disks, dto.HaNativeStorageModeAuto)

	require.NotNil(t, share.MountPointData.Partition)
	require.NotNil(t, share.MountPointData.FSType)
	assert.Equal(t, fsType, *share.MountPointData.FSType)
	assert.Equal(t, partitionID, *share.MountPointData.Partition.Id)
}

func TestEnrichSharePartitionFromCache_NormalizedPathVariant(t *testing.T) {
	partitionID := "part-002"
	diskID := "disk-002"
	mp := dto.MountPointData{
		Path:      "/mnt/Media_Drive",
		IsMounted: true,
		IsInvalid: false,
		DeviceId:  partitionID,
	}
	disk := dto.Disk{Id: &diskID, Partitions: &map[string]dto.Partition{
		partitionID: {Id: &partitionID, DiskId: &diskID, MountPointData: &map[string]dto.MountPointData{"/mnt/Media_Drive": mp}},
	}}
	disks := dto.NewDiskMapFrom(&disk)

	share := dto.SharedResource{MountPointData: &dto.MountPointData{Path: "/mnt/Media Drive", DeviceId: partitionID, IsMounted: false, IsInvalid: true}}
	enrichSharePartitionFromCache(&share, disks, dto.HaNativeStorageModeAuto)

	assert.Equal(t, "/mnt/Media_Drive", share.MountPointData.Path)
	assert.True(t, share.MountPointData.IsMounted)
	assert.False(t, share.MountPointData.IsInvalid)
}

func TestEnrichSharePartitionFromCache_CacheMissMountedStaysValid(t *testing.T) {
	disks := dto.NewDiskMap()
	share := dto.SharedResource{MountPointData: &dto.MountPointData{
		Path:      "/mnt/does-not-exist",
		IsMounted: true,
		IsInvalid: true,
	}}
	enrichSharePartitionFromCache(&share, disks, dto.HaNativeStorageModeAuto)
	assert.True(t, share.MountPointData.IsMounted)
	assert.False(t, share.MountPointData.IsInvalid)
}

func TestHashDirtyTracker_IsStableAndDistinct(t *testing.T) {
	trackerA := dto.DataDirtyTracker{Users: true, Shares: false, Settings: true}
	trackerB := dto.DataDirtyTracker{Users: true, Shares: true, Settings: true}

	hashA1 := hashDirtyTracker(trackerA)
	hashA2 := hashDirtyTracker(trackerA)
	hashB := hashDirtyTracker(trackerB)

	assert.Equal(t, hashA1, hashA2)
	assert.NotEqual(t, hashA1, hashB)
}

type stubForceUserGroupProber struct {
	user  string
	group string
}

func (s stubForceUserGroupProber) GetSambaForceUserGroup(fsType string) (string, string) {
	if fsType == "ntfs" || fsType == "ntfs3" {
		return "", ""
	}
	return s.user, s.group
}

func TestEnrichExportedShareForceUserGroup_NilShareIsNoop(t *testing.T) {
	enrichExportedShareForceUserGroup(nil, nil, nil)
}

func TestEnrichExportedShareForceUserGroup_NilProberFallsBackToRoot(t *testing.T) {
	dbs := dbom.ExportedShare{}
	fstype := "ntfs"
	enrichExportedShareForceUserGroup(&dbs, &dto.MountPointData{FSType: &fstype}, nil)
	assert.Equal(t, "root", dbs.ForceUser)
	assert.Equal(t, "root", dbs.ForceGroup)
}

func TestEnrichExportedShareForceUserGroup_NtfsOmitsForceUser(t *testing.T) {
	for _, fsType := range []string{"ntfs", "ntfs3"} {
		dbs := dbom.ExportedShare{}
		ft := fsType
		enrichExportedShareForceUserGroup(&dbs, &dto.MountPointData{FSType: &ft}, stubForceUserGroupProber{user: "root", group: "root"})
		assert.Empty(t, dbs.ForceUser, fsType)
		assert.Empty(t, dbs.ForceGroup, fsType)
	}
}

func TestEnrichExportedShareForceUserGroup_Ext4KeepsRoot(t *testing.T) {
	dbs := dbom.ExportedShare{}
	fstype := "ext4"
	enrichExportedShareForceUserGroup(&dbs, &dto.MountPointData{FSType: &fstype}, stubForceUserGroupProber{user: "root", group: "root"})
	assert.Equal(t, "root", dbs.ForceUser)
	assert.Equal(t, "root", dbs.ForceGroup)
}

func TestEnrichExportedShareForceUserGroup_FallsBackToPartitionFsType(t *testing.T) {
	dbs := dbom.ExportedShare{}
	partFs := "ntfs3"
	enrichExportedShareForceUserGroup(&dbs, &dto.MountPointData{Partition: &dto.Partition{FsType: &partFs}}, stubForceUserGroupProber{user: "root", group: "root"})
	assert.Empty(t, dbs.ForceUser)
	assert.Empty(t, dbs.ForceGroup)
}

func TestEnrichExportedShareForceUserGroup_UnknownFsFallsBackToRoot(t *testing.T) {
	dbs := dbom.ExportedShare{}
	fstype := "weirdfs"
	enrichExportedShareForceUserGroup(&dbs, &dto.MountPointData{FSType: &fstype}, stubForceUserGroupProber{user: "root", group: "root"})
	assert.Equal(t, "root", dbs.ForceUser)
	assert.Equal(t, "root", dbs.ForceGroup)
}

func TestEnrichExportedShareForceUserGroup_RealFilesystemService(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// nil event bus is safe: GetSambaForceUserGroup only consults the
	// adapter registry, never the bus. This proves the live wiring used by
	// jSONFromDatabase (real *FilesystemService as forceUserGroupProber).
	prober := NewFilesystemService(ctx, cancel, nil)

	ntfs := dbom.ExportedShare{}
	enrichExportedShareForceUserGroup(&ntfs, &dto.MountPointData{FSType: new("ntfs")}, prober)
	assert.Empty(t, ntfs.ForceUser)
	assert.Empty(t, ntfs.ForceGroup)

	ntfs3 := dbom.ExportedShare{}
	enrichExportedShareForceUserGroup(&ntfs3, &dto.MountPointData{FSType: new("ntfs3")}, prober)
	assert.Empty(t, ntfs3.ForceUser)
	assert.Empty(t, ntfs3.ForceGroup)

	ext4 := dbom.ExportedShare{}
	enrichExportedShareForceUserGroup(&ext4, &dto.MountPointData{FSType: new("ext4")}, prober)
	assert.Equal(t, "root", ext4.ForceUser)
	assert.Equal(t, "root", ext4.ForceGroup)

	unknown := dbom.ExportedShare{}
	enrichExportedShareForceUserGroup(&unknown, &dto.MountPointData{FSType: new("weirdfs")}, prober)
	assert.Equal(t, "root", unknown.ForceUser)
	assert.Equal(t, "root", unknown.ForceGroup)
}

func TestHANFSMountPath(t *testing.T) {
	share := dto.SharedResource{Name: "EMPEROR", MountPointData: &dto.MountPointData{Path: "/mnt/DATA1"}}
	assert.Equal(t, "DATA1", haNFSMountPath(share))

	share.Subfolder = new("emperor")
	assert.Equal(t, "DATA1/emperor", haNFSMountPath(share))

	assert.Equal(t, "NOPATH", haNFSMountPath(dto.SharedResource{Name: "NOPATH"}), "falls back to the share name")
}
