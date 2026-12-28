package dto

import (
	"strings"
	"time"
)

// HomeAssistantComponentConnection stores runtime metadata about the currently
// connected SRAT Home Assistant custom component.
type HomeAssistantComponentConnection struct {
	Component   string    // Reported custom component identity, e.g. "srat"
	Version     string    // Reported integration version from manifest.json
	HAVersion   *string   // Optional Home Assistant core version from the client
	EntryID     *string   // Optional Home Assistant config entry identifier
	ConnectedAt time.Time // Time when the backend accepted the current handshake
}

type ContextState struct {
	AddonIpAddress string // IP address of the addon interface
	ServerPort     int    // Port on which the HTTP server is listening
	// CustomComponentsPath is the absolute directory containing Home Assistant
	// custom components (defaults to /homeassistant/custom_components when empty).
	CustomComponentsPath string
	ReadOnlyMode         bool   // Whether the application is running in read-only mode
	ProtectedMode        bool   // Whether the application is running in an Addon started in protected mode
	SecureMode           bool   // Whether the application is running in secure mode and need authentication for all operations
	HACoreReady          bool   // Whether the Home Assistant Core is ready
	UpdateDataDir        string // Directory where update files are stored
	//UpdateFilePath  string        // Full path to the update file for current update operation. Useful for onplace_update.
	UpdateChannel             UpdateChannel                     // Current Update Channel
	UpdateAvailable           bool                              // Whether an update is available
	AutoUpdate                bool                              // Whether automatic updates are enabled
	DisableIPv6               bool                              // Whether IPv6 should be disabled for interface resolution
	SambaConfigFile           string                            // Path to the Samba configuration file
	Template                  []byte                            // Template data for generating configuration files
	DockerInterface           string                            // Name of the Docker network interface
	DockerNet                 string                            // Docker network subnet
	Heartbeat                 int                               // Heartbeat interval in seconds
	SupervisorURL             string                            // URL of the Supervisor
	SupervisorToken           string                            // Authentication token for the Supervisor
	SupervisorVersion         *string                           // Detected Home Assistant Supervisor version (nil until known)
	HACoreVersion             *string                           // Detected Home Assistant Core version (nil until known)
	DatabasePath              string                            // Path to the database file
	StartTime                 time.Time                         // Time when the application started
	HAWsComponent             *HomeAssistantComponentConnection // Connected Home Assistant custom component metadata for the active /ws session
	LibSmartAvailable         bool                              // Whether the lib SMART backend (libsmartmon_go.so) is available at runtime
	LibSmartUnavailableReason string                            // Reason why the lib SMART backend is unavailable (empty when LibSmartAvailable is true)
	// IngressOrigin is the Home Assistant frontend origin trusted for
	// CORS/WebSocket checks in addon mode (empty means dev permissive mode).
	IngressOrigin string
	// AllowedOrigins lists extra trusted origins for CORS and WebSocket
	// CheckOrigin, e.g. additional HA URLs.
	AllowedOrigins []string
	// SupervisorAllowedIPs lists extra IPs/CIDRs trusted by the HA
	// middleware on top of the built-in loopback and Supervisor defaults.
	SupervisorAllowedIPs []string
}

// EffectiveHACoreVersion returns the best-known Home Assistant Core version:
// the Supervisor /info value when available, otherwise the version reported by
// the connected custom component handshake.
func (s *ContextState) EffectiveHACoreVersion() *string {
	if s == nil {
		return nil
	}
	if s.HACoreVersion != nil {
		return s.HACoreVersion
	}
	if s.HAWsComponent != nil {
		return s.HAWsComponent.HAVersion
	}
	return nil
}

// HaNativeStorageSupported reports whether the detected Supervisor and Core
// versions support Home Assistant native local-disk storage. It is false until
// both versions are known.
func (s *ContextState) HaNativeStorageSupported() bool {
	if s == nil {
		return false
	}
	return IsHaNativeStorageSupported(s.SupervisorVersion, s.EffectiveHACoreVersion())
}

// ParseCommaList splits a comma-separated flag/env value into trimmed,
// non-empty items. It returns nil for empty input.
func ParseCommaList(s string) []string {
	var out []string
	for item := range strings.SplitSeq(s, ",") {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}
