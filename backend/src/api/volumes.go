package api

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/service"
	"github.com/dianlight/tlog"
)

type VolumeHandler struct {
	apiContext   *dto.ContextState
	vservice     service.VolumeServiceInterface
	shareService service.ShareServiceInterface
}

func NewVolumeHandler(
	vservice service.VolumeServiceInterface,
	shareService service.ShareServiceInterface,
	apiContext *dto.ContextState,
) *VolumeHandler {
	p := new(VolumeHandler)
	p.vservice = vservice
	p.shareService = shareService
	p.apiContext = apiContext
	return p
}

// RegisterVolumeHandlers registers the HTTP handlers for volume-related operations.
// It sets up the following routes:
// - GET /volumes: Lists all volumes.
// - POST /volume/{id}/mount: Mounts a volume with the specified ID.
// - DELETE /volume/{id}/mount: Unmounts a volume with the specified ID.
//
// Parameters:
// - api: The huma.API instance to register the handlers with.
func (self *VolumeHandler) RegisterVolumeHandlers(api huma.API) {
	huma.Get(api, "/volumes", self.ListVolumes, huma.OperationTags("volume"))
	huma.Post(api, "/volume/mount", self.MountVolume, huma.OperationTags("volume"))
	huma.Delete(api, "/volume", self.UmountVolume, huma.OperationTags("volume"))
	huma.Patch(api, "/volume/settings", self.PatchMountPointSettings, huma.OperationTags("volume"))
}

func (self *VolumeHandler) ListVolumes(ctx context.Context, input *struct{}) (*struct{ Body []*dto.Disk }, error) {
	volumes, errE := self.vservice.GetVolumesData()
	if errE != nil {
		tlog.ErrorContext(ctx, "Failed to list volumes", "error", errE)
		return nil, huma.Error500InternalServerError("Failed to retrieve volume data", errE)
	}
	return &struct{ Body []*dto.Disk }{Body: volumes}, nil
}

func (self *VolumeHandler) MountVolume(ctx context.Context, input *struct {
	Body dto.MountPointData `required:"true"`
}) (*struct{ Body dto.MountPointData }, error) {

	if self.apiContext.ReadOnlyMode {
		return nil, huma.Error403Forbidden("Cannot mount volumes in read-only mode")
	}

	mount_data := input.Body

	if mount_data.Root == "" || (mount_data.Path == "" && mount_data.HAMountBackend == nil) {
		return nil, huma.Error409Conflict("Inconsistent MountPath provided in the request")
	}

	errE := self.vservice.MountVolume(&mount_data)
	if errE != nil {
		if errors.Is(errE, dto.ErrorUnknownFilesystem) || errors.Is(errE, dto.ErrorUnsupportedFilesystem) {
			// Expected, device-dependent condition (SRAT-BACKEND-1E): warn, not
			// error, so Sentry does not record it as an unexpected backend error.
			tlog.WarnContext(ctx, "Mount failed: filesystem type unknown or unsupported", "mount_path", mount_data.Path, "error", errE)
			return nil, huma.Error422UnprocessableEntity(dto.UnknownFilesystemMountHint, errE)
		}
		if errors.Is(errE, dto.ErrorMountFail) {
			tlog.ErrorContext(ctx, "Failed to mount volume", "mount_path", mount_data.Path, "error", errE)
			if errE.Details() != nil {
				var errMessage strings.Builder
				for key, value := range errE.Details() {
					errMessage.WriteString(fmt.Sprintf("%s: %v\n", key, value))
				}
				return nil, huma.Error422UnprocessableEntity(errMessage.String(), errE)
			} else {
				return nil, huma.Error422UnprocessableEntity("Failed to mount volume", errE)
			}
		} else if errors.Is(errE, dto.ErrorDeviceNotFound) {
			return nil, huma.Error404NotFound("Device Not Found", errE)
		} else if errors.Is(errE, dto.ErrorInvalidParameter) {
			if errE.Details() != nil {
				var errMessage strings.Builder
				for key, value := range errE.Details() {
					errMessage.WriteString(fmt.Sprintf("%s: %v\n", key, value))
				}
				return nil, huma.Error406NotAcceptable(errMessage.String(), errE)
			}
			return nil, huma.Error406NotAcceptable("Invalid Parameter", errE)
		} else if errors.Is(errE, dto.ErrorOperationNotPermittedInProtectedMode) {
			return nil, huma.Error403Forbidden("Operation not permitted in protected mode", errE)
		} else if errors.Is(errE, dto.ErrorHAManagedVolume) {
			return nil, huma.Error409Conflict("Volume is managed by Home Assistant; manage it in Settings > System > Storage", errE)
		} else if errors.Is(errE, dto.ErrorAlreadyMounted) {
			return nil, huma.Error409Conflict("Volume is already mounted", errE)
		} else {
			return nil, huma.Error500InternalServerError("Unknown Error", errE)
		}
	}

	return &struct{ Body dto.MountPointData }{Body: mount_data}, nil
}

