package dto

type MountPointData struct {
	DiskLabel   *string     `json:"disk_label,omitempty" read-only:"true"`
	DiskSerial  *string     `json:"disk_serial,omitempty" read-only:"true"`
	DiskSize    *uint64     `json:"disk_size,omitempty" read-only:"true"` // Size of the disk in bytes.
	Path        string      `json:"path" read-only:"true"`
	Root        string      `json:"root,omitempty" read-only:"true"`
	Type        string      `json:"type" read-only:"true" enum:"HOST,ADDON"` // Type of the mountpoint.
	FSType      *string     `json:"fstype,omitempty"`
	Flags       *MountFlags `json:"flags,omitempty"`
	CustomFlags *MountFlags `json:"custom_flags,omitempty"`
	DeviceId    string      `json:"device_id,omitempty" read-only:"true"` // Source Device source of the filesystem (e.g. /dev/sda1).
	Partition   *Partition  `json:"-"`                                    // Partition object ephemeral - excluded from JSON to prevent circular references
	IsMounted   bool        `json:"is_mounted" read-only:"true"`
	IsInvalid   bool        `json:"invalid,omitempty" read-only:"true"`
	// IsHAMounted marks a mount point created and managed by Home Assistant
	// (2026.11+ local disk storage). SRAT must never mount, unmount, format or
	// relabel the underlying volume; it only manages shares over the path.
	IsHAMounted bool `json:"is_ha_mounted,omitempty" read-only:"true"`
	// HaMountName is the Supervisor mount name when SRAT provisioned this
	// mount through the Home Assistant mount API. It is the ownership marker
	// that allows SRAT to remove the HA mount again; foreign HA mounts leave
	// it nil. Persisted.
	HaMountName *string `json:"ha_mount_name,omitempty" read-only:"true"`
	// HAMountBackend, when set on a mount request, provisions the disk through
	// the Home Assistant mount API instead of mounting it locally. Transient:
	// consumed by MountVolume and never persisted.
	HAMountBackend     *HAMountBackendRequest `json:"ha_mount_backend,omitempty" read-only:"true"`
	IsToMountAtStartup *bool                  `json:"is_to_mount_at_startup,omitempty"`              // If true, mount point should be mounted at startup.
	IsWriteSupported   *bool                  `json:"is_write_supported,omitempty" read-only:"true"` // If true, write operations are supported on this mount point.
	TimeMachineSupport *TimeMachineSupport    `json:"time_machine_support,omitempty" read-only:"true" enum:"unsupported,supported,experimental,unknown"`
	InvalidError       *string                `json:"invalid_error,omitempty" read-only:"true"`
	Warnings           *string                `json:"warnings,omitempty" read-only:"true"`
	Share              *SharedResource        `json:"share,omitempty" read-only:"true"` // Shares that are mounted on this mount point.
	RefreshVersion     uint32                 `json:"refresh_version,omitempty" readonly:"true"`
}
