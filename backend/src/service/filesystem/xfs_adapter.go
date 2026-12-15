package filesystem

import (
	"context"
	"strings"
	"time"

	"github.com/dianlight/srat/dto"
	"github.com/dianlight/tlog"
	"gitlab.com/tozd/go/errors"
)

const (
	// xfsFormatVerifyAttempts bounds how many times a freshly formatted
	// device is probed for the XFS superblock. Block-device metadata is
	// usually visible immediately, but a short retry window covers slow
	// devices and udev-triggered rescans.
	xfsFormatVerifyAttempts = 3
	// xfsFormatVerifyInterval is the delay between post-format probes.
	xfsFormatVerifyInterval = 100 * time.Millisecond
)

// XfsAdapter implements FilesystemAdapter for XFS filesystems
type XfsAdapter struct {
	baseAdapter
}

// NewXfsAdapter creates a new XfsAdapter instance
func NewXfsAdapter() FilesystemAdapter {
	return &XfsAdapter{
		baseAdapter: newBaseAdapter(
			"xfs",
			"XFS Filesystem",
			true,
			"xfsprogs-extra",
			"mkfs.xfs",
			"xfs_repair",
			"xfs_admin",
			"xfs_repair",
			`^[^\x00/]{1,12}$`,
			[]dto.FsMagicSignature{
				{Offset: 0, Magic: []byte{'X', 'F', 'S', 'B'}},
			},
		),
	}
}

// GetMountFlags returns xfs-specific mount flags
func (a *XfsAdapter) GetMountFlags() []dto.MountFlag {
	return []dto.MountFlag{
		{Name: "inode64", Description: "Enable 64-bit inode allocation for large filesystems"},
		{Name: "noquota", Description: "Disable quota enforcement"},
		{Name: "usrquota", Description: "Enable user quota enforcement"},
		{Name: "grpquota", Description: "Enable group quota enforcement"},
		{Name: "prjquota", Description: "Enable project quota enforcement"},
		{Name: "discard", Description: "Enable discard/TRIM support"},
		{Name: "nouuid", Description: "Ignore filesystem UUID to allow mounting duplicates"},
		{Name: "allocsize", Description: "Set preferred allocation size", NeedsValue: true, ValueDescription: "Size in bytes optionally with K, M, or G suffix (e.g., 1G)", ValueValidationRegex: `^[0-9]+([kKmMgG])?$`},
		{Name: "sunit", Description: "Set stripe unit size (in 512-byte blocks)", NeedsValue: true, ValueDescription: "Stripe unit in 512-byte blocks", ValueValidationRegex: `^[0-9]+$`},
		{Name: "swidth", Description: "Set stripe width size (in 512-byte blocks)", NeedsValue: true, ValueDescription: "Stripe width in 512-byte blocks", ValueValidationRegex: `^[0-9]+$`},
		{Name: "logbufs", Description: "Number of log buffers", NeedsValue: true, ValueDescription: "Integer between 2 and 8", ValueValidationRegex: `^[2-8]$`},
		{Name: "logbsize", Description: "Log buffer size in bytes", NeedsValue: true, ValueDescription: "One of: 16384, 32768, 65536, 131072, 262144", ValueValidationRegex: `^(16384|32768|65536|131072|262144)$`},
	}
}

// IsSupported checks if xfs is supported on the system
func (a *XfsAdapter) IsSupported(ctx context.Context) (dto.FilesystemSupport, errors.E) {
	support := a.checkCommandAvailability()
	return support, nil
}

