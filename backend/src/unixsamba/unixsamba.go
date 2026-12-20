package unixsamba

import (
	"bufio"
	"context"
	"log/slog"
	"os/user"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/internal/commandexec"
	"github.com/dianlight/srat/internal/osutil"
	"github.com/dianlight/tlog"
	"gitlab.com/tozd/go/errors" // Import the new errors package
)

// UserInfo holds information about a Unix and potentially Samba user.
type UserInfo struct {
	UID              string
	GID              string
	Username         string
	Name             string // GECOS field
	HomeDir          string
	Shell            string
	IsSambaUser      bool
	SambaSID         string
	SambaPrimaryNT   string // Primary Group SID or RID for Samba
	SambaPasswordSet bool   // Indicates if the Samba password is set
	LastLogon        time.Time
}

// CommandExecutor defines an interface for running external commands.
type CommandExecutor interface {
	RunCommand(ctx context.Context, command string, args ...string) (string, error)
	RunCommandQuiet(ctx context.Context, command string, args ...string) (string, error)
	RunCommandWithInput(ctx context.Context, stdinContent string, command string, args ...string) (string, error)
	RunCommandWithInputQuiet(ctx context.Context, stdinContent string, command string, args ...string) (string, error)
}

// OSUserLookuper defines an interface for looking up OS users.
type OSUserLookuper interface {
	Lookup(username string) (*user.User, error)
}

// defaultCommandExecutor implements CommandExecutor by delegating to the shared
// backend command execution service.
type defaultCommandExecutor struct{}

// defaultOSUserLookuper implements OSUserLookuper using os/user.
type defaultOSUserLookuper struct{}

// Package-level variables for holding the implementations.
var (
	cmdExec              CommandExecutor = &defaultCommandExecutor{}
	osUser               OSUserLookuper  = &defaultOSUserLookuper{}
	commandRunnerMu      sync.RWMutex
	commandRunner        commandexec.Executor = commandexec.NewCommandExecutor(nil)
	sambaVersionOverride string
	sambaVersionMu       sync.RWMutex
	sambaVersionExec     = defaultSambaVersionExec
	sambaVersionExecMu   sync.RWMutex
)

var allowedUnixSambaCommands = map[string]any{
	"pdbedit":   nil,
	"useradd":   nil,
	"smbpasswd": nil,
	"deluser":   nil,
	"usermod":   nil,
	"smbd":      nil,
}

func validateUnixSambaCommand(command string, args ...string) error {
	if strings.TrimSpace(command) == "" {
		return errors.New("command cannot be empty")
	}

	if _, ok := allowedUnixSambaCommands[command]; !ok {
		return errors.WithDetails(errors.New("command is not allowed"), "command", command)
	}

	for _, arg := range args {
		if strings.ContainsAny(arg, "\r\n") {
			return errors.WithDetails(errors.New("command argument contains invalid newline characters"), "command", command)
		}
	}

	return nil
}

// SetCommandExecutor allows overriding the default command executor for testing.
func SetCommandExecutor(executor CommandExecutor) {
	cmdExec = executor
}

// SetOSUserLookuper allows overriding the default OS user lookuper for testing.
func SetOSUserLookuper(lookuper OSUserLookuper) {
	osUser = lookuper
}

// SetCommandRunner installs the shared command execution service used by unixsamba helpers.
// It returns a reset function for tests and temporary overrides.
func SetCommandRunner(runner commandexec.Executor) (reset func()) {
	commandRunnerMu.Lock()
	previous := commandRunner
	commandRunner = runner
	commandRunnerMu.Unlock()

	return func() {
		commandRunnerMu.Lock()
		commandRunner = previous
		commandRunnerMu.Unlock()
	}
}

func getCommandRunner() commandexec.Executor {
	commandRunnerMu.RLock()
	defer commandRunnerMu.RUnlock()
	if commandRunner == nil {
		return commandexec.NewCommandExecutor(nil)
	}
	return commandRunner
}

func defaultSambaVersionExec(ctx context.Context, name string, args ...string) ([]byte, error) {
	output, err := cmdExec.RunCommand(ctx, name, args...)
	return []byte(output), err
}

