# Tasks

## 1. Version Detection and Capability

- [x] 1.1 Add `SupervisorVersion` and `HACoreVersion` (`*string`) to `dto.ContextState`; add `HaNativeStorageSupported bool` to `dto.SystemCapabilities`.
- [x] 1.2 Implement version parsing in `HaRootService` using the existing `/info` response (`Supervisor`, `Homeassistant`) and `Masterminds/semver/v3`; set the capability flag; re-check on HA STARTED and invalidate the 24-hour cache on that event.
- [x] 1.3 Fall back to `HAWsComponent.HAVersion` when `/info` is unavailable; default the capability to `false` until a version is known.
- [x] 1.4 Add backend unit tests for version parsing, threshold comparison and cache invalidation.

## 2. Settings and Effective Mode

- [x] 2.1 Add `HaNativeStorageMode` (custom type `HaNativeStorageMode` string, enum `off|on|auto`, default `auto`) to `dto.Settings`, with `MarshalJSON` normalizing the zero value, mirroring `StandardShareNamesMode`.
- [x] 2.2 Expose the effective mode and capability through `GET /api/capabilities` (`ha_native_storage_supported`, `ha_native_storage_mode_effective`).
- [x] 2.3 Add a settings UI control (lab-gated initially, following `HomeAssistantPanel.tsx`) for the mode; persist via the existing settings API.
- [x] 2.4 Add backend unit tests for the resolver (auto with supported/unsupported/unknown version, explicit on/off).

## 3. Mount Orchestrator, Ownership and Volumes UI

- [x] 3.1 Add `HaMountName *string` to `dto.MountPointData` (persisted) as the ownership marker.
- [x] 3.2 Make `MountVolume` and `ShouldSkipAutomount` honor the effective mode: `on` offers only the HA backend; `off` disables HA-path detection; `auto` offers both.
- [x] 3.3 Allow `UnmountVolume` to delete an SRAT-provisioned HA mount (`DELETE /mounts/{name}`) when `HaMountName` is set; keep rejecting unmount for foreign HA mounts.
- [x] 3.4 Keep format/check/label rejected for every HA-backed row regardless of ownership; require removing the HA mount first.
- [x] 3.5 Update `udev_handler`, `mount_repository`, `share_service` and `mount_intelligence` to set `HaMountName` and keep the path-prefix guard consistent with the mode.
- [x] 3.6 Update `server_process_service` media symlink recovery to skip and clean up HA-backed mount paths.
- [x] 3.7 Update the volumes page: backend selector in `VolumeMountDialog`, capability badge, "not supported on this HA version" state, tooltip reasons; hide mount settings card for HA-backed rows.
- [x] 3.8 Add backend and frontend tests for mode-driven and ownership-driven behavior.

## 4. HA Mount Provisioning

- [x] 4.1 Implement create of `disk` mounts in `SupervisorService` (`POST /mounts`) using name, usage and read-only, deriving the mount point path from `user_path`.
- [x] 4.2 Implement removal (`DELETE /mounts/{name}`) and reconcile the local mount/share rows on success.
- [x] 4.3 Reuse the supervisor mount problem/notification flow for create/remove failures.
- [x] 4.4 Add backend unit tests for create/remove and failure surfacing.

## 5. API Surface and Documentation

- [x] 5.1 Update OpenAPI spec and regenerate frontend types (`mise run //backend:generate:openapi`, `mise run //frontend:gen`).
- [x] 5.2 Document the new setting and capability in `docs/SETTINGS_DOCUMENTATION.md` and the volumes test docs.
- [x] 5.3 Update `docs/tasks/054_ha-2026-11-native-usb-mounting.md` to reference this change and move its live-verification open questions here.
- [x] 5.4 Archive change 054 (or add its baseline specs) so this change's `volumes`/`settings` deltas validate as modifications.
