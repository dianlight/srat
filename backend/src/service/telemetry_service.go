package service

import (
	"context"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	sentry "github.com/getsentry/sentry-go"
	"gitlab.com/tozd/go/errors"
	"go.uber.org/fx"
	"golang.org/x/time/rate"

	"github.com/dianlight/srat/config"
	"github.com/dianlight/srat/dto"
	"github.com/dianlight/srat/events"
	"github.com/dianlight/srat/internal/urlutil"
	"github.com/dianlight/tlog"
)

// skipSentryFlushForTest disables sentry.Flush() in tests to avoid blocking.
var skipSentryFlushForTest bool

// unauthorizedAccessMessage is the routine 401 log that must never reach Sentry.
// It is high volume and low actionability (LAN/misconfigured reverse paths).
const unauthorizedAccessMessage = "Unauthorized access from"

// protectedModeMessage is the expected Protected-mode mount guard (#1340).
// Automount attempts while Protected mode is enabled are skipped by design;
// they must never become Sentry issues.
const protectedModeMessage = "Operation not permitted in Protected mode"

// alreadyMountedMessage marks the expected already-mounted/busy skip (#1352,
// #1359). Mounting an already-mounted device or a busy target is handled
// quietly by design and must never become a Sentry issue.
const alreadyMountedMessage = "Already mounted"

func isAlreadyMountedNoise(s string) bool {
	return strings.Contains(s, alreadyMountedMessage) ||
		strings.Contains(strings.ToLower(s), "device or resource busy")
}

// isMissingBinaryNoise reports whether s describes a benign missing optional
// helper binary (e.g. xfs_admin absent from the image, #1353). Such capability
// gaps degrade gracefully and must never become Sentry issues.
func isMissingBinaryNoise(s string) bool {
	msg := strings.ToLower(s)
	return strings.Contains(msg, "executable file not found") ||
		strings.Contains(msg, "command not found") ||
		strings.Contains(msg, "not found in $path")
}

// shouldDropSentryEvent reports whether a Sentry event is routine noise that
// must be filtered before send.
func shouldDropSentryEvent(event *sentry.Event) bool {
	if event == nil {
		return false
	}
	if strings.Contains(event.Message, unauthorizedAccessMessage) {
		return true
	}
	if isMissingBinaryNoise(event.Message) {
		return true
	}
	if isAlreadyMountedNoise(event.Message) {
		return true
	}
	for _, ex := range event.Exception {
		if strings.Contains(ex.Value, unauthorizedAccessMessage) {
			return true
		}
		if isMissingBinaryNoise(ex.Value) {
			return true
		}
		if isAlreadyMountedNoise(ex.Value) {
			return true
		}
	}
	return isProtectedModeGuardOnlyEvent(event)
}

// isProtectedModeGuardOnlyEvent reports whether a Sentry event carries only
// the expected Protected-mode mount guard (#1340) and no unrelated error.
// Mixed-error events are kept so an unrelated failure is never suppressed
// alongside the guard.
func isProtectedModeGuardOnlyEvent(event *sentry.Event) bool {
	matched := strings.Contains(event.Message, protectedModeMessage)
	for _, ex := range event.Exception {
		if strings.TrimSpace(ex.Value) == "" {
			continue
		}
		if strings.Contains(ex.Value, protectedModeMessage) {
			matched = true
			continue
		}
		return false
	}
	return matched
}

// sentryBeforeSend anonymises PII, enriches stack traces and drops routine
// noise (401s, Protected-mode guard) so expected rejections never become
// Sentry issues.
func sentryBeforeSend(event *sentry.Event, hint *sentry.EventHint) *sentry.Event {
	if shouldDropSentryEvent(event) {
		return nil
	}
	// Anonymise IP address
	event.User.IPAddress = ""
	// Enhance stack traces for tozd/go/errors and pkg/errors when sentry-go
	// hasn't already extracted one.
	if hint != nil && hint.OriginalException != nil && len(event.Exception) > 0 {
		ex := &event.Exception[0]
		if ex.Stacktrace == nil {
			ex.Stacktrace = extractSentryStacktrace(hint.OriginalException)
		}
	}
	return event
}