// MockSambaVersion replaces the Samba version for testing purposes until the
// returned restore function is called.
func MockSambaVersion(version string) (restore func()) {
	sambaVersionMu.Lock()
	previousVersion := sambaVersionOverride
	sambaVersionOverride = version
	sambaVersionMu.Unlock()

	return func() {
		sambaVersionMu.Lock()
		sambaVersionOverride = previousVersion
		sambaVersionMu.Unlock()
	}
}

// MockSambaVersionExec replaces the command executor used by `GetSambaVersion`
// until the returned restore function is called. This is useful for testing.
func MockSambaVersionExec(execFn func(ctx context.Context, name string, args ...string) ([]byte, error)) (restore func()) {
	sambaVersionExecMu.Lock()
	previousExec := sambaVersionExec
	sambaVersionExec = execFn
	sambaVersionExecMu.Unlock()

	return func() {
		sambaVersionExecMu.Lock()
		sambaVersionExec = previousExec
		sambaVersionExecMu.Unlock()
	}
}

// ResetExecutorsToDefaults restores the default command executor and OS user lookuper.
// This is primarily intended for use in test cleanup.
func ResetExecutorsToDefaults() {
	cmdExec = &defaultCommandExecutor{}
	osUser = &defaultOSUserLookuper{}

	sambaVersionMu.Lock()
	sambaVersionOverride = ""
	sambaVersionMu.Unlock()

	sambaVersionExecMu.Lock()
	sambaVersionExec = defaultSambaVersionExec
	sambaVersionExecMu.Unlock()
}

// GetSambaVersion retrieves the installed Samba version.
// Returns version string (e.g., "4.23.0") or empty string if not found.
func GetSambaVersion() (string, error) {
	sambaVersionMu.RLock()
	if sambaVersionOverride != "" {
		defer sambaVersionMu.RUnlock()
		return sambaVersionOverride, nil
	} else {
		sambaVersionMu.RUnlock()
		slog.Debug("Samba version override not set, executing command to determine version") // Log when we're falling back to command execution
	}

	sambaVersionExecMu.RLock()
	execFn := sambaVersionExec
	sambaVersionExecMu.RUnlock()

	output, err := execFn(context.Background(), "smbd", "--version")
	if err != nil {
		return "", err
	}

	versionLine := strings.TrimSpace(string(output))
	parts := strings.Fields(versionLine)
	if len(parts) >= 2 && strings.ToLower(parts[0]) == "version" {
		sambaVersionOverride = parts[1]
		return parts[1], nil
	}

	return "", nil
}

// IsSambaVersionSufficient checks if Samba version meets minimum requirement.
// Returns true if version >= 4.23.0.
func IsSambaVersionSufficient() (bool, error) {
	return IsSambaVersionAtLeast(4, 23)
}

// IsSambaVersionAtLeast checks if the installed Samba version meets the specified minimum version.
// Example: IsSambaVersionAtLeast(4, 21) returns true if version >= 4.21.0.
func IsSambaVersionAtLeast(majorRequired, minorRequired int) (bool, error) {
	version, err := GetSambaVersion()
	if err != nil || version == "" {
		return false, err
	}

	parts := strings.Split(version, ".")
	if len(parts) < 2 {
		return false, nil
	}

	major, err := strconv.Atoi(parts[0])
	if err != nil {
		return false, err
	}

	minor, err := strconv.Atoi(parts[1])
	if err != nil {
		return false, err
	}

	if major > majorRequired || (major == majorRequired && minor >= minorRequired) {
		return true, nil
	}

	return false, nil
}

// UserOptions specifies parameters for creating a new system user.
type UserOptions struct {
	HomeDir       string
	Shell         string
	PrimaryGroup  string
	GECOS         []string
	CreateHome    bool
	SystemAccount bool
	UID           string
	GID           string
}

// RunCommand is the actual implementation for running commands.
func (d *defaultCommandExecutor) RunCommand(ctx context.Context, command string, args ...string) (string, error) {
	return executeUnixSambaCommand(ctx, "", command, args...)
}

// RunCommandQuiet is the quiet variant that does not broadcast lifecycle events.
func (d *defaultCommandExecutor) RunCommandQuiet(ctx context.Context, command string, args ...string) (string, error) {
	return executeUnixSambaCommandQuiet(ctx, "", command, args...)
}