// Format formats a device with xfs filesystem
func (a *XfsAdapter) Format(ctx context.Context, device string, options dto.FormatOptions, progress dto.ProgressCallback) errors.E {
	defer a.invalidateCommandResultCache()

	if progress != nil {
		progress("start", 0, []string{"Starting xfs format"})
	}

	args := []string{}

	if options.Force {
		args = append(args, "-f")
	}

	if options.Label != "" {
		args = append(args, "-L", options.Label)
	}

	// Add device as the last argument
	args = append(args, device)

	if progress != nil {
		progress("running", 999, []string{"Progress Status Not Supported"})
	}

	stdoutChan, stderrChan, resultChan := a.executeCommandWithProgress(ctx, a.mkfsCommand, args)

	outputLines, _ := drainCommandOutput(stdoutChan, stderrChan, progress, 999, nil)

	// Wait for command result
	result := <-resultChan
	if result.Error != nil {
		if progress != nil {
			progress("failure", 0, []string{"Format failed: " + result.Error.Error()})
		}
		output := strings.Join(outputLines, "\n")
		return errors.WithDetails(result.Error, "Device", device, "Output", output)
	}

	if result.ExitCode != 0 {
		if progress != nil {
			progress("failure", 0, []string{"Format failed: mkfs.xfs failed with exit code"})
		}
		output := strings.Join(outputLines, "\n")
		return errors.Errorf("mkfs.xfs failed with exit code %d: %s", result.ExitCode, output)
	}

	// mkfs.xfs can exit 0 without writing a filesystem (for example a
	// wrapper or a wrong binary on PATH). Verify the on-disk signature so a
	// no-op can never be reported as a successful format (#1517).
	if verifyErr := a.verifyFormatted(ctx, device); verifyErr != nil {
		if progress != nil {
			progress("failure", 0, []string{"Format failed: " + verifyErr.Error()})
		}
		return verifyErr
	}

	if progress != nil {
		progress("success", 100, []string{"Format completed successfully"})
	}
	return nil
}

// verifyFormatted confirms that device now carries an XFS superblock. It
// retries briefly because a freshly written superblock can take a moment to
// become readable through the block layer.
func (a *XfsAdapter) verifyFormatted(ctx context.Context, device string) errors.E {
	var readErr errors.E

	for attempt := range xfsFormatVerifyAttempts {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return errors.WithDetails(ctx.Err(), "Device", device, "Phase", "format verification")
			case <-time.After(xfsFormatVerifyInterval):
			}
		}

		matched, err := a.IsDeviceSupported(ctx, device)
		if err != nil {
			readErr = err
			continue
		}
		if matched {
			return nil
		}
		readErr = nil
	}

	if readErr != nil {
		return errors.WithDetails(readErr, "Device", device, "Hint", "mkfs.xfs reported success but the XFS signature could not be read")
	}

	return errors.Errorf("mkfs.xfs reported success but %s does not contain an XFS filesystem", device)
}

// Check runs filesystem check on an xfs device
func (a *XfsAdapter) Check(ctx context.Context, device string, options dto.CheckOptions, progress dto.ProgressCallback) (dto.CheckResult, errors.E) {
	defer a.invalidateCommandResultCache()

	if progress != nil {
		progress("start", 0, []string{"Starting xfs check"})
	}

	args := []string{}

	// xfs_repair doesn't support readonly mode directly
	// We check the options and use appropriate flags

	if !options.AutoFix {
		args = append(args, "-n") // No modify mode (read-only check)
	}

	if options.Verbose {
		args = append(args, "-v") // Verbose output
	}

	args = append(args, device)

	if progress != nil {
		progress("running", 999, []string{"Progress Status Not Supported"})
	}

	stdoutChan, stderrChan, resultChan := a.executeCheckCommandWithProgress(ctx, device, a.fsckCommand, args)

	outputLines, _ := drainCommandOutput(stdoutChan, stderrChan, progress, 999, nil)

	// Wait for command result
	cmdResult := <-resultChan
	output := strings.Join(outputLines, "\n")

	result := dto.CheckResult{
		ExitCode: cmdResult.ExitCode,
		Message:  output,
	}

	// xfs_repair exit codes:
	// 0 - No errors
	// 1 - Errors found and corrected
	// 2 - Errors found, but not corrected (usually requires unmount)

	switch cmdResult.ExitCode {
	case 0:
		result.Success = true
		result.ErrorsFound = false
		result.ErrorsFixed = false
	case 1:
		result.Success = true
		result.ErrorsFound = true
		result.ErrorsFixed = options.AutoFix
	case 2:
		result.Success = false
		result.ErrorsFound = true
		result.ErrorsFixed = false
	default:
		result.Success = false
		result.ErrorsFound = true
		result.ErrorsFixed = false
		if cmdResult.Error != nil {
			if progress != nil {
				progress("failure", 0, []string{"Check failed: " + cmdResult.Error.Error()})
			}
			return result, errors.WithDetails(cmdResult.Error, "Device", device, "ExitCode", cmdResult.ExitCode)
		}
	}

	if result.Success {
		if progress != nil {
			progress("success", 100, []string{"Check completed successfully"})
		}
	} else {
		if progress != nil {
			progress("failure", 0, []string{"Check failed with errors"})
		}
	}

	return result, nil
}

