package dto

import (
	"github.com/danielgtaylor/huma/v2"
	"gitlab.com/tozd/go/errors"
)

type ErrorDataModel huma.ErrorModel

var ErrorNotFound = errors.Base("Not Found")
var ErrorMountFail = errors.Base("Mount Fail")
var ErrorUnmountFail = errors.Base("Umount Fail")
var ErrorUnmountBusy = errors.Base("Umount Busy")

// UnmountBusyHint is the actionable user-facing message returned when a
// volume cannot be unmounted because it is still in use (EBUSY, #1808).
const UnmountBusyHint = "Volume is in use: close open files or shares and retry, or use Force Unmount"

var ErrorDeviceNotFound = errors.Base("Device not found")
var ErrorDeviceAccess = errors.Base("Device access error")
var ErrorUnknownFilesystem = errors.Base("Unknown filesystem type")

// UnknownFilesystemMountHint is the actionable user-facing message returned
// when a partition's filesystem cannot be identified or is not supported.
const UnknownFilesystemMountHint = "Filesystem type could not be determined or is not supported; choose a supported filesystem or format the partition"

var ErrorInvalidParameter = errors.Base("Invalid parameter")
var ErrorDatabaseError = errors.Base("Database error")
var ErrorShareNotFound = errors.Base("Share not found")
var ErrorProblemNotFound = errors.Base("Problem not found")
var ErrorShareAlreadyExists = errors.Base("Share already exists")
var ErrorShareValidation = errors.Base("Invalid share configuration")
var ErrorShareFolderInUse = errors.Base("Another share already exposes this folder")
var ErrorAlreadyMounted = errors.Base("Already mounted")
var ErrorUserAlreadyExists = errors.Base("User already exists")
var ErrorUserNotFound = errors.Base("User not found")
var ErrorPasswordRequired = errors.Base("Password is required")
var ErrorNoUpdateAvailable = errors.Base("No update available for the specified channel and architecture")
var ErrorSMARTNotSupported = errors.Base("SMART not supported for this device")
var ErrorHDIdleNotSupported = errors.Base("HD Idle not supported for this device")
var ErrorOperationNotPermittedInProtectedMode = errors.Base("Operation not permitted in Protected mode")
var ErrorHAManagedVolume = errors.Base("Operation not permitted on a Home Assistant managed volume")
var ErrorInvalidStateForOperation = errors.Base("Invalid state for operation")
var ErrorSMARTOperationFailed = errors.Base("SMART operation failed")
var ErrorSMARTTestInProgress = errors.Base("SMART test already in progress")
var ErrorConflict = errors.Base("Operation conflict")
var ErrorUnsupportedFilesystem = errors.Base("Unsupported filesystem type")
var ErrorOperationNotPermitted = errors.Base("Operation not permitted")
var ErrorLabModeRequired = errors.Base("Lab Mode is required for this operation")
var ErrorHDIdleNonRotational = errors.Base("HD Idle target is not a rotational disk; force_enabled is required")