// RunCommandWithInput is the actual implementation for running commands with stdin.
func (d *defaultCommandExecutor) RunCommandWithInput(ctx context.Context, stdinContent string, command string, args ...string) (string, error) {
	return executeUnixSambaCommand(ctx, stdinContent, command, args...)
}

// RunCommandWithInputQuiet is the quiet variant that does not broadcast lifecycle events.
func (d *defaultCommandExecutor) RunCommandWithInputQuiet(ctx context.Context, stdinContent string, command string, args ...string) (string, error) {
	return executeUnixSambaCommandQuiet(ctx, stdinContent, command, args...)
}

func executeUnixSambaCommand(ctx context.Context, stdinContent, command string, args ...string) (string, error) {
	return executeUnixSambaCommandImpl(ctx, false, stdinContent, command, args...)
}

// executeUnixSambaCommandQuiet runs a command without broadcasting lifecycle
// events to the UI. Use for probe-style commands whose failures are handled
// by the caller.
func executeUnixSambaCommandQuiet(ctx context.Context, stdinContent, command string, args ...string) (string, error) {
	return executeUnixSambaCommandImpl(ctx, true, stdinContent, command, args...)
}

// executeUnixSambaCommandImpl is the shared implementation.
func executeUnixSambaCommandImpl(ctx context.Context, quiet bool, stdinContent, command string, args ...string) (string, error) {
	if err := validateUnixSambaCommand(command, args...); err != nil {
		return "", err
	}

	runner := getCommandRunner()
	if runner == nil {
		return "", errors.New("command runner is not configured")
	}

	commandID := "unixsamba:" + command
	label := "Unix Samba " + command

	var (
		snapshot dto.CommandExecutionSnapshot
		err      error
	)
	if stdinContent != "" {
		if quiet {
			snapshot, err = runner.ExecuteWithInputQuiet(ctx, commandID, label, stdinContent, command, args...)
		} else {
			snapshot, err = runner.ExecuteWithInput(ctx, commandID, label, stdinContent, command, args...)
		}
	} else {
		if quiet {
			snapshot, err = runner.ExecuteQuiet(ctx, commandID, label, command, args...)
		} else {
			snapshot, err = runner.Execute(ctx, commandID, label, command, args...)
		}
	}

	stdout := commandexec.JoinChannelOutput(snapshot.Lines, dto.CommandOutputChannelStdout)
	stderr := commandexec.JoinChannelOutput(snapshot.Lines, dto.CommandOutputChannelStderr)
	if err != nil {
		desc := "command execution failed"
		details := []any{
			"command", command,
			"args", args,
			"stderr", stderr,
			"stdout", stdout,
		}
		if stdinContent != "" {
			desc = "command execution with input failed"
			details = append(details,
				"stdin_preview", func() string {
					if len(stdinContent) > 50 {
						return stdinContent[:50] + "..."
					}
					return stdinContent
				}(),
			)
		}
		return stdout, errors.WithDetails(err, append([]any{"desc", desc}, details...)...)
	}
	return stdout, nil
}

// Lookup is the actual implementation for user lookup.
func (d *defaultOSUserLookuper) Lookup(username string) (*user.User, error) {
	return user.Lookup(username)
}

