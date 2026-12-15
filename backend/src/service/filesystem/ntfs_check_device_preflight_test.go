package filesystem

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/dianlight/srat/dto"
	"github.com/stretchr/testify/suite"
)

// NtfsCheckDevicePreflightTestSuite covers the device-existence handling of
// NtfsAdapter.Check: a vanished device node must be classified as an expected
// unavailability, while a genuine ntfsfix failure on an existing device must
// stay an error.
type NtfsCheckDevicePreflightTestSuite struct {
	suite.Suite
	ctx      context.Context
	adapter  *NtfsAdapter
	executor *testFilesystemCommandExecutor
	started  []string
}

func TestNtfsCheckDevicePreflightTestSuite(t *testing.T) {
	suite.Run(t, new(NtfsCheckDevicePreflightTestSuite))
}

func (suite *NtfsCheckDevicePreflightTestSuite) SetupTest() {
	suite.ctx = context.Background()
	suite.adapter = NewNtfsAdapter().(*NtfsAdapter)
	suite.started = nil

	suite.executor = &testFilesystemCommandExecutor{
		lookPath: func(command string) (string, error) { return "/usr/bin/" + command, nil },
		start: func(_ context.Context, _, _, command string, _ ...string) (string, error) {
			suite.started = append(suite.started, command)
			return "exec-preflight", nil
		},
		getSnapshot: func(string) (dto.CommandExecutionSnapshot, bool) {
			return dto.CommandExecutionSnapshot{
				Running:  false,
				Success:  false,
				ExitCode: 1,
				Error:    "ntfsfix: failed to open device",
				Lines: []dto.CommandOutputLineSnapshot{
					{Channel: dto.CommandOutputChannelStderr, Line: "ntfsfix: failed to open device"},
				},
			}, true
		},
	}
	suite.adapter.SetCommandRunner(suite.executor)
}

func (suite *NtfsCheckDevicePreflightTestSuite) TestCheck_MissingDeviceIsClassifiedAsDeviceNotFound() {
	device := filepath.Join(suite.T().TempDir(), "vanished-device")

	result, err := suite.adapter.Check(suite.ctx, device, dto.CheckOptions{AutoFix: true}, nil)

	suite.Require().Error(err)
	suite.ErrorIs(err, dto.ErrorDeviceNotFound)
	suite.False(result.Success)
	suite.Empty(suite.started, "ntfsfix must not run against a missing device node")
}

func (suite *NtfsCheckDevicePreflightTestSuite) TestCheck_ExistingDeviceFailureStaysAnError() {
	device := filepath.Join(suite.T().TempDir(), "present-device")
	suite.Require().NoError(os.WriteFile(device, []byte("not a real ntfs device"), 0o600))

	result, err := suite.adapter.Check(suite.ctx, device, dto.CheckOptions{AutoFix: true}, nil)

	suite.Require().Error(err)
	suite.NotErrorIs(err, dto.ErrorDeviceNotFound)
	suite.Equal([]string{"ntfsfix"}, suite.started)
	suite.Contains(err.Error(), "ntfsfix")
	suite.False(result.Success)
}

func (suite *NtfsCheckDevicePreflightTestSuite) TestCheck_DeviceVanishingDuringCommandIsClassifiedAsDeviceNotFound() {
	device := filepath.Join(suite.T().TempDir(), "unplugged-device")
	suite.Require().NoError(os.WriteFile(device, []byte("not a real ntfs device"), 0o600))

	suite.executor.start = func(_ context.Context, _, _, command string, _ ...string) (string, error) {
		suite.started = append(suite.started, command)
		// Simulate a USB unplug while ntfsfix is running.
		suite.Require().NoError(os.Remove(device))
		return "exec-preflight", nil
	}

	result, err := suite.adapter.Check(suite.ctx, device, dto.CheckOptions{AutoFix: true}, nil)

	suite.Require().Error(err)
	suite.ErrorIs(err, dto.ErrorDeviceNotFound)
	suite.False(result.Success)
}

func (suite *NtfsCheckDevicePreflightTestSuite) TestCheck_SuccessfulCheck() {
	device := filepath.Join(suite.T().TempDir(), "clean-device")
	suite.Require().NoError(os.WriteFile(device, []byte("not a real ntfs device"), 0o600))

	suite.executor.getSnapshot = func(string) (dto.CommandExecutionSnapshot, bool) {
		return dto.CommandExecutionSnapshot{
			Running:  false,
			Success:  true,
			ExitCode: 0,
			Lines: []dto.CommandOutputLineSnapshot{
				{Channel: dto.CommandOutputChannelStdout, Line: "NTFS is consistent"},
			},
		}, true
	}

	var statuses []string
	result, err := suite.adapter.Check(suite.ctx, device, dto.CheckOptions{}, func(status string, _ int, _ []string) {
		statuses = append(statuses, status)
	})

	suite.Require().NoError(err)
	suite.True(result.Success)
	suite.False(result.ErrorsFound)
	suite.False(result.ErrorsFixed)
	suite.Contains(statuses, "success")
}

func (suite *NtfsCheckDevicePreflightTestSuite) TestCheck_RepairedErrorsAreReported() {
	device := filepath.Join(suite.T().TempDir(), "repaired-device")
	suite.Require().NoError(os.WriteFile(device, []byte("not a real ntfs device"), 0o600))

	suite.executor.getSnapshot = func(string) (dto.CommandExecutionSnapshot, bool) {
		return dto.CommandExecutionSnapshot{
			Running:  false,
			Success:  true,
			ExitCode: 0,
			Lines: []dto.CommandOutputLineSnapshot{
				{Channel: dto.CommandOutputChannelStdout, Line: "Volume repaired successfully"},
			},
		}, true
	}

	result, err := suite.adapter.Check(suite.ctx, device, dto.CheckOptions{AutoFix: true}, nil)

	suite.Require().NoError(err)
	suite.True(result.Success)
	suite.True(result.ErrorsFound)
	suite.True(result.ErrorsFixed)
}
