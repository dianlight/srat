package api_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2/humatest"
	"github.com/dianlight/srat/api"
	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/service"
	"github.com/ovechkin-dm/mockio/v2/matchers"
	"github.com/ovechkin-dm/mockio/v2/mock"
	"gitlab.com/tozd/go/errors"
)

// These tests extend VolumeHandlerSuite (declared in volumes_test.go) and reuse its fx setup.

func (suite *VolumeHandlerSuite) TestMountVolumeSuccess() {
	path := "/mnt/testvol"
	root := "/"
	mount := dto.MountPointData{Path: path, Root: root, Type: "HOST"}
	//mount.PathHash = xhashes.SHA1(mount.Path)

	mock.When(suite.mockVolumeSvc.MountVolume(mock.Any[*dto.MountPointData]())).ThenReturn(nil)

	_, apiInst := humatest.New(suite.T())
	suite.handler.RegisterVolumeHandlers(apiInst)

	resp := apiInst.Post("/volume/mount", mount)
	suite.Require().Equal(http.StatusOK, resp.Code)

	var out dto.MountPointData
	suite.NoError(json.Unmarshal(resp.Body.Bytes(), &out))
	suite.Equal(path, out.Path)

	_ = mock.Verify(suite.mockVolumeSvc, matchers.Times(1)).MountVolume(mock.Any[*dto.MountPointData]())

}

func (suite *VolumeHandlerSuite) TestUmountVolumeSuccess() {
	mountPath := "/mnt/testvol"

	//mock.When(suite.mockVolumeSvc.PathHashToPath(mock.Any[string]())).ThenReturn(mountPath, nil)
	mock.When(suite.mockShareSvc.SetShareFromPathEnabled(mock.Any[string](), mock.Any[bool]())).ThenReturn(nil, nil)
	mock.When(suite.mockVolumeSvc.UnmountVolume(mock.Any[string](), mock.Any[bool]())).ThenReturn(nil)

	_, apiInst := humatest.New(suite.T())
	suite.handler.RegisterVolumeHandlers(apiInst)

	resp := apiInst.Delete(fmt.Sprintf("/volume?mount_path=%s", mountPath))
	suite.Require().Equal(http.StatusNoContent, resp.Code)

	//mock.Verify(suite.mockVolumeSvc, matchers.Times(1)).PathHashToPath(mock.Any[string]())
	//mock.Verify(suite.mockShareSvc, matchers.Times(1)).SetShareFromPathEnabled(mock.Any[string](), mock.Any[bool]())
	_ = mock.Verify(suite.mockVolumeSvc, matchers.Times(1)).UnmountVolume(mock.Any[string](), mock.Any[bool]())
}

// TestUmountVolumeBusyReturns409 verifies a busy unmount (#1808) is answered
// with 409 and the actionable hint instead of a generic 406.
func (suite *VolumeHandlerSuite) TestUmountVolumeBusyReturns409() {
	ctrl := mock.NewMockController(suite.T())
	vmock := mock.Mock[service.VolumeServiceInterface](ctrl)
	mock.When(vmock.UnmountVolume(mock.Any[string](), mock.Any[bool]())).
		ThenReturn(errors.WithDetails(dto.ErrorUnmountBusy, "Detail", dto.UnmountBusyHint))

	h := api.NewVolumeHandler(vmock, suite.mockShareSvc, &dto.ContextState{})
	_, apiInst := humatest.New(suite.T())
	h.RegisterVolumeHandlers(apiInst)

	resp := apiInst.Delete("/volume?mount_path=/mnt/HOME")
	suite.Require().Equal(http.StatusConflict, resp.Code, "body: %s", resp.Body.String())
	suite.Contains(resp.Body.String(), dto.UnmountBusyHint)
}

