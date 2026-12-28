package dto

// SystemCapabilities represents the system capabilities available.
type SystemCapabilities struct {
	SupportsQUIC              bool   `json:"supports_quic" doc:"Whether SMB over QUIC is supported"`
	HasKernelModule           bool   `json:"has_kernel_module" doc:"Whether QUIC kernel module is loaded"`
	SambaVersion              string `json:"samba_version" doc:"Installed Samba version"`
	SambaVersionSufficient    bool   `json:"samba_version_sufficient" doc:"Whether Samba version >= 4.23.0"`
	UnsupportedReason         string `json:"unsupported_reason,omitempty" doc:"Reason why QUIC is not supported"`
	SupportNFS                bool   `json:"support_nfs" doc:"Whether NFS is supported"`
	LibSmartAvailable         bool   `json:"lib_smart_available" doc:"Whether the lib SMART backend (libsmartmon_go.so) is available at runtime"`
	LibSmartUnavailableReason string `json:"lib_smart_unavailable_reason,omitempty" doc:"Reason why the lib SMART backend is unavailable (empty when lib_smart_available is true)"`
	// SmartBackend is the active SMART backend, computed at startup and
	// read-only: "direct" when the lib backend is loaded, otherwise "legacy"
	// (smartctl exec subprocesses).
	SmartBackend string `json:"smart_backend" doc:"Active SMART backend: direct (lib) or legacy (smartctl exec)"`
	// HaNativeStorageSupported reports whether the detected Home Assistant
	// versions support native local-disk storage (Supervisor >= 2026.10.1 and
	// Core >= 2026.11). It defaults to false until both versions are known.
	HaNativeStorageSupported bool `json:"ha_native_storage_supported" doc:"Whether Home Assistant native local-disk storage is supported by the detected versions"`
	// HaNativeStorageModeEffective is the configured storage mode after
	// defaults ("off", "on" or "auto"); combine it with
	// ha_native_storage_supported to decide which backends are offered.
	HaNativeStorageModeEffective HaNativeStorageMode `json:"ha_native_storage_mode_effective" doc:"Effective HA-native storage mode: off, on or auto"`
}
