package converter

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
	"time"

	"github.com/dianlight/srat/dbom"
	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/unixsamba"
	gocache "github.com/patrickmn/go-cache"
)

// goverter:converter
// goverter:output:file ./dto_to_dbom_conv_gen.go
// goverter:output:package github.com/dianlight/srat/converter
// goverter:default:update
// goverter:useZeroValueOnPointerInconsistency
// goverter:update:ignoreZeroValueField
// goverter:skipCopySameType
// goverter:extend exportedShareToString
// goverter:extend stringToExportedShare
// goverter:extend durationToSeconds
// goverter:extend secondsToDuration
// goverter:extend secretToString
// goverter:extend stringToSecret
// goverter:ignoreUnexported
// goverter:enum:unknown @error
type DtoToDbomConverter interface {

	// goverter:ignore CreatedAt UpdatedAt DeletedAt
	// goverter:map HDIdleDeviceSupport.DevicePath DevicePath
	HDIdleDeviceDTOToHDIdleDevice(source dto.HDIdleDevice) (dbom.HDIdleDevice, error)

	// goverter:map .  HDIdleDeviceSupport
	HDIdleDeviceToHDIdleDeviceDTO(source dbom.HDIdleDevice) (dto.HDIdleDevice, error)

	// goverter:ignore CreatedAt UpdatedAt DeletedAt OAuthState
	RcloneLinkDTOToRcloneLink(source dto.RcloneLink) (dbom.RcloneLink, error)

	RcloneLinkToRcloneLinkDTO(source dbom.RcloneLink) (dto.RcloneLink, error)

	// goverter:ignore SupportsSCSI SupportsATA RecommendedCommand ErrorMessage
	// goverter:map Supported | trueConst
	HDIdleDeviceToHDIdleDeviceSupportDTO(source dbom.HDIdleDevice) (dto.HDIdleDeviceSupport, error)

	// goverter:ignore CreatedAt UpdatedAt DeletedAt ForceUser ForceGroup
	// goverter:map MountPointData.Path MountPointDataPath
	// goverter:map MountPointData.Root MountPointDataRoot
	sharedResourceToExportedShare(source dto.SharedResource) (dbom.ExportedShare, error)

	// goverter:ignore Status
	// goverter:map ForceUser _
	// goverter:map ForceGroup _
	ExportedShareToSharedResource(source dbom.ExportedShare) (dto.SharedResource, error)

	// goverter:map Path IsMounted | github.com/dianlight/srat/internal/osutil:IsMounted
	// goverter:map Path IsInvalid | isPathDirNotExists
	// goverter:ignore Partition
	// goverter:map Data CustomFlags
	// goverter:ignore InvalidError Warnings RefreshVersion IsHAMounted
	// goverter:map Path IsWriteSupported | isWriteSupported
	// goverter:map FSType TimeMachineSupport | TimeMachineSupportFromFS
	// goverter:map Path DiskLabel | DiskLabelFromPath
	// goverter:map Path DiskSerial | DiskSerialFromPath
	// goverter:map Path DiskSize | DiskSizeFromPath
	// goverter:map ExportedShare Share
	mountPointPathToMountPointData(source dbom.MountPointPath) (dto.MountPointData, error)
	MountPointPathsToMountPointDatas(source []dbom.MountPointPath) ([]*dto.MountPointData, error)

	// goverter:ignore CreatedAt UpdatedAt DeletedAt
	// goverter:map Path DeviceId | mountPathToDeviceId
	// goverter:map CustomFlags Data
	// goverter:map Share ExportedShare
	mountPointDataToMountPointPath(source dto.MountPointData) (dbom.MountPointPath, error)

	// goverter:ignore Description ValueDescription ValueValidationRegex
	mountDataFlagToMountFlag(source dbom.MounDataFlag) (dest dto.MountFlag, err error)

	MountFlagsToMountDataFlags(source []dto.MountFlag) (dest dbom.MounDataFlags)

	// goverter:ignore CreatedAt UpdatedAt DeletedAt
	userToSambaUser(source dto.User) (dbom.SambaUser, error)

	// g.overter:update target
	// g.overter:useUnderlyingTypeMethods
	// g.overter:ignore MountPointData Status
	// g.overter:useZeroValueOnPointerInconsistency
	// ExportedShareToSharedResourceNoMountPointData(source dbom.ExportedShare, target *dto.SharedResource) error

	// goverter:useUnderlyingTypeMethods
	// goverter:useZeroValueOnPointerInconsistency
	ExportedSharesToSharedResources(source *[]dbom.ExportedShare) (target *[]dto.SharedResource, err error)

	// goverter:useUnderlyingTypeMethods
	// goverter:useZeroValueOnPointerInconsistency
	SharedResourcesToExportedShares(source *[]dto.SharedResource) (target *[]dbom.ExportedShare, err error)

	// goverter:update target
	// goverter:useZeroValueOnPointerInconsistency
	// goverter:ignore CreatedAt UpdatedAt DeletedAt
	// goverter:ignore Users RoUsers MountPointData ForceUser ForceGroup
	// goverter:map MountPointData.Path MountPointDataPath
	// goverter:map MountPointData.Root MountPointDataRoot
	// goverter:useUnderlyingTypeMethods
	SharedResourceToExportedShareNoUsersNoMountPointPath(source dto.SharedResource, target *dbom.ExportedShare) error

	// goverter:update target
	// goverter:useZeroValueOnPointerInconsistency
	// goverter:ignore CreatedAt UpdatedAt DeletedAt
	// goverter:map Flags Flags
	// goverter:map CustomFlags Data
	// goverter:map Share ExportedShare
	// goverter:useUnderlyingTypeMethods
	MountPointDataToMountPointPath(source dto.MountPointData, target *dbom.MountPointPath) error

	// goverter:update target
	// goverter:useZeroValueOnPointerInconsistency
	// goverter:useUnderlyingTypeMethods
	// goverter:ignore InvalidError Warnings RefreshVersion IsHAMounted
	// goverter:map Flags Flags
	// goverter:map Data CustomFlags
	// goverter:map Path IsInvalid | isPathDirNotExists
	// goverter:map Path IsMounted | github.com/dianlight/srat/internal/osutil:IsMounted
	// goverter:map Path IsWriteSupported | isWriteSupported
	// goverter:map FSType TimeMachineSupport | TimeMachineSupportFromFS
	// goverter:map Path DiskLabel | DiskLabelFromPath
	// goverter:map Path DiskSerial | DiskSerialFromPath
	// goverter:map Path DiskSize | DiskSizeFromPath
	// goverter:map DeviceId Partition | partitionFromDeviceId
	// goverter:map ExportedShare Share
	// goverter:context disks
	MountPointPathToMountPointData(source dbom.MountPointPath, target *dto.MountPointData, disks []*dto.Disk) error

	// goverter:update target
	// goverter:ignore _
	// goverter:update:ignoreZeroValueField:basic no
	// goverter:map . IsValid | checkUserValid
	//SambaUserToUser(source dbom.SambaUser, target *dto.User) error

	// goverter:ignore _ HasDefaultPassword
	// goverter:update:ignoreZeroValueField:basic no
	// goverter:map . IsValid | checkUserValidStored
	SambaUserToUser(source dbom.SambaUser) (target dto.User, err error)

	// goverter:useUnderlyingTypeMethods yes
	SambaUsersToUsers(source []dbom.SambaUser) (target []dto.User, err error)

	// goverter:update target
	// goverter:ignore CreatedAt UpdatedAt DeletedAt
	// goverter:ignoreMissing
	UserToSambaUser(source dto.User, target *dbom.SambaUser) error

	UsersToSambaUsers(source []dto.User) (target []dbom.SambaUser, err error)
}

