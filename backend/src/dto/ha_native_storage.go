package dto

import (
	"encoding/json"
	"strings"

	"github.com/Masterminds/semver/v3"
)

// Minimum Home Assistant versions that ship native local-disk storage
// (Supervisor mount API for `disk` mounts).
const (
	HaNativeStorageMinSupervisorVersion = "2026.10.1"
	HaNativeStorageMinCoreVersion       = "2026.11.0"
)

// HaNativeStorageMode controls whether SRAT uses Home Assistant native
// storage (Supervisor mount API) or its own local mounts for local disks.
type HaNativeStorageMode string

const (
	// HaNativeStorageModeAuto offers both backends when Home Assistant
	// supports native storage (HA preselected) and keeps the HA-path guard
	// on. It is the default when the setting is unset.
	HaNativeStorageModeAuto HaNativeStorageMode = "auto"
	// HaNativeStorageModeOn offers only the Home Assistant backend.
	HaNativeStorageModeOn HaNativeStorageMode = "on"
	// HaNativeStorageModeOff offers only the local backend and disables
	// HA-path detection.
	HaNativeStorageModeOff HaNativeStorageMode = "off"
)

// MarshalJSON serializes the mode, normalizing the zero value to "auto" so
// that a never-configured setting still produces a value valid for the
// "off,on,auto" enum schema.
func (m HaNativeStorageMode) MarshalJSON() ([]byte, error) {
	if m == "" {
		m = HaNativeStorageModeAuto
	}
	return json.Marshal(string(m))
}

// Normalized returns the mode with the zero value resolved to "auto".
func (m HaNativeStorageMode) Normalized() HaNativeStorageMode {
	if m == "" {
		return HaNativeStorageModeAuto
	}
	return m
}

// GuardEnabled reports whether HA-managed path detection stays active.
// The guard is disabled only in explicit "off" mode, so an unverifiable
// version keeps the fail-safe on.
func (m HaNativeStorageMode) GuardEnabled() bool {
	return m.Normalized() != HaNativeStorageModeOff
}

// OffersHABackend reports whether the Home Assistant backend may be offered
// for a mount, given the detected capability.
func (m HaNativeStorageMode) OffersHABackend(supported bool) bool {
	switch m.Normalized() {
	case HaNativeStorageModeOff:
		return false
	case HaNativeStorageModeOn:
		return supported
	default:
		return supported
	}
}

// OffersLocalBackend reports whether SRAT's own local backend may be offered.
// In "on" mode the Home Assistant backend is the only one, so nothing is
// mountable when the capability is false.
func (m HaNativeStorageMode) OffersLocalBackend() bool {
	return m.Normalized() != HaNativeStorageModeOn
}

// ParseHaNativeStorageMode normalizes a raw setting value. Unknown values
// fall back to "auto" so a corrupt row never disables the guard.
func ParseHaNativeStorageMode(raw string) HaNativeStorageMode {
	switch HaNativeStorageMode(strings.ToLower(strings.TrimSpace(raw))) {
	case HaNativeStorageModeOff:
		return HaNativeStorageModeOff
	case HaNativeStorageModeOn:
		return HaNativeStorageModeOn
	default:
		return HaNativeStorageModeAuto
	}
}

// IsHaNativeStorageSupported reports whether the detected Supervisor and
// Home Assistant Core versions support native local-disk storage. Both
// versions must be known and at least the minimum; missing or invalid values
// count as unsupported.
func IsHaNativeStorageSupported(supervisorVersion, coreVersion *string) bool {
	supervisor, ok := parseHAVersion(supervisorVersion)
	if !ok {
		return false
	}
	core, ok := parseHAVersion(coreVersion)
	if !ok {
		return false
	}
	minSupervisor := semver.MustParse(HaNativeStorageMinSupervisorVersion)
	minCore := semver.MustParse(HaNativeStorageMinCoreVersion)
	return !supervisor.LessThan(minSupervisor) && !core.LessThan(minCore)
}

// parseHAVersion parses a Home Assistant version string, tolerating a leading
// "v" and surrounding whitespace.
func parseHAVersion(raw *string) (*semver.Version, bool) {
	if raw == nil {
		return nil, false
	}
	value := strings.TrimSpace(*raw)
	if value == "" {
		return nil, false
	}
	version, err := semver.NewVersion(strings.TrimPrefix(value, "v"))
	if err != nil {
		return nil, false
	}
	return version, true
}
