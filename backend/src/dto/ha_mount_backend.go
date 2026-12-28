package dto

// HAMountBackendUsage is where Home Assistant exposes a disk that SRAT
// provisions through the Supervisor mount API. It is a distinct type from
// HAMountUsage so the generated OpenAPI schema does not collide with the
// existing share usage enum.
type HAMountBackendUsage string

const (
	HAMountBackendUsageBackup HAMountBackendUsage = "backup"
	HAMountBackendUsageMedia  HAMountBackendUsage = "media"
	HAMountBackendUsageShare  HAMountBackendUsage = "share"
)

// HAMountBackendRequest asks SRAT to provision a local disk through the Home
// Assistant Supervisor mount API (POST /mounts with type "disk") instead of
// mounting it locally. The Supervisor owns the mount; SRAT records the
// returned user path and mount name as the ownership marker.
type HAMountBackendRequest struct {
	// Name is the Supervisor mount name (letters, digits, underscores and
	// dashes; unique on the Supervisor).
	Name string `json:"name" minLength:"1"`
	// HaUsage is where Home Assistant exposes the mounted disk. The JSON
	// name avoids colliding with the share "usage" enum in generated clients.
	HaUsage HAMountBackendUsage `json:"ha_usage" enum:"backup,media,share"`
	// ReadOnly mounts the disk read-only.
	ReadOnly bool `json:"read_only,omitempty"`
	// UUID of the partition filesystem; preferred over Device when known.
	UUID string `json:"uuid,omitempty"`
	// Device is the partition device path (e.g. /dev/sda1) used when UUID is
	// not available.
	Device string `json:"device,omitempty"`
}