// GetByUsername retrieves information about a Unix user and checks their Samba status.
func GetByUsername(ctx context.Context, username string) (*UserInfo, error) {
	sysUser, err := osUser.Lookup(username)
	if err != nil {
		return nil, errors.Wrapf(err, "failed to lookup system user '%s'", username)
	}

	info := &UserInfo{
		UID:         sysUser.Uid,
		GID:         sysUser.Gid,
		Username:    sysUser.Username,
		Name:        sysUser.Name,
		HomeDir:     sysUser.HomeDir,
		IsSambaUser: false,
	}

	pdbeditOutput, err := cmdExec.RunCommandQuiet(ctx, "pdbedit", "-L", "-v", "-u", NormalizeUsernameForUnixSamba(username))
	if err == nil {
		info.IsSambaUser = true
		scanner := bufio.NewScanner(strings.NewReader(pdbeditOutput))
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			parts := strings.SplitN(line, ":", 2)
			if len(parts) == 2 {
				key := strings.TrimSpace(parts[0])
				value := strings.TrimSpace(parts[1])
				switch key {
				case "User SID":
					info.SambaSID = value
				case "Primary Group SID":
					info.SambaPrimaryNT = value
				case "Password last set":
					if value != "0" && !strings.Contains(strings.ToLower(value), "never") && value != "" {
						info.SambaPasswordSet = true
					}
				case "Last logon":
					if valInt, convErr := strconv.ParseInt(value, 10, 64); convErr == nil && valInt > 0 {
						info.LastLogon = time.Unix(valInt, 0)
					}
				}
			}
		}
	} else {
		if e, ok := errors.AsType[errors.E](err); ok {
			details := e.Details()
			if stderr, ok := details["stderr"].(string); ok {
				lwrStderr := strings.ToLower(stderr)
				if strings.Contains(lwrStderr, "no such user") ||
					strings.Contains(lwrStderr, "does not exist") ||
					strings.Contains(lwrStderr, "username not found") ||
					strings.Contains(lwrStderr, "user not found") {
					info.IsSambaUser = false // Explicitly set, though it's the default
				} else {
					return info, errors.Wrapf(err, "pdbedit check for samba user '%s' failed", username)
				}
			} else {
				return info, errors.Wrapf(err, "pdbedit check for samba user '%s' failed", username)
			}
		} else {
			return info, errors.Wrapf(err, "pdbedit check for samba user '%s' failed (unknown error type)", username)
		}
	}
	return info, nil
}

// CreateSambaUser creates a system Unix user and then adds them to the Samba database.
func CreateSambaUser(ctx context.Context, username string, password string, options UserOptions) errors.E {
	useraddArgs := []string{}
	if !options.CreateHome {
		useraddArgs = append(useraddArgs, "-M")
	}
	if options.SystemAccount {
		useraddArgs = append(useraddArgs, "-r")
	}
	if options.HomeDir != "" {
		useraddArgs = append(useraddArgs, "-d", options.HomeDir)
	}
	if options.Shell != "" {
		useraddArgs = append(useraddArgs, "-s", options.Shell)
	}
	if options.PrimaryGroup != "" {
		useraddArgs = append(useraddArgs, "-G", options.PrimaryGroup)
	}
	if len(options.GECOS) > 0 {
		useraddArgs = append(useraddArgs, "-g", strings.Join(options.GECOS, ","))
	}
	if options.UID != "" {
		useraddArgs = append(useraddArgs, "-u", options.UID)
	}
	useraddArgs = append(useraddArgs, "--badname") //  do not check for bad names
	useraddArgs = append(useraddArgs, NormalizeUsernameForUnixSamba(username))

	_, err := cmdExec.RunCommand(ctx, "useradd", useraddArgs...)
	if err != nil {
		// Check if the error is because the user already exists
		userExists := false
		if e, ok := errors.AsType[errors.E](err); ok {
			details := e.Details()
			if stderr, ok := details["stderr"].(string); ok && strings.Contains(strings.ToLower(stderr), "useradd: user "+strings.ToLower(NormalizeUsernameForUnixSamba(username))+" already exists") {
				userExists = true
			}
		}
		// Fallback check using os/user if structured error didn't confirm
		if !userExists {
			if _, lookupErr := osUser.Lookup(NormalizeUsernameForUnixSamba(username)); lookupErr == nil {
				userExists = true
			}
		}

		if !userExists {
			return errors.WithMessagef(err, "failed to create system user '%s'", username)
		}
		// If user exists, we can proceed to add to Samba (log this if logger available)
	}

	smbPasswdInput := password + "\n" + password + "\n"
	_, err = cmdExec.RunCommandWithInput(ctx, smbPasswdInput, "smbpasswd", "-a", "-s", NormalizeUsernameForUnixSamba(username))
	if err != nil {
		return errors.Errorf("failed to add user '%s' to Samba or set password %w", username, err)
	}

	// Use CheckSambaUser to verify the new Samba user is functional with the new password before confirming success. This also serves as a sanity check that the user can authenticate with Samba after the rename.
	if err := CheckSambaUser(ctx, username, password); err != nil {
		return errors.Wrapf(err, "verification of Samba user '%s' failed after creation", username)
	}

	tlog.Debug("User created successfully:", "username", username)
	return nil
}