// TestUmountVolumeGenericFailureReturns406 keeps the non-busy failure
// contract unchanged: generic unmount errors stay 406 with the detail.
func (suite *VolumeHandlerSuite) TestUmountVolumeGenericFailureReturns406() {
	ctrl := mock.NewMockController(suite.T())
	vmock := mock.Mock[service.VolumeServiceInterface](ctrl)
	mock.When(vmock.UnmountVolume(mock.Any[string](), mock.Any[bool]())).
		ThenReturn(errors.WithDetails(dto.ErrorUnmountFail, "Detail", "boom"))

	h := api.NewVolumeHandler(vmock, suite.mockShareSvc, &dto.ContextState{})
	_, apiInst := humatest.New(suite.T())
	h.RegisterVolumeHandlers(apiInst)

	resp := apiInst.Delete("/volume?mount_path=/mnt/HOME")
	suite.Require().Equal(http.StatusNotAcceptable, resp.Code, "body: %s", resp.Body.String())
	suite.Contains(resp.Body.String(), "boom")
}

/*
func (suite *VolumeHandlerSuite) TestEjectDiskSuccess() {
	mock.When(suite.mockVolumeSvc.EjectDisk(mock.Any[string]())).ThenReturn(nil)

	_, apiInst := humatest.New(suite.T())
	suite.handler.RegisterVolumeHandlers(apiInst)

	resp := apiInst.Post("/volume/disk/sda/eject", struct{}{})
	suite.Require().Equal(http.StatusNoContent, resp.Code)
	mock.Verify(suite.mockVolumeSvc, matchers.Times(1)).EjectDisk(mock.Any[string]())
}
*/

func (suite *VolumeHandlerSuite) TestPatchVolumeSettingsSuccess() {
	mountPath := "/mnt/testvol"
	root := "/"
	inputDto := dto.MountPointData{Path: mountPath, Root: root, Type: "HOST"}

	updated := inputDto
	//mock.When(suite.mockVolumeSvc.PathHashToPath(mock.Any[string]())).ThenReturn(mountPath, nil)
	mock.When(suite.mockVolumeSvc.PatchMountPointSettings(mock.Any[string](), mock.Any[string](), mock.Any[dto.MountPointData]())).ThenReturn(&updated, nil)

	_, apiInst := humatest.New(suite.T())
	suite.handler.RegisterVolumeHandlers(apiInst)

	resp := apiInst.Patch("/volume/settings", inputDto)
	suite.Require().Equal(http.StatusOK, resp.Code)

	var out dto.MountPointData
	suite.NoError(json.Unmarshal(resp.Body.Bytes(), &out))
	suite.Equal(mountPath, out.Path)

	//mock.Verify(suite.mockVolumeSvc, matchers.Times(1)).PathHashToPath(mock.Any[string]())
	_, _ = mock.Verify(suite.mockVolumeSvc, matchers.Times(1)).PatchMountPointSettings(mock.Any[string](), mock.Any[string](), mock.Any[dto.MountPointData]())
}

