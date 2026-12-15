package filesystem

import (
	"context"
	"maps"
	"strings"
	"sync"

	"github.com/dianlight/srat/dto"
	"gitlab.com/tozd/go/errors"
)

// NtfsAdapter implements FilesystemAdapter for NTFS filesystems
type NtfsAdapter struct {
	baseAdapter
	lastUnmountedState   map[string]dto.FilesystemState
	lastUnmountedStateMu sync.RWMutex
}

// NewNtfsAdapter creates a new NtfsAdapter instance
func NewNtfsAdapter() FilesystemAdapter {
	ret := &NtfsAdapter{
		baseAdapter: newBaseAdapter(
			"ntfs",
			"NTFS Filesystem",
			false,
			"ntfs-3g-progs",
			"mkfs.ntfs",
			"ntfsfix",
			"ntfslabel",
			"ntfsfix",
			`^[^\x00/]{1,32}$`,
			[]dto.FsMagicSignature{
				{Offset: 3, Magic: []byte{'N', 'T', 'F', 'S', ' ', ' ', ' ', ' '}}, // "NTFS    "
			},
			"ntfs3",
			"ntfs-3g",
			"fuseblk",
		),
		lastUnmountedState: make(map[string]dto.FilesystemState),
	}
	ret.linuxFsModule = "ntfs3" // Use ntfs3 kernel module for Linux if available, fallback to ntfs-3g user-space driver
	return ret
}

// GetMountFlags returns ntfs-specific mount flags
func (a *NtfsAdapter) GetMountFlags() []dto.MountFlag {
	return []dto.MountFlag{
		{Name: "uid", Description: "Set owner of all files to user ID", NeedsValue: true, ValueDescription: "User ID (numeric)", ValueValidationRegex: `^[0-9]+$`},
		{Name: "gid", Description: "Set group of all files to group ID", NeedsValue: true, ValueDescription: "Group ID (numeric)", ValueValidationRegex: `^[0-9]+$`},
		{Name: "fmask", Description: "Set file permissions mask (octal)", NeedsValue: true, ValueDescription: "Octal permission mask (e.g., 0022)", ValueValidationRegex: `^[0-7]{3,4}$`},
		{Name: "dmask", Description: "Set directory permissions mask (octal)", NeedsValue: true, ValueDescription: "Octal permission mask (e.g., 0022)", ValueValidationRegex: `^[0-7]{3,4}$`},
		{Name: "permissions", Description: "Respect NTFS permissions"},
		{Name: "acl", Description: "Enable POSIX Access Control Lists support"},
		{Name: "exec", Description: "Allow executing files (use with caution)"},
		{Name: "iocharset", Description: "I/O character set (e.g., utf8)", NeedsValue: true, ValueDescription: "Character set name (e.g., utf8)", ValueValidationRegex: `^[a-zA-Z0-9_-]+$`},
	}
}

// GetDefaultMountFlags returns the NTFS mount defaults. NTFS has no native
// Unix ownership, so permissions are synthesized from masks at mount time.
// Defaulting to open file/dir masks keeps existing root-owned semantics
// while allowing Samba-mapped users to read and write instead of hitting
// the "You need permission from Unix User\root" lockout reported in
// hassio-addons#769 / srat#1264. fmask/dmask are valid on both the ntfs3
// kernel driver and the ntfs-3g FUSE driver (unlike the ntfs-3g-only
// "permissions" option, which ntfs3 rejects). uid/gid 0 accompany the masks
// because ntfs3 rejects a bare fmask/dmask set without ownership mapping
// with EINVAL on some kernels (#1359).
func (a *NtfsAdapter) GetDefaultMountFlags() []dto.MountFlag {
	return []dto.MountFlag{
		{Name: "uid", NeedsValue: true, FlagValue: "0"},
		{Name: "gid", NeedsValue: true, FlagValue: "0"},
		{Name: "fmask", NeedsValue: true, FlagValue: "000"},
		{Name: "dmask", NeedsValue: true, FlagValue: "000"},
	}
}

// GetSambaForceUser returns empty so shares on NTFS do not force root,
// letting Samba honor the authenticated user and the Windows ACLs.
func (a *NtfsAdapter) GetSambaForceUser() string {
	return ""
}

// GetSambaForceGroup returns empty so shares on NTFS do not force root.
func (a *NtfsAdapter) GetSambaForceGroup() string {
	return ""
}

// IsSupported checks if ntfs is supported on the system
func (a *NtfsAdapter) IsSupported(ctx context.Context) (dto.FilesystemSupport, errors.E) {
	support := a.checkCommandAvailability()
	return support, nil
}

// Format formats a device with ntfs filesystem
func (a *NtfsAdapter) Format(ctx context.Context, device string, options dto.FormatOptions, progress dto.ProgressCallback) errors.E {
	defer a.invalidateCommandResultCache()

	if progress != nil {
		progress("start", 0, []string{"Starting ntfs format"})
	}

	args := []string{}

	// Quick format
	args = append(args, "-Q")

	if options.Force {
		args = append(args, "-F")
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
			progress("failure", 0, []string{"Format failed: mkfs.ntfs failed"})
		}
		output := strings.Join(outputLines, "\n")
		return errors.Errorf("mkfs.ntfs failed with exit code %d: %s", result.ExitCode, output)
	}

	if progress != nil {
		progress("success", 100, []string{"Format completed successfully"})
	}
	return nil
}