// DeleteSambaUser deletes a user from Samba and optionally from the system.
func DeleteSambaUser(ctx context.Context, username string) error {
	_, err := cmdExec.RunCommand(ctx, "smbpasswd", "-x", NormalizeUsernameForUnixSamba(username))
	sambaUserDeleted := err == nil

	if err != nil {
		// Check if the error is "user not found" which is not fatal if we also want to delete system user
		isUserNotFoundErr := false
		if e, ok := errors.AsType[errors.E](err); ok {
			details := e.Details()
			if stderr, ok := details["stderr"].(string); ok {
				lwrStderr := strings.ToLower(stderr)
				if strings.Contains(lwrStderr, "failed to find entry for user") || strings.Contains(lwrStderr, "no such user") {
					isUserNotFoundErr = true
				}
			}
		}

		if !isUserNotFoundErr { // If it's another error and we are ONLY deleting samba user
			return errors.Wrapf(err, "failed to delete user '%s' from Samba", username)
		}
		// If isUserNotFoundErr, we can proceed to system user deletion without erroring here.
	}

	userdelArgs := []string{}

	userdelArgs = append(userdelArgs, "--remove-home")

	userdelArgs = append(userdelArgs, NormalizeUsernameForUnixSamba(username))
	_, sysErr := cmdExec.RunCommand(ctx, "deluser", userdelArgs...)
	if sysErr != nil {
		// If Samba deletion also failed (and it wasn't "user not found")
		if !sambaUserDeleted {
			return errors.Wrapf(sysErr, "failed to delete system user '%s' (Samba deletion also failed: %v)", username, err)
		}
		return errors.Wrapf(sysErr, "failed to delete system user '%s'", username)
	}

	// Use CheckSambaUser to verify the new Samba user is deleted. If the user still exists in Samba, this will return an error which we can log but not fail on since the main deletion logic has already been attempted.
	if err := CheckSambaUser(ctx, username, "invalidpasswordforsure"); err == nil {
		slog.Warn("User still appears to exist in Samba after deletion attempt", "username", username)
	} else {
		// Distinguish an expected "user not found" from an inconclusive check
		// (e.g. pdbedit failed for an operational reason) so the operator keeps
		// visibility without re-introducing the spurious failure toast.
		lwr := strings.ToLower(err.Error())
		if !strings.Contains(lwr, "not found") && !strings.Contains(lwr, "username not found") {
			slog.Warn("Could not conclusively verify Samba user deletion", "username", username, "error", err)
		}
	}

	tlog.Debug("User deleted successfully", "username", username)

	return nil
}

// ChangePassword changes a user's Samba password and optionally their system password.
func ChangePassword(ctx context.Context, username string, newPassword string) error {
	smbPasswdInput := newPassword + "\n" + newPassword + "\n"
	_, err := cmdExec.RunCommandWithInput(ctx, smbPasswdInput, "smbpasswd", "-s", NormalizeUsernameForUnixSamba(username))
	if err != nil {
		return errors.Wrapf(err, "failed to change Samba password for user '%s'", username)
	}

	// Use CheckSambaUser to verify the new Samba user is functional with the new password before confirming success. This also serves as a sanity check that the user can authenticate with Samba after the rename.
	if err := CheckSambaUser(ctx, username, newPassword); err != nil {
		return errors.Wrapf(err, "verification of Samba user '%s' failed after password change", username)
	}

	tlog.DebugContext(ctx, "Password changed successfully", "username", username)
	return nil
}

