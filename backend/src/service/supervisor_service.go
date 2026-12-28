package service

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"gitlab.com/tozd/go/errors"
	"go.uber.org/fx"
	"gorm.io/gorm"

	"github.com/dianlight/srat/converter"
	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/homeassistant/mount"
	"github.com/dianlight/srat/service/volume"
	"github.com/dianlight/tlog"
)

var _supervisor_api_mutex sync.Mutex

// supervisorMountTargetNotEmptyErrorKey is the supervisor error_key returned
// when a mount target already holds leftover data (issue #1358).
const supervisorMountTargetNotEmptyErrorKey = "mount_target_not_empty_error"

// supervisorMountActivationErrorKey is the supervisor error_key returned when
// the host is reachable but the mount cannot be activated (SRAT-BACKEND-2). No
// mount exists in that case, so no stale-mount removal is appropriate.
const supervisorMountActivationErrorKey = "mount_activation_error"

// supervisorMountPasswordRedacted replaces the SMB password in serialized
// mount payloads that are logged at Error level and forwarded to Sentry.
const supervisorMountPasswordRedacted = "[REDACTED]"

// supervisorShutdownMessage is the explicit Supervisor error returned with
// HTTP 400 once the Supervisor has entered the shutdown state
// (SRAT-BACKEND-H). During HA shutdown HACoreReady may still be true while
// the Supervisor already rejects every request with this message.
const supervisorShutdownMessage = "System is not ready with state: shutdown"

// errSupervisorShutdown is wrapped by NetworkGetAllMounted when the
// Supervisor reports the shutdown state. Internal callers downgrade only
// this sentinel to a warning/no-op so addon stop does not spam Sentry,
// while every other Supervisor error keeps propagating.
var errSupervisorShutdown = errors.Base("Supervisor is shutting down")

// isSupervisorShutdownError reports whether a Supervisor response is the
// explicit shutdown-state rejection. Only HTTP 400 carrying the shutdown
// message qualifies; unrelated 400s must keep surfacing as errors.
func isSupervisorShutdownError(statusCode int, body []byte) bool {
	return statusCode == 400 && strings.Contains(string(body), supervisorShutdownMessage)
}

var supervisorMountTargetPathRe = regexp.MustCompile(`/data/\S+`)