func (suite *VolumeHandlerSuite) TestMountVolumeErrorBranches() {
	path := "/mnt/testvol"
	root := "/"
	mount := dto.MountPointData{Root: root, Path: path, Type: "HOST"}
	//mount.PathHash = xhashes.SHA1(mount.Path)
	ctrl := mock.NewMockController(suite.T())

	// Mount fail with details -> 422
	vmock1 := mock.Mock[service.VolumeServiceInterface](ctrl)
	mockErr := errors.WithDetails(dto.ErrorMountFail, "Detail", "failure")
	mock.When(vmock1.MountVolume(mock.Any[*dto.MountPointData]())).ThenReturn(mockErr)
	h1 := api.NewVolumeHandler(vmock1, suite.mockShareSvc, &dto.ContextState{})
	_, apiInst1 := humatest.New(suite.T())
	h1.RegisterVolumeHandlers(apiInst1)
	resp := apiInst1.Post("/volume/mount", mount)
	suite.Require().Equal(http.StatusUnprocessableEntity, resp.Code)

	// Device not found -> 404
	vmock2 := mock.Mock[service.VolumeServiceInterface](ctrl)
	mock.When(vmock2.MountVolume(mock.Any[*dto.MountPointData]())).ThenReturn(errors.WithStack(dto.ErrorDeviceNotFound))
	h2 := api.NewVolumeHandler(vmock2, suite.mockShareSvc, &dto.ContextState{})
	_, apiInst2 := humatest.New(suite.T())
	h2.RegisterVolumeHandlers(apiInst2)
	resp2 := apiInst2.Post("/volume/mount", mount)
	suite.Require().Equal(http.StatusNotFound, resp2.Code)

	// Invalid parameter -> 406
	vmock3 := mock.Mock[service.VolumeServiceInterface](ctrl)
	mock.When(vmock3.MountVolume(mock.Any[*dto.MountPointData]())).ThenReturn(errors.WithStack(dto.ErrorInvalidParameter))
	h3 := api.NewVolumeHandler(vmock3, suite.mockShareSvc, &dto.ContextState{})
	_, apiInst3 := humatest.New(suite.T())
	h3.RegisterVolumeHandlers(apiInst3)
	resp3 := apiInst3.Post("/volume/mount", mount)
	suite.Require().Equal(http.StatusNotAcceptable, resp3.Code)

	// Unknown error -> 500
	vmock4 := mock.Mock[service.VolumeServiceInterface](ctrl)
	mock.When(vmock4.MountVolume(mock.Any[*dto.MountPointData]())).ThenReturn(errors.New("boom"))
	h4 := api.NewVolumeHandler(vmock4, suite.mockShareSvc, &dto.ContextState{})
	_, apiInst4 := humatest.New(suite.T())
	h4.RegisterVolumeHandlers(apiInst4)
	resp4 := apiInst4.Post("/volume/mount", mount)
	suite.Require().Equal(http.StatusInternalServerError, resp4.Code)

	// Already mounted -> 409 without a Sentry error
	vmock5 := mock.Mock[service.VolumeServiceInterface](ctrl)
	mock.When(vmock5.MountVolume(mock.Any[*dto.MountPointData]())).ThenReturn(errors.WithStack(dto.ErrorAlreadyMounted))
	h5 := api.NewVolumeHandler(vmock5, suite.mockShareSvc, &dto.ContextState{})
	_, apiInst5 := humatest.New(suite.T())
	h5.RegisterVolumeHandlers(apiInst5)
	resp5 := apiInst5.Post("/volume/mount", mount)
	suite.Require().Equal(http.StatusConflict, resp5.Code)

	// Unknown/unsupported filesystem -> 422 with actionable hint, warn-level only
	vmock6 := mock.Mock[service.VolumeServiceInterface](ctrl)
	mock.When(vmock6.MountVolume(mock.Any[*dto.MountPointData]())).ThenReturn(errors.WithDetails(dto.ErrorUnknownFilesystem,
		"Device", "/dev/sdz1",
		"Path", path,
		"Message", dto.UnknownFilesystemMountHint,
	))
	h6 := api.NewVolumeHandler(vmock6, suite.mockShareSvc, &dto.ContextState{})
	_, apiInst6 := humatest.New(suite.T())
	h6.RegisterVolumeHandlers(apiInst6)
	resp6 := apiInst6.Post("/volume/mount", mount)
	suite.Require().Equal(http.StatusUnprocessableEntity, resp6.Code)
	suite.Contains(resp6.Body.String(), dto.UnknownFilesystemMountHint)
}

// TestMountVolumeInvalidPathExposesSuggestedPath verifies that a mount path
// rejected for invalid characters (#1091) surfaces the SuggestedPath hint in
// the 406 response body so UI clients can offer one-click retry.
func (suite *VolumeHandlerSuite) TestMountVolumeInvalidPathExposesSuggestedPath() {
	ctrl := mock.NewMockController(suite.T())

	invalidErr := errors.WithDetails(dto.ErrorInvalidParameter,
		"DeviceId", "pippo",
		"Path", "/mnt/usb-General_USB_Flash_Disk_0111607137301461-0:0-part1",
		"Message", "path contains invalid characters",
		"SuggestedPath", "/mnt/usb-General_USB_Flash_Disk_0111607137301461-0_0-part1",
	)
	vmock := mock.Mock[service.VolumeServiceInterface](ctrl)
	mock.When(vmock.MountVolume(mock.Any[*dto.MountPointData]())).ThenReturn(invalidErr)
	h := api.NewVolumeHandler(vmock, suite.mockShareSvc, &dto.ContextState{})
	_, apiInst := humatest.New(suite.T())
	h.RegisterVolumeHandlers(apiInst)
	resp := apiInst.Post("/volume/mount", dto.MountPointData{
		Path: "/mnt/usb-General_USB_Flash_Disk_0111607137301461-0:0-part1",
		Root: "/",
		Type: "HOST",
	})
	suite.Require().Equal(http.StatusNotAcceptable, resp.Code)
	suite.Contains(resp.Body.String(), "SuggestedPath")
	suite.Contains(resp.Body.String(), "/mnt/usb-General_USB_Flash_Disk_0111607137301461-0_0-part1")
}