// Check runs filesystem check on an ntfs device
func (a *NtfsAdapter) Check(ctx context.Context, device string, options dto.CheckOptions, progress dto.ProgressCallback) (dto.CheckResult, errors.E) {
	defer a.invalidateCommandResultCache()

	if progress != nil {
		progress("start", 0, []string{"Starting ntfs check"})
	}

	args := []string{}

	// ntfsfix doesn't have the same options as fsck
	// It's primarily for fixing common NTFS inconsistencies

	if !options.AutoFix {
		args = append(args, "-n") // No action, just check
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

	// ntfsfix exit codes:
	// 0 - No errors or errors fixed
	// non-zero - Errors encountered

	switch cmdResult.ExitCode {
	case 0:
		result.Success = true
		// Check output to determine if errors were found and fixed
		if strings.Contains(strings.ToLower(output), "repaired") ||
			strings.Contains(strings.ToLower(output), "fixed") {
			result.ErrorsFound = true
			result.ErrorsFixed = true
		} else {
			result.ErrorsFound = false
			result.ErrorsFixed = false
		}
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

// GetLabel retrieves the ntfs filesystem label
func (a *NtfsAdapter) GetLabel(ctx context.Context, device string) (string, errors.E) {
	// ntfslabel without second argument shows the current label
	output, exitCode, err := a.runCommandCached(ctx, a.labelCommand, device)
	if err != nil {
		return "", errors.WithDetails(err, "Device", device)
	}

	if exitCode != 0 {
		return "", errors.Errorf("ntfslabel failed with exit code %d: %s", exitCode, output)
	}

	// The output is just the label
	label := strings.TrimSpace(output)
	return label, nil
}

// SetLabel sets the ntfs filesystem label
func (a *NtfsAdapter) SetLabel(ctx context.Context, device string, label string) errors.E {
	defer a.invalidateCommandResultCache()

	// ntfslabel device newlabel
	output, exitCode, err := a.runCommandCached(ctx, a.labelCommand, device, label)
	if err != nil {
		return errors.WithDetails(err, "Device", device, "Label", label)
	}

	if exitCode != 0 {
		return errors.Errorf("ntfslabel failed with exit code %d: %s", exitCode, output)
	}

	return nil
}

// GetState returns the state of an ntfs filesystem
func (a *NtfsAdapter) GetState(ctx context.Context, device string) (dto.FilesystemState, errors.E) {
	state := dto.FilesystemState{
		AdditionalInfo: make(map[string]any),
	}

	// check if device is mounted and not run getstate if it is, as ntfsfix doesn't support checking while mounted
	isMounted := a.isDeviceMounted(device)
	state.IsMounted = isMounted

	if isMounted {
		if cachedState, ok := a.getLastUnmountedState(device); ok {
			cachedState.IsMounted = true
			if cachedState.StateDescription != "" {
				cachedState.StateDescription = "Mounted (last known: " + cachedState.StateDescription + ")"
			} else {
				cachedState.StateDescription = "Mounted (last known state)"
			}
			cachedState.AdditionalInfo["stateSource"] = "cached_unmounted_state"
			return cachedState, nil
		}

		state.IsClean = true
		state.HasErrors = false
		state.StateDescription = "Mounted (no previous unmounted state; assuming clean)"
		state.AdditionalInfo["stateSource"] = "assumed_clean_mounted"
		return state, nil
	}

	// Run state command in check-only mode to determine state
	output, exitCode, err := a.runCommandCachedQuiet(ctx, a.stateCommand, "-n", device)
	if err != nil {
		return state, errors.WithDetails(err, "Device", device)
	}

	// Determine state based on ntfsfix exit code and output
	state.IsClean = exitCode == 0 && !strings.Contains(strings.ToLower(output), "error")
	state.HasErrors = exitCode != 0 || strings.Contains(strings.ToLower(output), "error")

	if state.IsClean {
		state.StateDescription = "Clean"
	} else {
		state.StateDescription = "Has errors or inconsistencies"
	}

	state.AdditionalInfo["ntfsfixOutput"] = output
	a.setLastUnmountedState(device, state)

	return state, nil
}

func (a *NtfsAdapter) getLastUnmountedState(device string) (dto.FilesystemState, bool) {
	a.lastUnmountedStateMu.RLock()
	defer a.lastUnmountedStateMu.RUnlock()

	state, ok := a.lastUnmountedState[device]
	if !ok {
		return dto.FilesystemState{}, false
	}

	copiedState := state
	if copiedState.AdditionalInfo == nil {
		copiedState.AdditionalInfo = make(map[string]any)
	} else {
		copiedInfo := make(map[string]any, len(copiedState.AdditionalInfo))
		maps.Copy(copiedInfo, copiedState.AdditionalInfo)
		copiedState.AdditionalInfo = copiedInfo
	}

	return copiedState, true
}

func (a *NtfsAdapter) setLastUnmountedState(device string, state dto.FilesystemState) {
	a.lastUnmountedStateMu.Lock()
	defer a.lastUnmountedStateMu.Unlock()

	stateToStore := state
	stateToStore.IsMounted = false
	if stateToStore.AdditionalInfo == nil {
		stateToStore.AdditionalInfo = make(map[string]any)
	} else {
		copiedInfo := make(map[string]any, len(stateToStore.AdditionalInfo))
		maps.Copy(copiedInfo, stateToStore.AdditionalInfo)
		stateToStore.AdditionalInfo = copiedInfo
	}

	a.lastUnmountedState[device] = stateToStore
}