// TelemetryServiceInterface defines the interface for telemetry services
type TelemetryServiceInterface interface {
	// Configure configures the telemetry service with the given mode
	Configure(mode dto.TelemetryMode) errors.E
	// ReportError reports an error to the telemetry service
	ReportError(interfaces ...any) errors.E
	// ReportEvent reports a telemetry event to the service
	ReportEvent(event string, data map[string]any) errors.E
	// IsConnectedToInternet checks if internet connection is available
	IsConnectedToInternet() bool
	// Shutdown shuts down the telemetry service
	Shutdown()
}

type TelemetryService struct {
	ctx              context.Context
	mode             dto.TelemetryMode
	sentryConfigured bool
	sentryMu         sync.Mutex // Protect Configure re-entrance
	accessToken      string     // Sentry DSN
	environment      string
	version          string

	settingService SettingServiceInterface
	haroot         HaRootServiceInterface

	// tlog callback management
	tlogErrorCallbackID string
	tlogFatalCallbackID string

	// Limiter
	errorSessionLimiter *rate.Sometimes

	// testTransport is injected by tests to capture Sentry events without real HTTP calls.
	testTransport sentry.Transport
}

// SetTestTransport injects a custom Sentry transport for unit tests. FOR TESTING ONLY.
func (ts *TelemetryService) SetTestTransport(t sentry.Transport) {
	ts.testTransport = t
}

// NewTelemetryService creates a new telemetry service instance
func NewTelemetryService(lc fx.Lifecycle, Ctx context.Context,
	settingService SettingServiceInterface,
	haroot HaRootServiceInterface,
	eventBus events.EventBusInterface,
) (TelemetryServiceInterface, errors.E) {
	accessToken := config.SentryDSN
	if accessToken == "" {
		accessToken = "disabled" // Use placeholder if not set at build time
	}

	// Determine environment from build version.
	environment := config.Environment()
	errorSessionLimiter := rate.Sometimes{First: 10}
	switch environment {
	case "development":
		errorSessionLimiter = rate.Sometimes{First: 2}
	case "prerelease":
		errorSessionLimiter = rate.Sometimes{First: 5}
	}

	setting, err := settingService.Load()
	if err != nil {
		slog.ErrorContext(Ctx, "Error loading settings for telemetry service", "error", err)
	}
	if setting == nil {
		setting = &dto.Settings{}
	}
	if !setting.TelemetryMode.IsValid() {
		setting.TelemetryMode = dto.TelemetryModes.TELEMETRYMODEASK
	}

	tm := &TelemetryService{
		ctx:                 Ctx,
		settingService:      settingService,
		mode:                setting.TelemetryMode,
		accessToken:         accessToken,
		environment:         environment,
		version:             config.Version,
		haroot:              haroot,
		errorSessionLimiter: &errorSessionLimiter,
	}

	unsubscribe := eventBus.OnSetting(func(ctx context.Context, event events.SettingEvent) errors.E {
		if err := tm.Configure(event.Setting.TelemetryMode); err != nil {
			slog.WarnContext(ctx, "Failed to reconfigure telemetry", "error", err)
		}
		return nil
	})

	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			if err := tm.Configure(tm.mode); err != nil {
				slog.WarnContext(ctx, "Failed to configure telemetry on start", "error", err)
			}
			return nil
		},
		OnStop: func(ctx context.Context) error {
			tm.Shutdown()
			if unsubscribe != nil {
				unsubscribe()
			}
			return nil
		},
	})

	return tm, nil
}