// TestMutatingEndpoints_ForbiddenInReadOnlyMode verifies that all three mutating
// volume endpoints (mount, umount, patch) reject requests with 403 when the
// handler runs in ReadOnlyMode, without touching the service layer.
func (suite *VolumeHandlerSuite) TestMutatingEndpoints_ForbiddenInReadOnlyMode() {
	readOnlyHandler := api.NewVolumeHandler(
		suite.mockVolumeSvc,
		suite.mockShareSvc,
		&dto.ContextState{ReadOnlyMode: true},
	)

	_, apiInst := humatest.New(suite.T())
	readOnlyHandler.RegisterVolumeHandlers(apiInst)

	mountBody := dto.MountPointData{Path: "/mnt/testvol", Root: "/", Type: "HOST"}

	testCases := []struct {
		name    string
		perform func() *httptest.ResponseRecorder
	}{
		{
			name: "mount volume",
			perform: func() *httptest.ResponseRecorder {
				return apiInst.Post("/volume/mount", mountBody)
			},
		},
		{
			name: "umount volume",
			perform: func() *httptest.ResponseRecorder {
				return apiInst.Delete("/volume?mount_path=/mnt/testvol")
			},
		},
		{
			name: "patch mount settings",
			perform: func() *httptest.ResponseRecorder {
				return apiInst.Patch("/volume/settings", mountBody)
			},
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			resp := tc.perform()
			suite.Require().Equal(http.StatusForbidden, resp.Code, "body: %s", resp.Body.String())
		})
	}

	_ = mock.Verify(suite.mockVolumeSvc, matchers.Times(0)).MountVolume(mock.Any[*dto.MountPointData]())
	_ = mock.Verify(suite.mockVolumeSvc, matchers.Times(0)).UnmountVolume(mock.Any[string](), mock.Any[bool]())
	_, _ = mock.Verify(suite.mockVolumeSvc, matchers.Times(0)).PatchMountPointSettings(mock.Any[string](), mock.Any[string](), mock.Any[dto.MountPointData]())
}

// TestMutatingEndpoints_ForbiddenInProtectedMode verifies that the mount and
// umount endpoints map the service-level ProtectedMode error to HTTP 403.
func (suite *VolumeHandlerSuite) TestMutatingEndpoints_ForbiddenInProtectedMode() {
	ctrl := mock.NewMockController(suite.T())

	protectedErr := errors.WithDetails(dto.ErrorOperationNotPermittedInProtectedMode,
		"Operation", "MountVolume",
		"Detail", "Mount operation is not permitted when ProtectedMode is enabled.",
	)

	vmock := mock.Mock[service.VolumeServiceInterface](ctrl)
	mock.When(vmock.MountVolume(mock.Any[*dto.MountPointData]())).ThenReturn(protectedErr)
	mock.When(vmock.UnmountVolume(mock.Any[string](), mock.Any[bool]())).ThenReturn(protectedErr)

	h := api.NewVolumeHandler(vmock, suite.mockShareSvc, &dto.ContextState{})
	_, apiInst := humatest.New(suite.T())
	h.RegisterVolumeHandlers(apiInst)

	mountBody := dto.MountPointData{Path: "/mnt/testvol", Root: "/", Type: "HOST"}

	testCases := []struct {
		name    string
		perform func() *httptest.ResponseRecorder
	}{
		{
			name: "mount volume",
			perform: func() *httptest.ResponseRecorder {
				return apiInst.Post("/volume/mount", mountBody)
			},
		},
		{
			name: "umount volume",
			perform: func() *httptest.ResponseRecorder {
				return apiInst.Delete("/volume?mount_path=/mnt/testvol")
			},
		},
	}

	for _, tc := range testCases {
		suite.T().Run(tc.name, func(t *testing.T) {
			resp := tc.perform()
			suite.Require().Equal(http.StatusForbidden, resp.Code, "body: %s", resp.Body.String())
		})
	}
}