// GetLabel retrieves the xfs filesystem label
func (a *XfsAdapter) GetLabel(ctx context.Context, device string) (string, errors.E) {
	if !a.commandExists(a.labelCommand) {
		tlog.DebugContext(ctx, "XFS label helper missing, returning unknown label", "command", a.labelCommand, "device", device)
		return "", nil
	}
	// Use xfs_admin -l to get the label
	output, exitCode, err := a.runCommandCached(ctx, a.labelCommand, "-l", device)
	if err != nil {
		if IsMissingFilesystemToolError(err) {
			tlog.DebugContext(ctx, "XFS label helper missing, returning unknown label", "command", a.labelCommand, "device", device, "error", err)
			return "", nil
		}
		return "", errors.WithDetails(err, "Device", device)
	}

	if exitCode != 0 {
		return "", errors.Errorf("xfs_admin failed with exit code %d: %s", exitCode, output)
	}

	// Parse the output to find the label
	// Format: label = "mylabel"
	lines := strings.SplitSeq(output, "\n")
	for line := range lines {
		if strings.Contains(line, "label = ") {
			parts := strings.SplitN(line, "=", 2)
			if len(parts) == 2 {
				label := strings.TrimSpace(parts[1])
				// Remove quotes if present
				label = strings.Trim(label, "\"")
				return label, nil
			}
		}
	}

	return "", nil
}

// SetLabel sets the xfs filesystem label
func (a *XfsAdapter) SetLabel(ctx context.Context, device string, label string) errors.E {
	defer a.invalidateCommandResultCache()

	// Use xfs_admin -L to set the label
	output, exitCode, err := a.runCommandCached(ctx, a.labelCommand, "-L", label, device)
	if err != nil {
		return errors.WithDetails(err, "Device", device, "Label", label)
	}

	if exitCode != 0 {
		return errors.Errorf("xfs_admin failed with exit code %d: %s", exitCode, output)
	}

	return nil
}

// GetState returns the state of an xfs filesystem
func (a *XfsAdapter) GetState(ctx context.Context, device string) (dto.FilesystemState, errors.E) {
	state := dto.FilesystemState{
		AdditionalInfo: make(map[string]any),
	}

	if !a.commandExists(a.stateCommand) {
		tlog.DebugContext(ctx, "XFS state helper missing, returning unknown state", "command", a.stateCommand, "device", device)
		state.StateDescription = "Unknown"
		return state, nil
	}

	// Run state command in no-modify mode to check state
	output, exitCode, err := a.runCommandCachedQuiet(ctx, a.stateCommand, "-n", device)
	if err != nil {
		if IsMissingFilesystemToolError(err) {
			tlog.DebugContext(ctx, "XFS state helper missing, returning unknown state", "command", a.stateCommand, "device", device, "error", err)
			state.StateDescription = "Unknown"
			return state, nil
		}
		return state, errors.WithDetails(err, "Device", device)
	}

	// Determine state based on xfs_repair exit code
	state.IsClean = exitCode == 0
	state.HasErrors = exitCode != 0

	switch exitCode {
	case 0:
		state.StateDescription = "Clean"
	case 1:
		state.StateDescription = "Has correctable errors"
	default:
		state.StateDescription = "Has errors"
	}

	// Check if filesystem is mounted
	state.IsMounted = a.isDeviceMounted(device)

	state.AdditionalInfo["repairOutput"] = output

	return state, nil
}