// Configure configures the telemetry service with the given mode
func (ts *TelemetryService) Configure(mode dto.TelemetryMode) errors.E {
	ts.sentryMu.Lock()
	defer ts.sentryMu.Unlock()

	ts.mode = mode

	// Always clear callbacks before (re)configuring
	ts.unregisterTlogCallbacks()

	if mode == dto.TelemetryModes.TELEMETRYMODEDISABLED || mode == dto.TelemetryModes.TELEMETRYMODEASK {
		if ts.sentryConfigured {
			// Disable Sentry by re-initialising with an empty DSN
			_ = sentry.Init(sentry.ClientOptions{Dsn: ""})
			ts.sentryConfigured = false
		}
		slog.InfoContext(ts.ctx, "Sentry telemetry disabled", "mode", mode.String())
		return nil
	}

	sysinfo, err := ts.haroot.GetSystemInfo()
	if err != nil {
		slog.WarnContext(ts.ctx, "Error getting system info", "error", errors.WithStack(err))
	}

	// Only initialise Sentry if mode is All or Errors and internet is available
	if (mode == dto.TelemetryModes.TELEMETRYMODEALL || mode == dto.TelemetryModes.TELEMETRYMODEERRORS) && ts.IsConnectedToInternet() {
		dsn := ts.accessToken
		if dsn == "disabled" {
			dsn = ""
		}

		opts := sentry.ClientOptions{
			Dsn:              dsn,
			Environment:      ts.environment,
			Release:          ts.version,
			ServerName:       "github.com/" + config.Repository,
			AttachStacktrace: true,
			BeforeSend:       sentryBeforeSend,
		}
		if ts.testTransport != nil {
			opts.Transport = ts.testTransport
		}
		if initErr := sentry.Init(opts); initErr != nil {
			return errors.WithStack(fmt.Errorf("sentry.Init: %w", initErr))
		}

		// Set global scope tags/user once
		sentry.ConfigureScope(func(scope *sentry.Scope) {
			scope.SetTag("arch", runtime.GOARCH)
			scope.SetTag("os", runtime.GOOS)
			scope.SetTag("version", ts.version)
			scope.SetContext("app", sentry.Context{
				"cpu": runtime.NumCPU(),
			})
			if sysinfo != nil {
				scope.SetContext("sysinfo", sentry.Context{"data": sysinfo})
				if sysinfo.MachineId != nil {
					scope.SetUser(sentry.User{ID: *sysinfo.MachineId})
				}
			}
		})

		ts.sentryConfigured = true
		slog.InfoContext(ts.ctx, "Sentry telemetry configured", "mode", mode.String(), "environment", ts.environment, "version", ts.version)

		// Register tlog callbacks for Error and Fatal levels
		ts.registerTlogCallbacks()

		// Send a test event if mode is All
		if mode == dto.TelemetryModes.TELEMETRYMODEALL {
			if err := ts.ReportEvent("telemetry_enabled", map[string]any{
				"version":     ts.version,
				"environment": ts.environment,
			}); err != nil {
				slog.WarnContext(ts.ctx, "Failed to report telemetry_enabled event", "error", err)
			}
		}
	} else {
		slog.InfoContext(ts.ctx, "Sentry telemetry disabled", "mode", mode.String(), "internet", ts.IsConnectedToInternet())
		ts.unregisterTlogCallbacks()
	}

	return nil
}

/*
ReportError reports an error to the telemetry service.

Accepts variadic arguments matching the legacy telemetry convention:

	*http.Request — attached as request context
	error         — captured as exception
	string        — captured as message (when no error present)
	map[string]any — attached as extra data
	int           — ignored (legacy skip-frames hint)
*/
func (ts *TelemetryService) ReportError(interfaces ...any) errors.E {
	if !ts.sentryConfigured {
		return nil // Silently ignore if not configured
	}

	if ts.mode == dto.TelemetryModes.TELEMETRYMODEDISABLED || ts.mode == dto.TelemetryModes.TELEMETRYMODEASK {
		return nil
	}

	// Report errors for both All and Errors modes
	if ts.mode == dto.TelemetryModes.TELEMETRYMODEALL || ts.mode == dto.TelemetryModes.TELEMETRYMODEERRORS {
		ts.errorSessionLimiter.Do(func() {
			var captureErr error
			var captureMsg string
			var req *http.Request
			extras := make(map[string]any)

			for _, iface := range interfaces {
				switch v := iface.(type) {
				case error:
					captureErr = v
				case string:
					captureMsg = v
				case *http.Request:
					req = v
				case map[string]any:
					maps.Copy(extras, v)
				}
			}

			hub := sentry.CurrentHub().Clone()
			if len(extras) > 0 {
				hub.Scope().SetContext("extra", sentry.Context(extras))
			}
			if req != nil {
				hub.Scope().SetRequest(req)
			}

			if captureErr != nil {
				hub.CaptureException(captureErr)
				slog.DebugContext(ts.ctx, "Error reported to Sentry", "error", captureErr)
			} else if captureMsg != "" {
				hub.CaptureMessage(captureMsg)
				slog.DebugContext(ts.ctx, "Message reported to Sentry", "message", captureMsg)
			}
		})
	}

	return nil
}

