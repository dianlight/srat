package service

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/dianlight/srat/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gitlab.com/tozd/go/errors"
)

// writeBootSectorForTest writes a boot sector carrying magic at offset so the
// adapter signature probe can be exercised without a real block device.
func writeBootSectorForTest(t *testing.T, name string, size, offset int, magic string) string {
	t.Helper()

	sector := make([]byte, size)
	copy(sector[offset:], magic)

	devicePath := filepath.Join(t.TempDir(), name)
	require.NoError(t, os.WriteFile(devicePath, sector, 0o600))
	return devicePath
}

func newTestFilesystemService() *FilesystemService {
	return NewFilesystemService(context.Background(), func() {}, nil).(*FilesystemService)
}

// TestResolveMountAdapter_AutoUsesDetectedFilesystem covers SRAT-BACKEND-1E:
// "auto" must resolve to the probed adapter and its concrete Linux mount type
// instead of falling through to ext4 with an empty fstype.
func TestResolveMountAdapter_AutoUsesDetectedFilesystem(t *testing.T) {
	fsService := newTestFilesystemService()
	devicePath := writeBootSectorForTest(t, "ntfs.img", 512, 3, "NTFS    ")

	for _, requested := range []string{"auto", "AUTO", ""} {
		t.Run("requested="+requested, func(t *testing.T) {
			adapter, mountFsType, err := fsService.resolveMountAdapter(devicePath, requested)

			require.Nil(t, err)
			require.NotNil(t, adapter)
			assert.Equal(t, "ntfs", adapter.GetName())
			assert.Equal(t, "ntfs3", mountFsType)
		})
	}
}

// TestResolveMountAdapter_DetectsExFAT verifies the exFAT magic resolves too,
// since u-root's magic table cannot detect it.
func TestResolveMountAdapter_DetectsExFAT(t *testing.T) {
	fsService := newTestFilesystemService()
	devicePath := writeBootSectorForTest(t, "exfat.img", 512, 3, "EXFAT   ")

	adapter, mountFsType, err := fsService.resolveMountAdapter(devicePath, "auto")

	require.Nil(t, err)
	require.NotNil(t, adapter)
	assert.Equal(t, "exfat", adapter.GetName())
	assert.Equal(t, "exfat", mountFsType)
}

// TestResolveMountAdapter_UnknownReturnsDomainError verifies an unidentifiable
// filesystem yields the stable unknown-filesystem error with actionable data.
func TestResolveMountAdapter_UnknownReturnsDomainError(t *testing.T) {
	fsService := newTestFilesystemService()
	devicePath := filepath.Join(t.TempDir(), "garbage")
	require.NoError(t, os.WriteFile(devicePath, []byte("not a filesystem"), 0o600))

	adapter, mountFsType, err := fsService.resolveMountAdapter(devicePath, "auto")

	require.NotNil(t, err)
	assert.Nil(t, adapter)
	assert.Empty(t, mountFsType)
	assert.ErrorIs(t, err, dto.ErrorUnknownFilesystem)
	assert.NotContains(t, err.Error(), "no suitable filesystem")

	details := errors.Details(err)
	require.NotNil(t, details)
	assert.Equal(t, devicePath, details["Device"])
	assert.Equal(t, "auto", details["RequestedFSType"])
	assert.Equal(t, dto.UnknownFilesystemMountHint, details["Message"])
}

// TestResolveMountAdapter_ExplicitTypePassesThrough verifies explicit types
// keep their adapter, and kernel-supported types without a SRAT adapter are
// still passed to the mount syscall unchanged.
func TestResolveMountAdapter_ExplicitTypePassesThrough(t *testing.T) {
	fsService := newTestFilesystemService()

	adapter, mountFsType, err := fsService.resolveMountAdapter("/dev/whatever", "ntfs")
	require.Nil(t, err)
	require.NotNil(t, adapter)
	assert.Equal(t, "ntfs", adapter.GetName())
	assert.Equal(t, "ntfs3", mountFsType)

	adapter, mountFsType, err = fsService.resolveMountAdapter("/dev/whatever", "iso9660")
	require.Nil(t, err)
	require.NotNil(t, adapter)
	assert.Equal(t, "ext4", adapter.GetName(), "unregistered kernel filesystems keep the generic mount adapter")
	assert.Equal(t, "iso9660", mountFsType)
}

// TestMountPartition_AutoDetectedFilesystemReachesMount verifies detection
// happens before mount: the NTFS magic is converted into the concrete ntfs3
// mount type instead of leaving the request unresolved.
func TestMountPartition_AutoDetectedFilesystemReachesMount(t *testing.T) {
	fsService := newTestFilesystemService()
	devicePath := writeBootSectorForTest(t, "ntfs.img", 512, 3, "NTFS    ")

	mp, err := fsService.MountPartition(context.Background(), devicePath, t.TempDir(), "", "", 0, nil)

	require.NotNil(t, err)
	assert.Nil(t, mp)
	details := errors.Details(err)
	require.NotNil(t, details)
	assert.Equal(t, "ntfs3", details["FSType"])
}

// TestMountPartition_UnknownFilesystemReturnsDomainError reproduces
// SRAT-BACKEND-1E: an empty (auto) fstype for a partition whose filesystem
// cannot be identified must surface a stable domain error instead of the raw
// u-root "no suitable filesystem" mount failure.
func TestMountPartition_UnknownFilesystemReturnsDomainError(t *testing.T) {
	fsService := newTestFilesystemService()

	devicePath := filepath.Join(t.TempDir(), "garbage")
	require.NoError(t, os.WriteFile(devicePath, []byte("not a filesystem"), 0o600))

	mp, err := fsService.MountPartition(context.Background(), devicePath, t.TempDir(), "", "", 0, nil)

	require.NotNil(t, err)
	assert.Nil(t, mp)
	assert.ErrorIs(t, err, dto.ErrorUnknownFilesystem)
	assert.NotContains(t, err.Error(), "no suitable filesystem")
}
