package converter

import (
	"testing"

	"github.com/dianlight/srat/config"
	"github.com/dianlight/srat/dbom"
	"github.com/dianlight/srat/dto"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSubfolderRoundTripAcrossConverters covers the persistence symmetry of
// share subfolders (issue #184): the config, DTO and DBOM converters must all
// carry the folder, and an omitted DTO value must never widen an existing
// share to the volume root.
func TestSubfolderRoundTripAcrossConverters(t *testing.T) {
	const folder = "Rodina/photos 2024"
	configShare := config.Share{
		Name:      "PHOTOS",
		Path:      "/mnt/DATA1",
		Subfolder: folder,
	}

	var toDTO ConfigToDtoConverterImpl
	resource, err := toDTO.ShareToSharedResource(configShare, nil)
	require.NoError(t, err)
	require.NotNil(t, resource.Subfolder, "config import always yields an explicit subfolder")
	assert.Equal(t, folder, *resource.Subfolder)
	assert.Equal(t, folder, resource.SubfolderOrRoot())

	var restoredConfig config.Share
	require.NoError(t, toDTO.SharedResourceToShare(resource, &restoredConfig))
	assert.Equal(t, folder, restoredConfig.Subfolder)
	assert.Equal(t, "/mnt/DATA1", restoredConfig.Path, "Path stays the mount point, not the shared folder")

	var toDBOM ConfigToDbomConverterImpl
	var exported dbom.ExportedShare
	require.NoError(t, toDBOM.ShareToExportedShareNoMountPointPath(configShare, &exported, nil))
	assert.Equal(t, folder, exported.Subfolder)

	var configFromDBOM config.Share
	require.NoError(t, toDBOM.ExportedShareToShare(exported, &configFromDBOM))
	assert.Equal(t, folder, configFromDBOM.Subfolder)

	var dtoToDBOM DtoToDbomConverterImpl
	stored := dbom.ExportedShare{Name: "PHOTOS", Subfolder: folder}
	require.NoError(t, dtoToDBOM.SharedResourceToExportedShareNoUsersNoMountPointPath(
		dto.SharedResource{Name: "PHOTOS"}, &stored))
	assert.Equal(t, folder, stored.Subfolder, "an update that omits subfolder keeps the stored folder")

	require.NoError(t, dtoToDBOM.SharedResourceToExportedShareNoUsersNoMountPointPath(
		dto.SharedResource{Name: "PHOTOS", Subfolder: new("")}, &stored))
	assert.Empty(t, stored.Subfolder, "an explicit empty subfolder shares the volume root")
}

// TestSubfolderRoundTripEmptyConfigShare checks that legacy config shares
// (no subfolder) do not gain a folder during import/export.
func TestSubfolderRoundTripEmptyConfigShare(t *testing.T) {
	configShare := config.Share{Name: "DATA1", Path: "/mnt/DATA1"}

	var toDTO ConfigToDtoConverterImpl
	resource, err := toDTO.ShareToSharedResource(configShare, nil)
	require.NoError(t, err)
	require.NotNil(t, resource.Subfolder)
	assert.Empty(t, *resource.Subfolder)

	var toDBOM ConfigToDbomConverterImpl
	var exported dbom.ExportedShare
	require.NoError(t, toDBOM.ShareToExportedShareNoMountPointPath(configShare, &exported, nil))
	assert.Empty(t, exported.Subfolder)
}