// RenameUsername renames a Unix system user and attempts to reflect this in Samba.
// WARNING: This will likely change the user's Samba SID.
func RenameUsername(ctx context.Context, oldUsername string, newUsername string, newPasswordForSamba string) error {
	if newPasswordForSamba == "" {
		return errors.New("a new password must be provided to re-add user to Samba after renaming")
	}

	if _, err := osUser.Lookup(NormalizeUsernameForUnixSamba(newUsername)); err == nil {
		return errors.Errorf("new username '%s' already exists on the system", newUsername)
	}

	// Check Samba status directly. This must be independent from system user lookup
	// because Samba users can exist without a resolvable system account.
	pdbeditOutput, sambaErr := cmdExec.RunCommandQuiet(ctx, "pdbedit", "-L", "-v", "-u", NormalizeUsernameForUnixSamba(newUsername))
	if sambaErr == nil {
		_ = pdbeditOutput
		return errors.Errorf("new username '%s' already appears to be a Samba user", newUsername)
	}

	// Ignore "user not found" errors from pdbedit and only fail on real command issues.
	e, ok := errors.AsType[errors.E](sambaErr)
	if !ok {
		return errors.Wrapf(sambaErr, "failed to verify Samba status for new username '%s' due to pdbedit execution issue", newUsername)
	}

	details := e.Details()
	stderr, _ := details["stderr"].(string)
	lwrStderr := strings.ToLower(stderr)
	if !strings.Contains(lwrStderr, "no such user") && !strings.Contains(lwrStderr, "does not exist") && !strings.Contains(lwrStderr, "username not found") && !strings.Contains(lwrStderr, "user not found") {
		return errors.Wrapf(sambaErr, "failed to verify Samba status for new username '%s' due to pdbedit execution issue", newUsername)
	}

	_, delErr := cmdExec.RunCommand(ctx, "smbpasswd", "-x", NormalizeUsernameForUnixSamba(oldUsername))
	if delErr != nil {
		slog.Error("Unable to delete old Samba user", "error", delErr, "username", oldUsername)
	}

	usermodArgs := []string{"-l", NormalizeUsernameForUnixSamba(newUsername), NormalizeUsernameForUnixSamba(oldUsername)}
	_, err := cmdExec.RunCommand(ctx, "usermod", usermodArgs...)
	if err != nil {
		return errors.Wrapf(err, "failed to rename system user login from '%s' to '%s'", oldUsername, newUsername)
	}

	// If the user still points to /home/<oldUsername>, rename/move it to /home/<newUsername>.
	if updatedUser, lookupErr := osUser.Lookup(NormalizeUsernameForUnixSamba(newUsername)); lookupErr == nil {
		expectedOldHomeDir := "/home/" + NormalizeUsernameForUnixSamba(oldUsername)
		expectedNewHomeDir := "/home/" + NormalizeUsernameForUnixSamba(newUsername)
		if updatedUser.HomeDir == expectedOldHomeDir {
			_, homeErr := cmdExec.RunCommand(ctx, "usermod", "-d", expectedNewHomeDir, "-m", NormalizeUsernameForUnixSamba(newUsername))
			if homeErr != nil {
				return errors.Wrapf(homeErr, "failed to move/rename home directory for user '%s'", newUsername)
			}
		}
	}

	smbPasswdInput := newPasswordForSamba + "\n" + newPasswordForSamba + "\n"
	_, addErr := cmdExec.RunCommandWithInput(ctx, smbPasswdInput, "smbpasswd", "-a", "-s", NormalizeUsernameForUnixSamba(newUsername))
	if addErr != nil {
		return errors.Wrapf(addErr, "failed to add new Samba user '%s' after renaming", NormalizeUsernameForUnixSamba(newUsername))
	}

	// Use CheckSambaUser to verify the new Samba user is functional with the new password before confirming success. This also serves as a sanity check that the user can authenticate with Samba after the rename.
	if err := CheckSambaUser(ctx, newUsername, newPasswordForSamba); err != nil {
		return errors.Wrapf(err, "verification of new Samba user '%s' failed after renaming", newUsername)
	}

	tlog.Debug("User renamed successfully", "old_username", oldUsername, "new_username", newUsername)

	return nil
}