// ReportEvent reports a telemetry event to the service
func (ts *TelemetryService) ReportEvent(event string, data map[string]any) errors.E {
	if !ts.sentryConfigured {
		return nil // Silently ignore if not configured
	}

	// Only report events in All mode
	if ts.mode != dto.TelemetryModes.TELEMETRYMODEALL {
		return nil
	}

	// Add event type and timestamp to data
	if data == nil {
		data = make(map[string]any)
	}
	data["event_type"] = event
	data["timestamp"] = time.Now().UTC().Format(time.RFC3339)

	sentryEvent := &sentry.Event{
		Level:    sentry.LevelInfo,
		Message:  fmt.Sprintf("Event: %s", event),
		Contexts: map[string]sentry.Context{"data": sentry.Context(data)},
	}
	sentry.CaptureEvent(sentryEvent)
	slog.DebugContext(ts.ctx, "Event reported to Sentry", "event", event, "data", data)

	return nil
}

// IsConnectedToInternet checks if internet connection is available
func (ts *TelemetryService) IsConnectedToInternet() bool {
	// Create a context with timeout
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Create HTTP client with timeout
	client := &http.Client{
		Timeout: 5 * time.Second,
	}

	// Create request to test connectivity
	const sentryURL = "https://sentry.io"
	if err := urlutil.ValidateURL(sentryURL, []string{"sentry.io"}); err != nil {
		slog.DebugContext(ctx, "Untrusted connectivity URL", "url", sentryURL, "error", err)
		return false
	}

	req, err := http.NewRequestWithContext(ctx, "HEAD", sentryURL, nil)
	if err != nil {
		slog.DebugContext(ctx, "Failed to create internet connectivity request", "error", err)
		return false
	}

	// Execute request
	resp, err := client.Do(req) // #nosec G704
	if err != nil {
		slog.DebugContext(ctx, "Internet connectivity check failed", "error", err)
		return false
	}
	defer resp.Body.Close()

	// Consider successful if we get any response (even 4xx/5xx indicates connectivity)
	connected := resp.StatusCode > 0
	slog.DebugContext(ctx, "Internet connectivity check completed", "connected", connected, "status", resp.StatusCode)

	return connected
}

// Shutdown shuts down the telemetry service
func (ts *TelemetryService) Shutdown() {
	// Unregister any tlog callbacks first to prevent them from trying to use Sentry
	ts.unregisterTlogCallbacks()

	ts.sentryMu.Lock()
	defer ts.sentryMu.Unlock()

	if ts.sentryConfigured {
		if !skipSentryFlushForTest {
			sentry.Flush(2 * time.Second)
		}
		ts.sentryConfigured = false
		slog.InfoContext(ts.ctx, "Sentry telemetry service shutdown")
	}
}

// SetSkipSentryFlushForTest sets whether to skip sentry.Flush() in tests - FOR TESTING ONLY
func SetSkipSentryFlushForTest(skip bool) {
	skipSentryFlushForTest = skip
}

// extractSentryStacktrace builds a sentry.Stacktrace from pkg/errors or tozd/go/errors
// when sentry-go hasn't extracted one automatically.
func extractSentryStacktrace(err error) *sentry.Stacktrace {
	type uintptrStackTracer interface {
		StackTrace() []uintptr
	}

	// sentry-go handles pkg/errors natively; only handle tozd/go/errors ([]uintptr) here.
	if cerr, ok := err.(uintptrStackTracer); ok {
		pcs := cerr.StackTrace()
		callersFrames := runtime.CallersFrames(pcs)
		frames := make([]sentry.Frame, 0, len(pcs))
		for {
			f, more := callersFrames.Next()
			frames = append(frames, sentry.NewFrame(f))
			if !more {
				break
			}
		}
		// Sentry expects frames innermost-last; reverse from innermost-first
		for i, j := 0, len(frames)-1; i < j; i, j = i+1, j-1 {
			frames[i], frames[j] = frames[j], frames[i]
		}
		return &sentry.Stacktrace{Frames: frames}
	}

	return nil
}

// panicStackError carries the stack logged for a recovered panic so the Sentry
// SDK attaches it to the captured exception. Without it, AttachStacktrace blames
// the telemetry capture site instead of the panicking code (SRAT-BACKEND-S).
type panicStackError struct {
	err    error
	frames []runtime.Frame
}

func (e *panicStackError) Error() string { return e.err.Error() }

// Unwrap keeps the original error chain visible to Sentry and errors.Is/As.
func (e *panicStackError) Unwrap() error { return e.err }