func (self *VolumeHandler) UmountVolume(ctx context.Context, input *struct {
	MountPath string `query:"mount_path"`
	Force     bool   `query:"force" default:"false" doc:"Force umount operation"`
	// Lazy          bool   `query:"lazy" default:"false" doc:"Lazy umount operation"`
}) (*struct{}, error) {

	if self.apiContext.ReadOnlyMode {
		return nil, huma.Error403Forbidden("Cannot unmount volumes in read-only mode")
	}

	/*
		mountPath, err := self.vservice.PathHashToPath(input.MountPathHash)
		if err != nil {
			return nil, huma.Error404NotFound("No mount point found for the provided mount pathhash", nil)
		}
	*/

	/*
		// Disable all share services for this mount point
		_, errE := self.shareService.SetShareFromPathEnabled(mountPath, false)
		if errE != nil && !errors.Is(errE, dto.ErrorShareNotFound) {
			return nil, huma.Error500InternalServerError("Failed to disable share for mount point", errE)
		}
	*/
	err := self.vservice.UnmountVolume(input.MountPath, input.Force)
	if err != nil {
		if errors.Is(err, dto.ErrorOperationNotPermittedInProtectedMode) {
			return nil, huma.Error403Forbidden("Operation not permitted in protected mode", err)
		}
		if errors.Is(err, dto.ErrorHAManagedVolume) {
			return nil, huma.Error409Conflict("Volume is managed by Home Assistant; unmount it in Settings > System > Storage", err)
		}
		// #1808: busy unmount is an expected user condition -> 409 with an
		// actionable message instead of a generic 406.
		if errors.Is(err, dto.ErrorUnmountBusy) {
			return nil, huma.Error409Conflict(dto.UnmountBusyHint, err)
		}
		return nil, huma.Error406NotAcceptable(fmt.Sprintf("%#v", err.Details()["Detail"]), err)
	}

	return nil, nil
}

type PatchMountPointData struct {
	_ struct{} `json:"-" additionalProperties:"true"`
	dto.MountPointData
	Share *dto.SharedResource `json:"-" read-only:"true"` // Shares that are mounted on this mount point.
}

// PatchMountPointSettings handles PATCH requests to partially update the configuration of an existing mount point.
func (self *VolumeHandler) PatchMountPointSettings(ctx context.Context, input *struct {
	Body PatchMountPointData `required:"true"`
}) (*struct{ Body dto.MountPointData }, error) {
	if self.apiContext.ReadOnlyMode {
		return nil, huma.Error403Forbidden("Cannot update volume settings in read-only mode")
	}

	/*
		mountPath, errE := self.vservice.PathHashToPath(input.MountPathHash)
		if errE != nil {
			return nil, huma.Error404NotFound("No mount point found for the provided mount pathhash", nil)
		}
	*/

	updatedDto, serviceErr := self.vservice.PatchMountPointSettings(input.Body.Root, input.Body.Path, input.Body.MountPointData)
	if serviceErr != nil {
		if errors.Is(serviceErr, dto.ErrorNotFound) {
			return nil, huma.Error404NotFound(serviceErr.Error())
		}
		// Error is already logged by the service layer
		return nil, huma.Error500InternalServerError("Failed to patch mount configuration", serviceErr)
	}

	return &struct{ Body dto.MountPointData }{Body: *updatedDto}, nil
}