// parseSupervisorMountError extracts the error key and message from a
// supervisor error body, accepting the snake_case and camelCase field names
// used by different supervisor versions.
func parseSupervisorMountError(body []byte) (errorKey, message string) {
	var payload struct {
		ErrorKey    string `json:"error_key"`
		ErrorKeyAlt string `json:"errorKey"`
		Message     string `json:"message"`
		MessageAlt  string `json:"msg"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return "", ""
	}
	errorKey = payload.ErrorKey
	if errorKey == "" {
		errorKey = payload.ErrorKeyAlt
	}
	message = payload.Message
	if message == "" {
		message = payload.MessageAlt
	}
	return errorKey, message
}

// supervisorMountTargetNotEmptyProblemKey returns the stable per-share problem
// key for the leftover-data-at-target condition so ignores and dismissals stay
// scoped to the affected share.
func supervisorMountTargetNotEmptyProblemKey(mountName string) string {
	return "supervisor_mount_target_not_empty_" + mountName
}

// supervisorMountActivationProblemKey returns the stable per-share problem key
// for an unreachable mount host.
func supervisorMountActivationProblemKey(mountName string) string {
	return "supervisor_mount_activation_" + mountName
}

// parseSupervisorMountTargetNotEmpty inspects a supervisor error body for the
// mount_target_not_empty_error key. It returns the leftover-data target path
// extracted from the message, or an empty path with true when the key matches
// but no path could be parsed.
func parseSupervisorMountTargetNotEmpty(body []byte) (string, bool) {
	errorKey, message := parseSupervisorMountError(body)
	if errorKey != supervisorMountTargetNotEmptyErrorKey {
		return "", false
	}
	path := supervisorMountTargetPathRe.FindString(message)
	path = strings.TrimRight(path, ".,;:\"'")
	return path, true
}

// isSupervisorMountActivationError reports whether the supervisor rejected a
// mount with mount_activation_error. The host is reachable but the mount was
// never created, so there is no stale mount to remove.
func isSupervisorMountActivationError(body []byte) bool {
	errorKey, _ := parseSupervisorMountError(body)
	return errorKey == supervisorMountActivationErrorKey
}

// marshalSupervisorMountRedacted serializes a supervisor mount for error
// messages. The SMB password is replaced because these strings are logged at
// Error level and forwarded verbatim to Sentry.
func marshalSupervisorMountRedacted(mnt mount.Mount) string {
	safe := mnt
	if safe.Password != nil {
		redacted := supervisorMountPasswordRedacted
		safe.Password = &redacted
	}
	payload, err := json.Marshal(safe)
	if err != nil {
		return "[unserializable mount]"
	}
	return string(payload)
}

type SupervisorServiceInterface interface {
	NetworkMountShare(ctx context.Context, share dto.SharedResource) errors.E
	NetworkUnmountShare(ctx context.Context, shareName string) errors.E
	NetworkGetAllMounted(ctx context.Context) (mounts map[string]mount.Mount, err errors.E)
	NetworkMountAllShares(ctx context.Context) errors.E
	NetworkUnmountAllShares(ctx context.Context) errors.E
	// CreateDiskMount provisions a local disk as a Home Assistant "disk"
	// mount and returns the Supervisor mount name and user path.
	CreateDiskMount(ctx context.Context, req dto.HAMountBackendRequest) (mountName string, userPath string, err errors.E)
	// RemoveDiskMount removes a Home Assistant mount by name.
	RemoveDiskMount(ctx context.Context, mountName string) errors.E
}

type SupervisorService struct {
	//prop_repo repository.PropertyRepositoryInterface
	//apiContext       context.Context
	apiContextCancel   context.CancelFunc
	mount_client       mount.ClientWithResponsesInterface
	state              *dto.ContextState
	share_service      ShareServiceInterface
	dirty_data_service DirtyDataServiceInterface
	settingService     SettingServiceInterface
	problemService     ProblemServiceInterface
	eventBus           events.EventBusInterface
	disks              *dto.DiskMap
}

type SupervisorServiceParams struct {
	fx.In
	ApiContext       context.Context
	ApiContextCancel context.CancelFunc
	MountClient      mount.ClientWithResponsesInterface `optional:"true"`
	//PropertyRepo     repository.PropertyRepositoryInterface
	State            *dto.ContextState
	ShareService     ShareServiceInterface
	DirtyDataService DirtyDataServiceInterface
	SettingService   SettingServiceInterface
	ProblemService   ProblemServiceInterface `optional:"true"`
	EventBus         events.EventBusInterface
	Disks            *dto.DiskMap `optional:"true"`
}

func NewSupervisorService(lc fx.Lifecycle, in SupervisorServiceParams) SupervisorServiceInterface {
	p := &SupervisorService{}
	//p.apiContext = in.ApiContext
	p.dirty_data_service = in.DirtyDataService
	p.apiContextCancel = in.ApiContextCancel
	p.mount_client = in.MountClient
	//p.prop_repo = in.PropertyRepo
	p.state = in.State
	p.share_service = in.ShareService
	p.settingService = in.SettingService
	p.problemService = in.ProblemService
	p.eventBus = in.EventBus
	p.disks = in.Disks
	unsubscribe := make([]func(), 3)
	unsubscribe[0] = p.eventBus.OnServerProccess(func(ctx context.Context, event events.ServerProcessEvent) errors.E {
		slog.DebugContext(ctx, "SupervisorService received ServerProcess event", "tracker", event.DataDirtyTracker)
		if event.Type == events.EventTypes.CLEAN {
			err := p.NetworkMountAllShares(ctx)
			if err != nil {
				slog.ErrorContext(ctx, "Error mounting HA storage shares", "err", err)
				p.eventBus.EmitHomeAssistant(events.HomeAssistantEvent{
					Type: events.EventTypes.ERROR,
					Error: &dto.ErrorDataModel{
						Title:  "Error mounting HA storage shares",
						Detail: err.Error(),
					},
				})
				return err
			}
		}
		return nil
	})
	unsubscribe[1] = p.eventBus.OnHomeAssistant(func(ctx context.Context, event events.HomeAssistantEvent) errors.E {
		if event.Type == events.EventTypes.START && p.dirty_data_service.IsClean() {
			err := p.NetworkMountAllShares(ctx)
			if err != nil {
				slog.ErrorContext(ctx, "Error mounting HA storage shares", "err", err)
				p.eventBus.EmitHomeAssistant(events.HomeAssistantEvent{
					Type: events.EventTypes.ERROR,
					Error: &dto.ErrorDataModel{
						Title:  "Error mounting HA storage shares",
						Detail: err.Error(),
					},
				})
				return err
			}
		}
		return nil
	})
	unsubscribe[2] = p.eventBus.OnShare(func(ctx context.Context, event events.ShareEvent) errors.E {
		if event.Type == events.EventTypes.REMOVE {
			err := p.NetworkUnmountShare(ctx, event.Share.Name)
			if err != nil {
				slog.ErrorContext(ctx, "Error unmounting share from ha_supervisor", "share", event.Share.Name, "err", err)
				p.eventBus.EmitHomeAssistant(events.HomeAssistantEvent{
					Type: events.EventTypes.ERROR,
					Error: &dto.ErrorDataModel{
						Title:  "Error unmounting share from ha_supervisor",
						Detail: err.Error(),
					},
				})
				return err
			}
		} else if event.Type == events.EventTypes.UPDATE &&
			(event.Share.Disabled != nil && *event.Share.Disabled) {
			err := p.NetworkUnmountShare(ctx, event.Share.Name)
			if err != nil {
				slog.ErrorContext(ctx, "Error unmounting share from ha_supervisor", "share", event.Share.Name, "err", err)
				p.eventBus.EmitHomeAssistant(events.HomeAssistantEvent{
					Type: events.EventTypes.ERROR,
					Error: &dto.ErrorDataModel{
						Title:  "Error unmounting share from ha_supervisor",
						Detail: err.Error(),
					},
				})
				return err
			}
		} else if event.Type == events.EventTypes.UPDATE &&
			(event.Share.Usage == dto.UsageAsInternal ||
				event.Share.Usage == dto.UsageAsNone) {
			err := p.NetworkUnmountShare(ctx, event.Share.Name)
			if err != nil {
				slog.ErrorContext(ctx, "Error unmounting share from ha_supervisor", "share", event.Share.Name, "err", err)
				p.eventBus.EmitHomeAssistant(events.HomeAssistantEvent{
					Type: events.EventTypes.ERROR,
					Error: &dto.ErrorDataModel{
						Title:  "Error unmounting share from ha_supervisor",
						Detail: err.Error(),
					},
				})
				return err
			}
		}
		/*
			err := p.NetworkMountAllShares(ctx)
			if err != nil {
				slog.ErrorContext(ctx, "Error mounting HA storage shares", "err", err)
				return err
			}
		*/
		return nil
	})

	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			serviceStart := time.Now()
			tlog.TraceContext(ctx, "=== SERVICE INIT: SupervisorService Starting ===")
			defer func() {
				tlog.TraceContext(ctx, "=== SERVICE INIT: SupervisorService Complete ===", "duration", time.Since(serviceStart))
			}()
			tlog.DebugContext(ctx, "Starting Supervisor Service")
			return nil
		},
		OnStop: func(ctx context.Context) error {
			tlog.DebugContext(ctx, "Stopping Supervisor Service")
			for _, unsub := range unsubscribe {
				unsub()
			}
			if err := p.NetworkUnmountAllShares(ctx); err != nil {
				slog.WarnContext(ctx, "Error while unmounting shares on supervisor stop", "error", err)
			}
			return nil
		},
	})
	return p
}

func (self *SupervisorService) NetworkGetAllMounted(ctx context.Context) (mounts map[string]mount.Mount, err errors.E) {
	_supervisor_api_mutex.Lock()
	defer _supervisor_api_mutex.Unlock()
	if !self.state.HACoreReady {
		return nil, errors.Errorf("HA Core is not ready")
	}

	if self.state.SupervisorURL != "demo" {
		resp, err := self.mount_client.GetMountsWithResponse(ctx)
		if err != nil {
			return nil, errors.Errorf("Error getting mounts from ha_supervisor: %w", err)
		}
		if resp == nil {
			return nil, errors.Errorf("Error getting mounts from ha_supervisor: response is nil")
		}
		if resp.StatusCode() != 200 {
			if isSupervisorShutdownError(resp.StatusCode(), resp.Body) {
				slog.WarnContext(ctx, "Supervisor is shutting down, skipping mount lookup", "status_code", resp.StatusCode())
				return nil, errors.WithMessagef(errSupervisorShutdown, "Error getting mounts from ha_supervisor: %d %s", resp.StatusCode(), string(resp.Body))
			}
			return nil, errors.Errorf("Error getting mounts from ha_supervisor: %d %#v", resp.StatusCode(), string(resp.Body))
		}
		mounts = make(map[string]mount.Mount) // Initialize the map
		for _, mnt := range *resp.JSON200.Data.Mounts {
			if mnt.Server == nil || *mnt.Server != self.state.AddonIpAddress {
				continue
			}
			if mnt.Name == nil {
				// A mount without a name cannot be updated or removed later:
				// skip it instead of dereferencing a nil pointer.
				slog.WarnContext(ctx, "Skipping Supervisor mount with nil name", "server", *mnt.Server)
				continue
			}
			mounts[*mnt.Name] = mnt // Populate the map
		}
	}
	return mounts, nil
}

func (self *SupervisorService) NetworkMountShare(ctx context.Context, share dto.SharedResource) errors.E {
	if share.MountPointData != nil && (share.MountPointData.IsHAMounted || volume.IsHAManagedMountPath(share.MountPointData.Path)) {
		slog.DebugContext(ctx, "Skipping HA mount for share on an HA-managed volume", "share", share.Name)
		return nil
	}
	if share.Status != nil && share.Status.IsHAMounted {
		slog.DebugContext(ctx, "Skipping HA mount for share on an HA-managed volume", "share", share.Name)
		return nil
	}
	return self.networkMountShareWithRetry(ctx, share, 3)
}

// sanitizeSupervisorMountName maps SRAT share names to HA Supervisor mount names.
// Supervisor validates mount name against ^[A-Za-z0-9_]+$ (issue #1299) while SRAT
// allows hyphens. Only Name is sanitized; Share keeps the raw SMB name.
func sanitizeSupervisorMountName(name string) string {
	return strings.ReplaceAll(name, "-", "_")
}

// supervisorMountNeedsUpdate reports whether an existing Supervisor mount must
// be updated or recreated. Supervisor mount objects are partial: State, Type and
// Path are pointers, and a nil value must never be dereferenced (SRAT-BACKEND-S).
// A malformed mount is never treated as active or matching: it is logged and
// updated with the full payload.
func supervisorMountNeedsUpdate(ctx context.Context, share dto.SharedResource, rmount *mount.Mount, useNfs, nfsWanted bool) bool {
	if rmount.State == nil || rmount.Type == nil {
		slog.WarnContext(ctx, "Supervisor mount has nil State or Type; treating it as needing update",
			"share", share.Name,
			"mount", sanitizeSupervisorMountName(share.Name),
			"state_nil", rmount.State == nil,
			"type_nil", rmount.Type == nil)
		return true
	}
	if *rmount.State != "active" {
		return true
	}
	mountType := *rmount.Type
	if useNfs && mountType == "cifs" {
		return true
	}
	if !useNfs && mountType == "nfs" {
		return true
	}
	// A changed subfolder (issue #184) changes the export behind an active NFS
	// mount: remount the new folder.
	return nfsWanted && mountType == "nfs" && (rmount.Path == nil || *rmount.Path != haNFSMountPath(share))
}

func (self *SupervisorService) networkMountShareWithRetry(ctx context.Context, share dto.SharedResource, retries int) errors.E {

	if retries <= 0 {
		return errors.Errorf("Exceeded maximum retries to mount share %s", share.Name)
	}

	if !self.state.HACoreReady {
		return errors.Errorf("HA Core is not ready")
	}

	mounts, err := self.NetworkGetAllMounted(ctx)
	if err != nil {
		if errors.Is(err, errSupervisorShutdown) {
			slog.WarnContext(ctx, "Supervisor is shutting down, skipping mount", "share", share.Name)
			return nil
		}
		return err
	}
	conv := converter.HaSupervisorToDtoImpl{}

	mountUsername := new("_ha_mount_user_")
	setting, err := self.settingService.Load()
	if err != nil {
		return errors.Errorf("Error getting password for mount %s from ha_supervisor: %w", share.Name, err)
	}
	mountPassword := setting.HASmbPassword.Expose()
	useNfs := setting.HAUseNFS
	if useNfs == nil {
		return errors.Errorf("Error getting HAUseNFS setting from ha_supervisor: value is nil")
	}

	rmount, ok := mounts[sanitizeSupervisorMountName(share.Name)]
	enrichSharePartitionFromCache(&share, self.disks, self.haNativeStorageMode())
	nfsWanted := *useNfs && isShareNFSExportable(ctx, share)
	if !ok {
		// new mount
		rmount = mount.Mount{}
		if err := conv.SharedResourceToMount(share, &rmount); err != nil {
			return errors.Wrap(err, "failed converting share to HA mount payload")
		}
		sanitized := sanitizeSupervisorMountName(share.Name)
		rmount.Name = &sanitized
		rmount.Share = &share.Name
		rmount.Server = &self.state.AddonIpAddress

		if nfsWanted {
			nfsPath := haNFSMountPath(share)
			rmount.Type = new(mount.MountType("nfs"))
			rmount.Path = &nfsPath
			rmount.Username = nil
			rmount.Password = nil
		} else {
			rmount.Type = new(mount.MountType("cifs"))
			rmount.Username = mountUsername
			rmount.Password = &mountPassword
		}

		resp, err := self.mount_client.CreateMountWithResponse(ctx, rmount)
		if err != nil {
			return errors.Errorf("Error creating mount %s from ha_supervisor: %w", share.Name, err)
		}
		if resp.StatusCode() != 200 {
			// If we get a 400 error, it might be because a stale systemd unit exists
			// Try to remove it and retry the mount creation
			if resp.StatusCode() == 400 {
				// Leftover data at the target path (issue #1358) is never
				// touched: warn, raise a notice naming the path and stop
				// without an error so RESTARTs do not spam Sentry. The full
				// mount request (with password) is deliberately not logged.
				if targetPath, ok := parseSupervisorMountTargetNotEmpty(resp.Body); ok {
					self.handleSupervisorMountTargetNotEmpty(ctx, sanitized, share.Name, targetPath)
					return nil
				}
				// An unreachable host (SRAT-BACKEND-2) never created a mount,
				// so there is no stale unit to remove. Warn and notify only.
				if isSupervisorMountActivationError(resp.Body) {
					_, message := parseSupervisorMountError(resp.Body)
					self.handleSupervisorMountActivationError(ctx, *rmount.Name, share.Name, message)
					return nil
				}
				// Attempt to remove the potentially stale mount
				removeResp, removeErr := self.mount_client.RemoveMountWithResponse(ctx, sanitizeSupervisorMountName(share.Name))
				if removeErr == nil && removeResp.StatusCode() == 200 {
					// Successfully removed, retry creation
					retryResp, retryErr := self.mount_client.CreateMountWithResponse(ctx, rmount)
					if retryErr != nil {
						return errors.Errorf("Error creating mount %s from ha_supervisor after retry: %w", share.Name, retryErr)
					}
					if retryResp.StatusCode() == 200 {
						// Success on retry
						self.dismissSupervisorMountProblems(ctx, sanitized)
						return nil
					}
					if targetPath, ok := parseSupervisorMountTargetNotEmpty(retryResp.Body); ok {
						self.handleSupervisorMountTargetNotEmpty(ctx, sanitized, share.Name, targetPath)
						return nil
					}
					if isSupervisorMountActivationError(retryResp.Body) {
						_, message := parseSupervisorMountError(retryResp.Body)
						self.handleSupervisorMountActivationError(ctx, *rmount.Name, share.Name, message)
						return nil
					}
					// Retry also failed
					rjson := marshalSupervisorMountRedacted(rmount)
					return errors.Errorf("Error creating mount %s from ha_supervisor after removing stale mount: %d \nReq:%#v\nResp:%#v", sanitized, retryResp.StatusCode(), rjson, string(retryResp.Body))
				}
			}
			// Original error or retry strategy didn't work
			rjson := marshalSupervisorMountRedacted(rmount)
			return errors.Errorf("Error creating mount %s from ha_supervisor: %d \nReq:%#v\nResp:%#v", sanitized, resp.StatusCode(), rjson, string(resp.Body))
		}
		self.dismissSupervisorMountProblems(ctx, sanitized)
		return nil
	} else if supervisorMountNeedsUpdate(ctx, share, &rmount, *useNfs, nfsWanted) {
		if err := conv.SharedResourceToMount(share, &rmount); err != nil {
			return errors.Wrap(err, "failed converting share to HA mount update payload")
		}
		mountName := sanitizeSupervisorMountName(share.Name)
		rmount.Name = &mountName
		rmount.Share = &share.Name
		if nfsWanted {
			nfsPath := haNFSMountPath(share)
			rmount.Type = new(mount.MountType("nfs"))
			rmount.Path = &nfsPath
			rmount.Username = nil
			rmount.Password = nil
		} else {
			rmount.Type = new(mount.MountType("cifs"))
			rmount.Username = mountUsername
			rmount.Password = &mountPassword
		}
		resp, err := self.mount_client.UpdateMountWithResponse(ctx, mountName, rmount)
		if err != nil {
			return errors.Errorf("Error updating mount %s from ha_supervisor: %w", mountName, err)
		}
		if resp.StatusCode() != 200 {
			// If we get a 400 error, it might be because the systemd unit is in a stale state
			// Try to remove it and recreate the mount (similar to create path)
			if resp.StatusCode() == 400 {
				// Same leftover-data policy as the create path (issue #1358):
				// never touch the data, warn plus notice, no error, no
				// password-bearing request logging.
				if targetPath, ok := parseSupervisorMountTargetNotEmpty(resp.Body); ok {
					self.handleSupervisorMountTargetNotEmpty(ctx, mountName, share.Name, targetPath)
					return nil
				}
				// Same unreachable-host policy as create (SRAT-BACKEND-2):
				// an activation error is expected and must not trigger a
				// stale-mount removal or an Error-level Sentry report.
				if isSupervisorMountActivationError(resp.Body) {
					_, message := parseSupervisorMountError(resp.Body)
					self.handleSupervisorMountActivationError(ctx, mountName, share.Name, message)
					return nil
				}
				// Attempt to remove the potentially stale mount
				removeResp, removeErr := self.mount_client.RemoveMountWithResponse(ctx, mountName)
				if removeErr == nil && removeResp.StatusCode() == 200 {
					return self.networkMountShareWithRetry(ctx, share, retries-1)
				}
			}
			// Original error or retry strategy didn't work
			return errors.Errorf("Error updating mount %s from ha_supervisor: %d %#v", mountName, resp.StatusCode(), string(resp.Body))
		}
		self.dismissSupervisorMountProblems(ctx, mountName)
	}
	self.dismissSupervisorMountProblems(ctx, sanitizeSupervisorMountName(share.Name))
	return nil
}

// handleSupervisorMountTargetNotEmpty downgrades the leftover-data-at-target
// condition (issue #1358) from a per-restart error to a warning plus a
// ProblemService notice naming the exact path. It never moves, removes or
// otherwise touches the leftover data, never logs the mount request with its
// password, and returns nothing so callers surface no error (Warn-level logs
// do not reach Sentry, unlike Error-level ones).
func (self *SupervisorService) handleSupervisorMountTargetNotEmpty(ctx context.Context, mountName, shareName, targetPath string) {
	if targetPath == "" {
		targetPath = "/data/share/" + mountName
	}
	slog.WarnContext(ctx, "Supervisor mount blocked by leftover data at target; manual move required",
		"share", shareName,
		"mount", mountName,
		"target_path", targetPath,
		"error_key", supervisorMountTargetNotEmptyErrorKey)
	if self.problemService == nil {
		return
	}
	problemKey := supervisorMountTargetNotEmptyProblemKey(mountName)
	if existing, err := self.problemService.Get(problemKey); err == nil && existing != nil && existing.Ignored {
		// Permanent ignore: never raise again until dismissed/re-enabled.
		return
	}
	lastError := supervisorMountTargetNotEmptyErrorKey + ": leftover data at " + targetPath
	_, err := self.problemService.Upsert(&dto.Problem{
		ProblemKey: problemKey,
		Title:      "Supervisor mount blocked by leftover data",
		Description: fmt.Sprintf("Cannot mount share %q because leftover data already exists at %s. "+
			"Move it away first, then retry (restart the addon or re-save the share). "+
			"SRAT will never move or delete this data automatically.", shareName, targetPath),
		Severity:                dto.ProblemSeverities.PROBLEMSEVERITYWARNING,
		Status:                  dto.ProblemLifecycleStatuses.PROBLEMLIFECYCLESTATUSCREATED,
		TranslationKey:          problemKey,
		TranslationPlaceholders: map[string]string{"share": shareName, "target_path": targetPath},
		Data: map[string]any{
			"share":       shareName,
			"mount_name":  mountName,
			"target_path": targetPath,
			"error_key":   supervisorMountTargetNotEmptyErrorKey,
		},
		LastError:    &lastError,
		IsFixable:    false,
		IsPersistent: true,
	})
	if err != nil {
		slog.DebugContext(ctx, "Could not upsert mount-target problem", "problem_key", problemKey, "error", err)
	}
}

// dismissSupervisorMountTargetNotEmpty clears the leftover-data notice
// best-effort once a mount succeeds again. Missing rows are expected after
// manual dismissal and are ignored.
func (self *SupervisorService) dismissSupervisorMountTargetNotEmpty(ctx context.Context, mountName string) {
	if self.problemService == nil {
		return
	}
	problemKey := supervisorMountTargetNotEmptyProblemKey(mountName)
	if err := self.problemService.Dismiss(problemKey); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		slog.DebugContext(ctx, "Could not dismiss stale mount-target problem", "problem_key", problemKey, "error", err)
	}
}

// handleSupervisorMountActivationError downgrades an expected
// mount_activation_error (unreachable host, SRAT-BACKEND-2) from an Error-level
// exception to a warning plus a ProblemService notice. No mount was created,
// so no stale-mount removal is attempted and the password-bearing request is
// never logged. Warn-level logs do not reach Sentry, unlike Error-level ones.
func (self *SupervisorService) handleSupervisorMountActivationError(ctx context.Context, mountName, shareName, message string) {
	if message == "" {
		message = "Mount " + shareName + " is not reachable. Check the Supervisor logs for details"
	}
	slog.WarnContext(ctx, "Supervisor mount not reachable; activation failed",
		"share", shareName,
		"mount", mountName,
		"error_key", supervisorMountActivationErrorKey,
		"message", message)
	if self.problemService == nil {
		return
	}
	problemKey := supervisorMountActivationProblemKey(mountName)
	if existing, err := self.problemService.Get(problemKey); err == nil && existing != nil && existing.Ignored {
		return
	}
	lastError := supervisorMountActivationErrorKey + ": " + message
	_, err := self.problemService.Upsert(&dto.Problem{
		ProblemKey: problemKey,
		Title:      "Supervisor mount not reachable",
		Description: fmt.Sprintf("Share %q could not be activated because the host is not reachable: %s. "+
			"Check the Supervisor logs for details; SRAT will retry automatically.", shareName, message),
		Severity:                dto.ProblemSeverities.PROBLEMSEVERITYWARNING,
		Status:                  dto.ProblemLifecycleStatuses.PROBLEMLIFECYCLESTATUSCREATED,
		TranslationKey:          problemKey,
		TranslationPlaceholders: map[string]string{"share": shareName, "message": message},
		Data: map[string]any{
			"share":      shareName,
			"mount_name": mountName,
			"error_key":  supervisorMountActivationErrorKey,
		},
		LastError:    &lastError,
		IsFixable:    false,
		IsPersistent: true,
	})
	if err != nil {
		slog.DebugContext(ctx, "Could not upsert mount-activation problem", "problem_key", problemKey, "error", err)
	}
}

// dismissSupervisorMountActivation clears the unreachable-host notice
// best-effort once a mount succeeds again.
func (self *SupervisorService) dismissSupervisorMountActivation(ctx context.Context, mountName string) {
	if self.problemService == nil {
		return
	}
	problemKey := supervisorMountActivationProblemKey(mountName)
	if err := self.problemService.Dismiss(problemKey); err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		slog.DebugContext(ctx, "Could not dismiss stale mount-activation problem", "problem_key", problemKey, "error", err)
	}
}

// dismissSupervisorMountProblems clears both expected mount notices on a
// successful mount so neither lingers after the condition resolves.
func (self *SupervisorService) dismissSupervisorMountProblems(ctx context.Context, mountName string) {
	self.dismissSupervisorMountTargetNotEmpty(ctx, mountName)
	self.dismissSupervisorMountActivation(ctx, mountName)
}

func (self *SupervisorService) NetworkUnmountShare(ctx context.Context, shareName string) errors.E {
	if !self.state.HACoreReady {
		return errors.Errorf("HA Core is not ready")
	}

	mounts, errE := self.NetworkGetAllMounted(ctx)
	if errE != nil {
		if errors.Is(errE, errSupervisorShutdown) {
			slog.WarnContext(ctx, "Supervisor is shutting down, skipping unmount", "share", shareName)
			return nil
		}
		return errE
	}

	name := sanitizeSupervisorMountName(shareName)
	if _, ok := mounts[name]; ok {
		// sanitized mount exists
	} else if _, ok := mounts[shareName]; ok {
		// legacy hyphenated mount exists (pre-#1299); unmount raw name
		name = shareName
	} else {
		slog.InfoContext(ctx, "Share not mounted in ha_supervisor, skipping unmount", "share", shareName)
		// not mounted
		return nil
	}

	resp, err := self.mount_client.RemoveMountWithResponse(ctx, name)
	if err != nil {
		return errors.Errorf("Error unmounting share %s from ha_supervisor: %w", shareName, err)
	}
	if resp.StatusCode() != 200 {
		return errors.Errorf("Error unmounting share %s from ha_supervisor: %d %#v", shareName, resp.StatusCode(), resp)
	}
	return nil
}

func (self *SupervisorService) NetworkMountAllShares(ctx context.Context) errors.E {
	if !self.state.HACoreReady {
		slog.InfoContext(ctx, "HA Core is not ready, skipping mountHaStorage")
		return nil
	}
	shares, err := self.share_service.ListShares()
	if err != nil {
		return errors.WithStack(err)
	}

	if self.state.AddonIpAddress != "" {
		for _, share := range shares {
			if share.Disabled != nil && *share.Disabled {
				continue
			}

			if !share.Status.IsValid {
				continue
			}
			// A share on an HA-mounted local disk is already reachable by HA;
			// mounting it back into HA would target the disk's own path.
			if share.MountPointData != nil && (share.MountPointData.IsHAMounted || volume.IsHAManagedMountPath(share.MountPointData.Path)) {
				slog.DebugContext(ctx, "Skipping HA mount for share on an HA-managed volume", "share", share.Name)
				continue
			}
			if share.Status != nil && share.Status.IsHAMounted {
				slog.DebugContext(ctx, "Skipping HA mount for share on an HA-managed volume", "share", share.Name)
				continue
			}
			switch share.Usage {
			case "media", "share", "backup":
				err = self.NetworkMountShare(ctx, share)
				if err != nil {
					slog.ErrorContext(ctx, "Mounting error", "share", share.Name, "err", err)
				}
			}
		}
		// Unmount lost shares
		err = self.networkUnmountLostShares(ctx)
		if err != nil {
			slog.ErrorContext(ctx, "Error unmounting lost shares", "err", err)
		}
	} else {
		slog.WarnContext(ctx, "Addon IP address is empty, skipping mountHaStorage")
	}
	return nil
}

func (self *SupervisorService) networkUnmountLostShares(ctx context.Context) errors.E {
	shares, err := self.share_service.ListShares()
	if err != nil {
		return errors.WithStack(err)
	}

	if self.state.HACoreReady {
		mounts, err := self.NetworkGetAllMounted(ctx)
		if err != nil {
			if errors.Is(err, errSupervisorShutdown) {
				slog.WarnContext(ctx, "Supervisor is shutting down, skipping unmount of lost shares")
				return nil
			}
			return errors.WithStack(err)
		}
		for _, share := range shares {
			if share.Disabled != nil && *share.Disabled {
				continue
			}
			switch share.Usage {
			case "media", "share", "backup":
				delete(mounts, sanitizeSupervisorMountName(share.Name))
			}
		}
		// Unmount any remaining mounts
		slog.InfoContext(ctx, "Unmounting remaining HA mounts", "count", len(mounts))
		for name := range mounts {
			err := self.NetworkUnmountShare(ctx, name)
			if err != nil {
				slog.ErrorContext(ctx, "Unmounting error", "share", name, "err", err)
			}
		}
	}
	return nil
}

func (self *SupervisorService) NetworkUnmountAllShares(ctx context.Context) (err errors.E) {
	shares, err := self.share_service.ListShares()
	if err != nil {
		return errors.WithStack(err)
	}
	for _, share := range shares {
		if share.Disabled != nil && *share.Disabled {
			continue
		}
		switch share.Usage {
		case "media", "share", "backup":
			err = self.NetworkUnmountShare(ctx, share.Name)
			if err != nil {
				slog.ErrorContext(ctx, "Unmounting error", "share", share.Name, "err", err)
			}
		}
	}
	return err
}

// haNativeStorageMode resolves the configured storage mode best-effort,
// defaulting to auto (guard on) when settings are unavailable.
func (self *SupervisorService) haNativeStorageMode() dto.HaNativeStorageMode {
	if self.settingService == nil {
		return dto.HaNativeStorageModeAuto
	}
	settings, err := self.settingService.Load()
	if err != nil || settings == nil {
		return dto.HaNativeStorageModeAuto
	}
	return settings.HaNativeStorageMode
}

// CreateDiskMount provisions a local disk as a Home Assistant "disk" mount
// through the Supervisor mount API (POST /mounts). The Supervisor owns the
// mount; the returned user path is where Home Assistant exposes it. SRAT
// records the mount name as the ownership marker so it can remove it later.
func (self *SupervisorService) CreateDiskMount(ctx context.Context, req dto.HAMountBackendRequest) (string, string, errors.E) {
	_supervisor_api_mutex.Lock()
	defer _supervisor_api_mutex.Unlock()

	if self.mount_client == nil {
		return "", "", errors.New("HA Supervisor mount client is not initialized")
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return "", "", errors.New("mount name is required")
	}
	usage := mount.MountUsage(string(req.HaUsage))
	if !usage.Valid() {
		return "", "", errors.Errorf("invalid mount usage %q", req.HaUsage)
	}
	mountType := mount.Disk
	rmount := mount.Mount{
		Name:     &name,
		Type:     &mountType,
		Usage:    &usage,
		ReadOnly: &req.ReadOnly,
	}
	if uuid := strings.TrimSpace(req.UUID); uuid != "" {
		rmount.Uuid = &uuid
	} else if device := strings.TrimSpace(req.Device); device != "" {
		rmount.Device = &device
	} else {
		return "", "", errors.New("either uuid or device is required to create a HA disk mount")
	}

	resp, err := self.mount_client.CreateMountWithResponse(ctx, rmount)
	if err != nil {
		return "", "", errors.Errorf("Error creating HA disk mount: %w", err)
	}
	if resp.StatusCode() != 200 || resp.JSON200 == nil || resp.JSON200.Data == nil {
		if targetPath, ok := parseSupervisorMountTargetNotEmpty(resp.Body); ok {
			self.handleSupervisorMountTargetNotEmpty(ctx, name, name, targetPath)
		} else if isSupervisorMountActivationError(resp.Body) {
			_, message := parseSupervisorMountError(resp.Body)
			self.handleSupervisorMountActivationError(ctx, name, name, message)
		}
		if isSupervisorShutdownError(resp.StatusCode(), resp.Body) {
			return "", "", errors.WithMessagef(errSupervisorShutdown, "Error creating HA disk mount: %d %s", resp.StatusCode(), string(resp.Body))
		}
		return "", "", errors.Errorf("Error creating HA disk mount: %d %s", resp.StatusCode(), string(resp.Body))
	}

	self.dismissSupervisorMountProblems(ctx, name)
	mountName := name
	if resp.JSON200.Data.Name != nil {
		mountName = *resp.JSON200.Data.Name
	}
	userPath := ""
	if resp.JSON200.Data.UserPath != nil {
		userPath = *resp.JSON200.Data.UserPath
	}
	slog.InfoContext(ctx, "Created HA disk mount", "name", mountName, "usage", req.HaUsage, "user_path", userPath, "read_only", req.ReadOnly)
	return mountName, userPath, nil
}

// RemoveDiskMount removes a Home Assistant mount by name (DELETE
// /mounts/{name}). A 404 is treated as success: the mount is already gone.
func (self *SupervisorService) RemoveDiskMount(ctx context.Context, mountName string) errors.E {
	_supervisor_api_mutex.Lock()
	defer _supervisor_api_mutex.Unlock()

	name := strings.TrimSpace(mountName)
	if name == "" {
		return errors.New("mount name is required")
	}
	if self.mount_client == nil {
		return errors.New("HA Supervisor mount client is not initialized")
	}
	resp, err := self.mount_client.RemoveMountWithResponse(ctx, name)
	if err != nil {
		return errors.Errorf("Error removing HA mount %s: %w", name, err)
	}
	if resp.StatusCode() != 200 && resp.StatusCode() != 404 {
		return errors.Errorf("Error removing HA mount %s: %d", name, resp.StatusCode())
	}
	self.dismissSupervisorMountProblems(ctx, name)
	slog.InfoContext(ctx, "Removed HA mount", "name", name)
	return nil
}