// CheckSambaUser verifies that username exists as an active Samba user and that
// password is correct.
//
// Steps:
//  1. pdbedit -L -v confirms the account exists and the Account Flags contain
//     [U] (active). Accounts flagged [D] (disabled) or [L] (locked) are rejected.
//  2. pdbedit -L -w extracts the stored NT password hash (smbpasswd format).
//     The NT hash of the supplied password is computed in pure Go (MD4 of the
//     UTF-16LE-encoded password) and compared with the stored value.
//     This approach works regardless of whether smbd is running.
func CheckSambaUser(ctx context.Context, username, password string) error {
	username = NormalizeUsernameForUnixSamba(username)
	// Step 1: Confirm the user exists in the Samba database and is active.
	pdbeditOutput, err := cmdExec.RunCommandQuiet(ctx, "pdbedit", "-L", "-v", "-u", username)
	if err != nil {
		if e, ok := errors.AsType[errors.E](err); ok {
			if stderr, ok := e.Details()["stderr"].(string); ok {
				lwr := strings.ToLower(stderr)
				if strings.Contains(lwr, "no such user") ||
					strings.Contains(lwr, "username not found") ||
					strings.Contains(lwr, "user not found") ||
					strings.Contains(lwr, "does not exist") {
					return errors.Errorf("samba user '%s' not found", username)
				}
			}
		}
		return errors.Wrapf(err, "pdbedit check for samba user '%s' failed", username)
	}

	// Parse Account Flags from pdbedit output.
	accountFlags := ""
	scanner := bufio.NewScanner(strings.NewReader(pdbeditOutput))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		parts := strings.SplitN(line, ":", 2)
		if len(parts) == 2 && strings.TrimSpace(parts[0]) == "Account Flags" {
			accountFlags = strings.TrimSpace(parts[1])
			break
		}
	}

	if !strings.Contains(accountFlags, "U") {
		return errors.Errorf("samba user '%s' account is not active (flags: %s)", username, accountFlags)
	}
	if strings.Contains(accountFlags, "D") || strings.Contains(accountFlags, "L") {
		return errors.Errorf("samba user '%s' account is disabled or locked (flags: %s)", username, accountFlags)
	}

	// Step 2: Extract the stored NT hash via pdbedit smbpasswd format and
	// compare it with the NT hash of the supplied password.
	smbPasswdOut, err := cmdExec.RunCommandQuiet(ctx, "pdbedit", "-L", "-w", "-u", username)
	if err != nil {
		return errors.Wrapf(err, "failed to read samba password hash for user '%s'", username)
	}

	storedNTHash, err := parseSmbPasswdNTHash(username, smbPasswdOut)
	if err != nil {
		return errors.Wrapf(err, "failed to parse samba password hash for user '%s'", username)
	}

	// A hash of 32 'X' characters means no password is set.
	if isSmbDisabledHash(storedNTHash) {
		return errors.Errorf("samba user '%s' has no password set", username)
	}

	if !strings.EqualFold(osutil.NTHash(password), storedNTHash) {
		return errors.Errorf("invalid password for samba user '%s'", username)
	}
	return nil
}

// parseSmbPasswdNTHash extracts the NT hash field from a pdbedit -L -w output
// line.  The smbpasswd format is: username:uid:LMHASH:NTHASH:flags:::
func parseSmbPasswdNTHash(username, output string) (string, error) {
	for line := range strings.SplitSeq(strings.TrimSpace(output), "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, username+":") {
			continue
		}
		parts := strings.SplitN(line, ":", 5)
		if len(parts) < 4 {
			continue
		}
		nt := strings.ToUpper(parts[3])
		if len(nt) != 32 {
			return "", errors.Errorf("unexpected NT hash length %d in pdbedit smbpasswd output", len(nt))
		}
		return nt, nil
	}
	return "", errors.New("NT hash line not found in pdbedit smbpasswd output")
}

// isSmbDisabledHash reports whether the hash string represents a disabled or
// unset Samba password (all 32 characters are 'X').
func isSmbDisabledHash(hash string) bool {
	if len(hash) != 32 {
		return false
	}
	for _, c := range hash {
		if c != 'X' {
			return false
		}
	}
	return true
}

// ListSambaUsers retrieves a list of all usernames known to Samba.
// This function requires privileges to run `pdbedit -L`.
func ListSambaUsers(ctx context.Context) ([]string, error) {
	output, err := cmdExec.RunCommand(ctx, "pdbedit", "-L")
	if err != nil {
		return nil, errors.Wrap(err, "failed to list samba users with pdbedit -L")
	}

	var users []string
	scanner := bufio.NewScanner(strings.NewReader(output))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		// Default `pdbedit -L` output is often `username:UID:FullName` or similar.
		// We only need the username part.
		parts := strings.SplitN(line, ":", 2)
		if len(parts) > 0 && parts[0] != "" {
			users = append(users, parts[0])
		}
	}

	if err := scanner.Err(); err != nil {
		return users, errors.Wrap(err, "failed to scan pdbedit output")
	}

	tlog.Debug("Listed Samba users successfully", "count", len(users))

	return users, nil
}

func NormalizeUsernameForUnixSamba(username string) string {
	trimmed := strings.TrimSpace(username)
	return strings.ReplaceAll(trimmed, " ", "")
}