// StackTrace is read reflectively by sentry.ExtractStacktrace (it looks for
// this exact method name). Frames are innermost first, as runtime.Callers
// returns them.
func (e *panicStackError) StackTrace() []runtime.Frame { return e.frames }

// parseGoStackFrames converts the text of a Go panic stack (debug.Stack) into
// runtime frames, innermost first. Lines that are not a function followed by a
// tab-indented file:line location are ignored, so a partial or noisy stack is
// safe to parse.
func parseGoStackFrames(stack string) []runtime.Frame {
	lines := strings.Split(stack, "\n")
	frames := make([]runtime.Frame, 0, len(lines)/2)
	for i := 0; i+1 < len(lines); i++ {
		funcLine := strings.TrimSpace(lines[i])
		locationLine := lines[i+1]
		if funcLine == "" || !strings.HasPrefix(locationLine, "\t") {
			continue
		}
		file, line, ok := parseGoStackLocation(strings.TrimSpace(locationLine))
		if !ok {
			continue
		}
		frames = append(frames, runtime.Frame{
			Function: parseGoStackFunction(funcLine),
			File:     file,
			Line:     line,
		})
		i++ // the location line belongs to this frame
	}
	return trimGoPanicFrames(frames)
}

// trimGoPanicFrames drops the recovery machinery (debug.Stack and the deferred
// recover closure) at the panic boundary, mirroring the Sentry SDK's own
// trimPanicFrames for live panics, so the innermost frame is the panicking code.
// debug.Stack prints the boundary as a textual "panic" frame on current Go
// releases, and some stacks carry runtime.gopanic instead: both are recognized.
func trimGoPanicFrames(frames []runtime.Frame) []runtime.Frame {
	for i, frame := range frames {
		if frame.Function != "panic" && frame.Function != "runtime.gopanic" {
			continue
		}
		trimmed := frames[i+1:]
		// A textual "panic" frame can follow runtime.gopanic; it carries no
		// package and renders as an empty Sentry frame.
		if len(trimmed) > 0 && trimmed[0].Function == "panic" {
			trimmed = trimmed[1:]
		}
		return trimmed
	}
	return frames
}

// parseGoStackLocation parses "path/to/file.go:123 +0x1a4" into file and line.
func parseGoStackLocation(s string) (string, int, bool) {
	if idx := strings.LastIndex(s, " +0x"); idx >= 0 {
		s = s[:idx]
	}
	sep := strings.LastIndex(s, ":")
	if sep <= 0 {
		return "", 0, false
	}
	line, err := strconv.Atoi(s[sep+1:])
	if err != nil {
		return "", 0, false
	}
	return s[:sep], line, true
}

// parseGoStackFunction extracts the function name from a stack line such as
// "pkg.(*Type).Method(0xc000, {0x1, 0x2})", keeping a method receiver but
// dropping the call arguments.
func parseGoStackFunction(s string) string {
	open := strings.Index(s, "(")
	if open < 0 {
		return s
	}
	if open > 0 && s[open-1] == '.' {
		// Method with a receiver: skip "(*Type)" and cut at the next "(".
		if close := strings.Index(s[open:], ")"); close >= 0 {
			rest := s[open+close+1:]
			if next := strings.Index(rest, "("); next >= 0 {
				return s[:open+close+1] + rest[:next]
			}
		}
	}
	return s[:open]
}

