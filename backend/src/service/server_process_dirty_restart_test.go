package service

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/internal/commandexec"
	"github.com/ovechkin-dm/mockio/v2/mock"
	"github.com/stretchr/testify/require"
	"gitlab.com/tozd/go/errors"
)

// restartReporterStub records the outcomes reported to DirtyDataService.
type restartReporterStub struct {
	reported []error
}

func (r *restartReporterStub) RestartFinished(err error) { r.reported = append(r.reported, err) }
func (r *restartReporterStub) GetDirtyDataTracker() dto.DataDirtyTracker {
	return dto.DataDirtyTracker{}
}
func (r *restartReporterStub) ResetDirtyDataTracker() {}
func (r *restartReporterStub) IsTimerRunning() bool   { return false }
func (r *restartReporterStub) IsClean() bool          { return true }

// TestS6WaitCommandsAreBounded ensures every s6-svc command that waits for a
// service state also carries -T. An unbounded readiness wait is what turned a
// stuck Samba restart into an endless restart loop (hassio-addons#840):
// s6-svc -rwR blocks until smbd reports ready, which may be never.
func TestS6WaitCommandsAreBounded(t *testing.T) {
	for name, cfg := range serviceConfigMap {
		commands := map[string][]string{
			"start": cfg.StartCommand,
			"hard":  cfg.HardResetCommand,
		}
		for label, cmd := range commands {
			waits := slices.ContainsFunc(cmd, func(arg string) bool {
				return strings.HasPrefix(arg, "-") && strings.Contains(arg, "w")
			})
			if !waits {
				continue
			}
			idx := slices.Index(cmd, "-T")
			require.Greater(t, idx, -1, "%s %s command must carry -T: %v", name, label, cmd)
			require.Less(t, idx+1, len(cmd), "%s %s command has a dangling -T", name, label)
			ms, err := strconv.Atoi(cmd[idx+1])
			require.NoError(t, err, "%s %s command has a non-numeric -T value", name, label)
			require.Positive(t, ms, "%s %s command must bound its wait", name, label)
		}
	}
}

// TestRestartFromDirtyEventReportsFailure: the restart pipeline must report a
// failure back to DirtyDataService, otherwise the tracker never clears and
// Samba is restarted forever (#840).
func TestRestartFromDirtyEventReportsFailure(t *testing.T) {
	ctrl := mock.NewMockController(t)
	setting := mock.Mock[SettingServiceInterface](ctrl)
	mock.When(setting.Load()).ThenReturn(nil, errors.New("database unavailable"))

	dirty := &restartReporterStub{}
	server := &ServerService{setting_service: setting, dirty_data: dirty}

	err := server.restartFromDirtyEvent(context.Background(), dto.DataDirtyTracker{Settings: true})

	require.Error(t, err)
	require.Len(t, dirty.reported, 1)
	require.ErrorContains(t, dirty.reported[0], "database unavailable")
}

// TestRestartFromDirtyEventWithoutDirtyService: the pipeline still works (and
// reports nothing) when DirtyDataService is not wired.
func TestRestartFromDirtyEventWithoutDirtyService(t *testing.T) {
	ctrl := mock.NewMockController(t)
	setting := mock.Mock[SettingServiceInterface](ctrl)
	mock.When(setting.Load()).ThenReturn(nil, errors.New("database unavailable"))

	server := &ServerService{setting_service: setting}

	err := server.restartFromDirtyEvent(context.Background(), dto.DataDirtyTracker{Settings: true})

	require.Error(t, err)
}

// TestRestartFromDirtyEventReportsSuccess drives the whole pipeline with
// mocked dependencies and verifies that success is reported so the tracker
// can be cleared (#840).
func TestRestartFromDirtyEventReportsSuccess(t *testing.T) {
	ctrl := mock.NewMockController(t)
	setting := mock.Mock[SettingServiceInterface](ctrl)
	users := mock.Mock[UserServiceInterface](ctrl)
	shares := mock.Mock[ShareServiceInterface](ctrl)
	runner := mock.Mock[commandexec.Executor](ctrl)
	eventBus := mock.Mock[events.EventBusInterface](ctrl)

	template, err := os.ReadFile("../templates/smb.gtpl")
	require.NoError(t, err)

	state := &dto.ContextState{
		Template:        template,
		SambaConfigFile: filepath.Join(t.TempDir(), "smb.conf"),
		// ProtectedMode skips writing the system-wide smbusers file.
		ProtectedMode: true,
	}

	mock.When(setting.Load()).ThenReturn(&dto.Settings{HAUseNFS: new(false), Hostname: "test-host"}, nil)
	mock.When(users.ListUsers()).ThenReturn([]dto.User{}, nil)
	mock.When(shares.ListShares()).ThenReturn([]dto.SharedResource{}, nil)
	mock.When(runner.Execute(
		mock.AnyContext(), mock.Any[string](), mock.Any[string](),
		mock.Any[string](), mock.Any[string](), mock.Any[string](),
	)).ThenReturn(dto.CommandExecutionSnapshot{}, nil)

	dirty := &restartReporterStub{}
	server := &ServerService{
		ctx:             context.Background(),
		state:           state,
		setting_service: setting,
		user_service:    users,
		share_service:   shares,
		commandRunner:   runner,
		eventBus:        eventBus,
		dirty_data:      dirty,
	}

	errE := server.restartFromDirtyEvent(context.Background(), dto.DataDirtyTracker{Shares: true, Settings: true})

	require.NoError(t, errE)
	require.Len(t, dirty.reported, 1)
	require.NoError(t, dirty.reported[0])
}

// TestRestartFromDirtyEventReportsPanic: a panic inside the pipeline is still
// reported as a failure before it propagates, so the tracker is never assumed
// clean.
func TestRestartFromDirtyEventReportsPanic(t *testing.T) {
	ctrl := mock.NewMockController(t)
	setting := mock.Mock[SettingServiceInterface](ctrl)
	mock.When(setting.Load()).ThenAnswer(func(_ []any) []any { panic("boom") })

	dirty := &restartReporterStub{}
	server := &ServerService{setting_service: setting, dirty_data: dirty}

	require.Panics(t, func() {
		_ = server.restartFromDirtyEvent(context.Background(), dto.DataDirtyTracker{Settings: true})
	})
	require.Len(t, dirty.reported, 1)
	require.ErrorContains(t, dirty.reported[0], "panic during Samba restart")
}