func exportedShareToString(source dbom.ExportedShare) string {
	return source.Name
}

func stringToExportedShare(source string) dbom.ExportedShare {
	return dbom.ExportedShare{
		Name: source,
	}
}

// durationToSeconds converts time.Duration (nanoseconds) to int seconds
func durationToSeconds(d time.Duration) int {
	return int(d / time.Second)
}

// secondsToDuration converts int seconds to time.Duration
func secondsToDuration(seconds int) time.Duration {
	return time.Duration(seconds) * time.Second
}

// goverter:context disks
func partitionFromDeviceId(source string, disks []*dto.Disk) *dto.Partition {
	for _, d := range disks {
		if d.Partitions != nil {
			for _, p := range *d.Partitions {
				if (p.Id != nil && *p.Id == source) || (p.DevicePath != nil && *p.DevicePath == source) {
					return &p
				}
			}
		}
	}
	return nil
}

func checkUserValid(dbUser dbom.SambaUser) bool {
	// A user is considered valid if it has a valid username and password
	if dbUser.Username == "" || dbUser.Password == "" {
		return false
	}
	key := userValidityKey(dbUser.Username, dbUser.Password)
	if cached, ok := userValidityCache.Get(key); ok {
		if valid, castOk := cached.(bool); castOk {
			return valid
		}
		userValidityCache.Delete(key)
	}
	err := unixsamba.CheckSambaUser(context.Background(), dbUser.Username, dbUser.Password)
	if err != nil {
		slog.Warn("Failed to validate user with unixsamba", "username", dbUser.Username, "error", err)
	}
	valid := err == nil
	userValidityCache.SetDefault(key, valid)
	return valid
}

// userValidityCacheTTL bounds how long a Samba credential check result is
// reused. ListShares converts every user of every share, so without this the
// same account (e.g. admin on every share) pays for two pdbedit spawns per
// share. A short TTL keeps the IsValid flag fresh while collapsing the
// per-request N×M verification storm (and broadcaster ListShares bursts)
// into one probe per unique credential set.
var userValidityCacheTTL = 10 * time.Second

var userValidityCache = gocache.New(userValidityCacheTTL, 30*time.Second)

// userValidityHMACKey is a per-process random key for the credential-check
// cache index. A fresh key per restart keeps cache entries unusable across
// restarts and after heap dumps, without persisting any secret.
var userValidityHMACKey = newUserValidityHMACKey()

func newUserValidityHMACKey() []byte {
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		slog.Error("Failed to generate credential cache HMAC key", "error", err)
		panic("credential cache HMAC key generation failed")
	}
	return key
}

// userValidityKey authenticates the credential pair so plaintext passwords
// never sit in the cache as map keys. This is a short-lived (10s) cache
// index, not credential storage or verification, so a password-KDF
// (bcrypt/Argon2/PBKDF2) is intentionally not used: HMAC-SHA256 with a
// per-process random key is fast enough for the ListShares N×M probe storm
// while remaining unforgeable without the in-memory key.
func userValidityKey(username, password string) string {
	mac := hmac.New(sha256.New, userValidityHMACKey)
	_, _ = mac.Write([]byte(username))
	_, _ = mac.Write([]byte{0})
	_, _ = mac.Write([]byte(password))
	return hex.EncodeToString(mac.Sum(nil))
}

// checkUserValidStored maps the persisted IsValid flag into the DTO pointer
// (issue #904). An explicit admin-disable (false) overrides the computed
// validity; otherwise the computed validity (samba credentials) is reported.
func checkUserValidStored(dbUser dbom.SambaUser) *bool {
	v := checkUserValid(dbUser)
	if dbUser.IsValid != nil && !*dbUser.IsValid {
		return dbUser.IsValid
	}
	return &v
}