// registerTlogCallbacks registers callbacks to forward tlog Error/Fatal to Sentry
func (ts *TelemetryService) registerTlogCallbacks() {
	// Safety: avoid duplicate registrations
	ts.unregisterTlogCallbacks()

	callback := func(event tlog.LogEvent) {
		// Only forward when configured and mode allows
		if !ts.sentryConfigured {
			return
		}
		if ts.mode != dto.TelemetryModes.TELEMETRYMODEALL && ts.mode != dto.TelemetryModes.TELEMETRYMODEERRORS {
			return
		}
		if strings.Contains(event.Record.Message, unauthorizedAccessMessage) {
			return
		}
		if strings.Contains(event.Record.Message, protectedModeMessage) {
			return
		}
		if isMissingBinaryNoise(event.Record.Message) {
			return
		}

		// Try to extract an error and request from log event attributes
		var extractedErr error
		var request *http.Request
		extraData := make(map[string]any)

		// ANSI escape code remover
		ansiRegexp := regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
		stripANSI := func(s string) string { return ansiRegexp.ReplaceAllString(s, "") }

		// Recursively process attributes into a map, extracting error/request and cleaning strings
		var processAttr func(a slog.Attr, dst map[string]any)
		processAttr = func(a slog.Attr, dst map[string]any) {
			key := strings.ToLower(a.Key)

			// Handle groups first
			if a.Value.Kind() == slog.KindGroup {
				groupMap := map[string]any{}
				for _, ga := range a.Value.Group() {
					processAttr(ga, groupMap)
				}
				if len(groupMap) > 0 {
					dst[key] = groupMap
				}
				return
			}

			v := a.Value.Any()
			if v == nil {
				return // Skip nil values
			}
			switch vv := v.(type) {
			case *http.Request:
				// Capture request, do not include in extraData
				request = vv
				return
			case errors.E:
				// Capture structured error, do not include in extraData
				extractedErr = vv
				return
			case error:
				// Capture generic error, do not include in extraData
				extractedErr = vv
				return
			case string:
				dst[key] = stripANSI(vv)
				return
			case fmt.Stringer:
				func() {
					defer func() {
						if recover() != nil {
							dst[key] = fmt.Sprintf("%+v", vv) // Fallback if Stringer panics
						}
					}()
					dst[key] = stripANSI(vv.String())
				}()
				return
			case []slog.Attr:
				// Some formatters may expose groups via Any()
				nested := map[string]any{}
				for _, ga := range vv {
					processAttr(ga, nested)
				}
				if len(nested) > 0 {
					dst[key] = nested
				}
				return
			default:
				// Fallback: store value as-is
				dst[key] = vv
				return
			}
		}

		event.Record.Attrs(func(attr slog.Attr) bool {
			tlog.Trace("Attr:", attr.Key, "=", attr.Value.Any())
			processAttr(attr, extraData)
			return true
		})

		// Use existing telemetry path to report error.
		// The Protected-mode guard is expected by design (#1340): never
		// forward it even if an Error-level log carries it (BeforeSend is
		// the second safety net). Missing helper binaries (#1353) and
		// already-mounted/busy skips (#1359) are the same class of benign
		// noise.
		if extractedErr != nil && strings.Contains(extractedErr.Error(), protectedModeMessage) {
			return
		}
		if extractedErr != nil && isMissingBinaryNoise(extractedErr.Error()) {
			return
		}
		if extractedErr != nil && isAlreadyMountedNoise(extractedErr.Error()) {
			return
		}
		if extractedErr == nil && isAlreadyMountedNoise(event.Record.Message) {
			return
		}
		// A panic recovered by the event bus is logged with its original stack.
		// Attach it to the exception so Sentry attributes the event to the
		// panicking code instead of this telemetry capture site (SRAT-BACKEND-S).
		if extractedErr != nil {
			if stackText, ok := extraData["stack"].(string); ok {
				if frames := parseGoStackFrames(stackText); len(frames) > 0 {
					extractedErr = &panicStackError{err: extractedErr, frames: frames}
				}
			}
		}
		if extractedErr == nil {
			if request != nil {
				_ = ts.ReportError(request, "§ "+event.Record.Message, extraData)
			} else {
				_ = ts.ReportError("§ "+event.Record.Message, extraData)
			}
		} else {
			if request != nil {
				_ = ts.ReportError(request, extractedErr, extraData)
			} else {
				_ = ts.ReportError(extractedErr, extraData)
			}
		}
	}

	ts.tlogErrorCallbackID = tlog.RegisterCallback(tlog.LevelError, callback)
	ts.tlogFatalCallbackID = tlog.RegisterCallback(tlog.LevelFatal, callback)
}

// unregisterTlogCallbacks removes previously registered callbacks, if any
func (ts *TelemetryService) unregisterTlogCallbacks() {
	if ts.tlogErrorCallbackID != "" {
		if tlog.UnregisterCallback(tlog.LevelError, ts.tlogErrorCallbackID) {
			ts.tlogErrorCallbackID = ""
		}
	}
	if ts.tlogFatalCallbackID != "" {
		if tlog.UnregisterCallback(tlog.LevelFatal, ts.tlogFatalCallbackID) {
			ts.tlogFatalCallbackID = ""
		}
	}
}
