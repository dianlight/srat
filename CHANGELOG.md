<!-- DOCTOC SKIP -->

# Changelog

## [ 🚧 Unreleased ]

### ✨ Features

### 🐛 Bug Fixes

### 🏗 Chore

## 2026.12.2

### ✨ Features

- **Share subfolders (Lab)**: A share can expose a folder inside its volume instead of the whole volume, so one volume can carry several shares, each with its own users, for example one private folder per person on a single data disk. The folder is picked with a browser of the volume's folders (filter by name, or name a new one). Missing folders are created with the volume root's permissions; folders outside the volume (including through symlinks) and two shares on the same folder are refused. ([#184](https://github.com/dianlight/srat/issues/184))

### 🐛 Bug Fixes

- **Compatibility mode enables the nbt transport**: on Samba 4.23+, enabling compatibility mode now renders `server smb transports = tcp, nbt` (plus `, quic` when SMB over QUIC is on), re-enabling NetBIOS on port 139 for legacy clients. ([#1724](https://github.com/dianlight/srat/issues/1724))

### 🏗 Chore

## 2026.12.0

### ✨ Features

### 🐛 Bug Fixes

- **NTFS and exFAT partitions detected without udev data**: the hardware→DTO converter now resolves the filesystem type through the adapter signature table (NTFS/exFAT boot sector OEM ID), which the kernel magic table does not cover. USB partitions whose Supervisor device entry carries no `ID_FS_TYPE` no longer show an empty filesystem type with `canMount: false`. ([srat#1513](https://github.com/dianlight/srat/issues/1513), [srat#1514](https://github.com/dianlight/srat/pull/1514))
- **HA mount ownership changes**: share usage is now derived from Supervisor, the stale `ha-mounted` flag is cleared after unmount, and remounting unmounted HA-usage paths is allowed. ([srat#1652](https://github.com/dianlight/srat/issues/1652), [srat#1659](https://github.com/dianlight/srat/pull/1659), [srat#1660](https://github.com/dianlight/srat/pull/1660))
- **Multi-mount partitions**: per-mount actions are exposed on each mount point, and addon or stale mount points are hidden when the partition is host-mounted. ([srat#1674](https://github.com/dianlight/srat/issues/1674), [srat#1650](https://github.com/dianlight/srat/pull/1650))
- **HA-managed chip**: the Mount Point card now shows when a share is managed by Home Assistant. ([srat#1680](https://github.com/dianlight/srat/pull/1680))
- **Inaccessible filesystem state**: hardware enumeration no longer fails when a filesystem state cannot be read.
- **Notification UI**: corrected user, settings, and problem notifications.
- **SMART backend visibility**: the enabled toggle shows the active SMART backend as a tooltip. ([srat#1651](https://github.com/dianlight/srat/pull/1651))
- **Stale mount rows**: a mount event is emitted after clearing stale HA mount rows.
- **SMART warning noise**: repeated warnings are demoted to debug and logged at a low rate with `tlog`.

### 🔧 Maintenance

- **Dependency and toolchain updates**: BackEnd v2.9.0, FrontEnd v5.1.1, goose v3.30.2, and refreshed wrangler, mise, ruff, vale, redocly, gh, hk, eslint, msw, and React types.
- **CI upkeep**: migrated the Renovate configuration, skipped CodeRabbit review and mise tool installs on Renovate PRs, and restored the Bun canary toolchain. ([srat#1700](https://github.com/dianlight/srat/pull/1700))

### 🏗 Chore

- **Bun canary toolchain**: Tracks the Bun canary channel because stable Bun 1.4.5 lacks the built-in `bun lint`, which made `mise run //frontend:lint` recurse and blocked `mise run //backend:build`.
- **Remote testing**: added suite profiles, safety preflight, and a batch execution plan, and corrected the remote verification setup guidance.
- **Agent guidance**: refreshed issue-resolution snippets, QA and HA testing agent checks, and skills.

## 2026.11.0

### ✨ Features

- **HA 2026.11 native USB mounting**: Added compatibility with Home Assistant 2026.11 native USB disk mounting so newly attached USB volumes are detected and managed. ([#1567](https://github.com/dianlight/srat/pull/1567))

### 🐛 Bug Fixes

- **Security**: resolve open CodeQL alerts — zip-slip hardening in custom component install (`homeassistant_component_service.go`) and integer-conversion bound in `osutil_linux.go`; add actions-language CodeQL analysis for workflow permission checks.
- **Stale mount flag**: Cleared stale invalid mount point flags so affected volumes no longer stay stuck in an invalid state. ([#1585](https://github.com/dianlight/srat/pull/1585))
- **XFS format verification**: XFS format results are now verified instead of reporting success when the format failed. ([#1583](https://github.com/dianlight/srat/pull/1583))
- **WebSocket problem removal**: Problem REMOVE frames are marked terminal in the WebSocket snapshot so dismissed issues do not reappear. ([#1581](https://github.com/dianlight/srat/pull/1581))
- **HDIdle UI state**: HDIdle on/off changes are reflected immediately in the UI. ([#1574](https://github.com/dianlight/srat/pull/1574))

### 🔧 Maintenance

- **OpenSpec task tracking**: Migrated the project task system to OpenSpec and refreshed the related CI/toolchain configuration (bun canary handling, `MISE_GITHUB_TOKEN` passing, apt install retries).
- **Dependency and toolchain updates**: Updated Go 1.27.4, goose v3.30.0, frontend packages, wrangler, mise, ruff, vale, and other dependencies.

### 🏗 Chore

- **HA Testing Expert agent**: Added remote-test preflight guidance for recreating the `:3000` forward, WS read-only simulation, and protection-mode preconditions, plus a problem-badge parity regression case.

## 2026.10.1

### ✨ Features

### 🐛 Bug Fixes

### 🔧 Maintenance

- **First stable release**: 2026.10.1 is the first stable release of the 2026.10 line, closing the `-rc` series.
- **Dependency and toolchain refresh**: Go, Bun, Python 3.15, Sentry, ESLint, go-github v93, mise, ruff, and golangci-lint updated to their latest supported versions.

### 🏗 Chore

## 2026.10.0-rc19

### ✨ Features

### 🐛 Bug Fixes

- **Share names with hyphens**: Share names containing hyphens are now accepted, and suggested names preserve hyphens instead of being rejected or mangled. ([srat#1401](https://github.com/dianlight/srat/pull/1401), [srat#1407](https://github.com/dianlight/srat/pull/1407))
- **Automount gating**: Automount now skips native/system mounts and protected-mode environments, avoiding failed mount attempts and log noise. ([srat#1348](https://github.com/dianlight/srat/pull/1348), [srat#1350](https://github.com/dianlight/srat/pull/1350))
- **Mounted device handling**: Already-mounted devices are skipped quietly, with corrected NTFS defaults that prevent remount loops. ([srat#1364](https://github.com/dianlight/srat/pull/1364))
- **Concurrent mount coalescing**: Concurrent udev mount events are coalesced and transient EBUSY races are suppressed. ([srat#1367](https://github.com/dianlight/srat/pull/1367))
- **Supervisor mount warnings**: A supervisor "target not empty" response is downgraded to a warning instead of surfacing as an error. ([srat#1365](https://github.com/dianlight/srat/pull/1365))
- **NTFS force user**: NTFS shares omit force user when MountFlagProber is wired into ServerService. ([srat#1420](https://github.com/dianlight/srat/pull/1420))
- **Live volume state**: Device, mount, and share state are read from the live volumes schema. ([srat#1415](https://github.com/dianlight/srat/pull/1415))
- **SMBd restart timeout**: smbd hard restart now uses a dedicated 120-second timeout instead of an inherited short deadline. ([srat#1351](https://github.com/dianlight/srat/pull/1351))
- **Wizard commit context**: Wizard commit failures now surface backend error context in the UI. ([srat#1346](https://github.com/dianlight/srat/pull/1346))
- **Error detail propagation**: Mount, unmount, wizard, and problem-dismiss errors now preserve backend detail end-to-end. ([srat#1345](https://github.com/dianlight/srat/pull/1345), [srat#1357](https://github.com/dianlight/srat/pull/1357), [srat#1363](https://github.com/dianlight/srat/pull/1363))
- **Sentry noise reduction**: Routine 401 logs and missing filesystem helpers no longer generate Sentry errors. ([srat#1347](https://github.com/dianlight/srat/pull/1347), [srat#1355](https://github.com/dianlight/srat/pull/1355))

### 🔧 Maintenance

- **ATA probe**: Uses an in-tree ATA probe without double-closing the device handle. ([srat#1372](https://github.com/dianlight/srat/pull/1372))
- **Dependency and toolchain updates**: Updated Bun, Go, Python, MUI, Sentry, mise, and other dependencies to their latest supported versions.
- **Documentation and CI upkeep**: Automated documentation formatting/TOC fixes and authenticated GitHub API checks in CI.

### 🏗 Chore

## 2026.10.0-rc18

### 🐛 Bug Fixes

- **HA ingress WebSocket and CORS origins**: WebSocket and CORS requests arriving through the Home Assistant ingress proxy are now trusted via ingress proxy headers and same-host origins, so the UI no longer gets rejected behind ingress. ([srat#1330](https://github.com/dianlight/srat/pull/1330))

### 🔧 Maintenance

- **Release CHANGELOG reset rebase**: The release workflow now rebases the CHANGELOG reset onto the latest main before pushing, fixing release pushes that failed when main advanced during the build. ([srat#1317](https://github.com/dianlight/srat/pull/1317))
- **go-github v92 migration**: Migrated the GitHub client library from v91 to v92, updating import paths and syncing vendored dependencies. ([srat#1294](https://github.com/dianlight/srat/pull/1294))
- **Vitest 5.0.3**: Updated the frontend test toolchain (Vitest, browser-playwright, coverage) to v5.0.3.

## 2026.10.0-rc17

### ✨ Features

- **Supervisor discovery opt-in**: Home Assistant Supervisor discovery is now gated behind an explicit `enable_ha_discovery` setting so the registration flow only runs when the user opts in. ([srat#1213](https://github.com/dianlight/srat/issues/1213))
- **Ingress origin and allowlist plumbing**: Added ingress origin and IP allowlist wiring through `ContextState` so CORS, WebSocket origin, and pprof isolation can be enforced per-request. ([srat#1213](https://github.com/dianlight/srat/issues/1213))

### 🐛 Bug Fixes

- **Time Machine recycle VFS**: Fixed Time Machine backups by using a dedicated recycle VFS module so deleted files land in the backup-compatible recycle bin. ([srat#1314](https://github.com/dianlight/srat/pull/1314))
- **Protected-mode share visibility**: Non-internal shares are now correctly shown when protected mode is active. ([srat#1310](https://github.com/dianlight/srat/pull/1310))
- **Hyphenated share mount names**: Supervisor mount names are now sanitized so hyphenated share names mount reliably instead of being rejected by the Supervisor API. ([srat#1307](https://github.com/dianlight/srat/pull/1307))
- **Problem-repair command parity**: Problem lifecycle transitions (upsert/remove) now emit the matching `repair_command` WebSocket frame so REST mutations converge on both surfaces. ([srat#1301](https://github.com/dianlight/srat/issues/1301))
- **Discovery unregister idempotency**: mDNS discovery unregister now treats HTTP 404 as success so duplicate cleanup calls don't surface as errors. ([srat#1285](https://github.com/dianlight/srat/pull/1285))
- **Volume label retention across refresh**: Post-format filesystem labels now persist across stale hardware refreshes instead of being wiped. ([srat#1063](https://github.com/dianlight/srat/issues/1063))
- **Automount retry on transient failures**: Mount attempts now retry on transient device-not-found errors during boot instead of giving up after the first failure. ([srat#1282](https://github.com/dianlight/srat/pull/1282))
- **Per-filesystem mount defaults and force-user mapping**: Mount defaults (flags, ownership) are now applied per-filesystem-type with correct Samba `force-user` mapping, fixing NTFS/FAT and other non-ext4 volumes. ([srat#1264](https://github.com/dianlight/srat/issues/1264))
- **Dirty-data event race**: Fixed a mutex race in `DirtyDataService` so dirty-data events are emitted safely and don't deadlock under concurrent updates. ([srat#1275](https://github.com/dianlight/srat/issues/1275))
- **Volumes snapshot on WebSocket connect**: Clients now receive the full volumes snapshot immediately on WebSocket connect, eliminating a brief window of stale/empty disk state. ([srat#1273](https://github.com/dianlight/srat/pull/1273))
- **Hidden share count chip**: The share count chip on the dashboard no longer counts hidden standard shares. ([srat#1269](https://github.com/dianlight/srat/pull/1269))
- **Dashboard volume list refresh**: The Dashboard volume list now refreshes on unmount WebSocket events so removed disks disappear promptly. ([srat#1258](https://github.com/dianlight/srat/pull/1258))
- **Health run-loop wedge prevention**: Bounded health run-loop calls so a stuck polling cycle can't wedge the service after boot. ([srat#1252](https://github.com/dianlight/srat/issues/1252))
- **Notification badge from live state**: The notification badge count now derives from live problem state instead of accumulating stale entries. ([srat#1244](https://github.com/dianlight/srat/pull/1244))
- **Transient disconnect reload suppression**: The UI no longer triggers a full reload on brief WebSocket reconnects, preventing disruptive flashes. ([srat#1240](https://github.com/dianlight/srat/pull/1240))
- **Auto-clear restart reminder**: The restart-reminder problem now auto-clears when the HA component reconnects, instead of lingering until manual dismissal. ([srat#1232](https://github.com/dianlight/srat/pull/1232))
- **Credential cache HMAC signing**: Credential cache entries are now signed with an HMAC using a per-process key to detect tampering. ([srat#1229](https://github.com/dianlight/srat/pull/1229))
- **Upgrade extraction ZipSlip guard**: Added an inline ZipSlip path-traversal check to the upgrade extraction loop so malicious archive entries can't escape the target directory. ([srat#1227](https://github.com/dianlight/srat/pull/1227))
- **CORS, WS origin, IP allowlist hardening**: Hardened CORS policies, WebSocket origin validation, IP allowlist enforcement, and pprof endpoint isolation. ([srat#1217](https://github.com/dianlight/srat/pull/1217))
- **Production logging safety**: Disabled request-body logging and sanitized app-config logs to prevent accidental secret leakage in production. ([srat#1236](https://github.com/dianlight/srat/issues/1236))
- **Dashboard ignore persistence**: Dashboard problem-ignore state now persists via the problems upsert API instead of being lost on reload. ([srat#1302](https://github.com/dianlight/srat/issues/1302))
- **HACS zip layout + loopback WS**: Fixed the HACS release zip to place files at the root (not nested in a `srat/` folder) and made WebSocket connections prefer the loopback interface first. ([srat#1247](https://github.com/dianlight/srat/issues/1247))
- **Custom component manifest cleanup**: Dropped the unused `aiohttp` requirement from the HACS custom-component manifest to avoid unnecessary dependency resolution.

### 🔧 Maintenance

- **Volume service decomposition**: Split the monolithic `volume_service` God Object into focused, testable units for partition, mount, and discovery flows. ([srat#1238](https://github.com/dianlight/srat/pull/1238))
- **Repair-problem mirroring facade**: Centralized repair↔problem mirroring behind a single facade so the two surfaces stay consistent as logic evolves. ([srat#1236](https://github.com/dianlight/srat/pull/1236))
- **Volumes page slim-down**: Slimmed the frontend Volumes page as the second step of the God Page refactor. ([srat#1235](https://github.com/dianlight/srat/issues/1235))
- **HA WebSocket SSE parser hardening**: Hardened the custom-component WebSocket SSE parser and slimmed the HA client to reduce memory and reconnect churn. ([srat#1251](https://github.com/dianlight/srat/pull/1251))
- **Dev/debug leftovers stripped**: Removed development and debug-only code paths left over from prior features to reduce the production surface. ([srat#1233](https://github.com/dianlight/srat/pull/1233))

### 🏗 Chore

## 2026.9.2-rc16

### ✨ Features

- Alerts settings category with per-alert toggles and permanent ignore
- Protected mode now raises an ignorable HA repair issue
- Hide delete on internal shares, color-code user shares

### 🐛 Bug Fixes

- Re-enable ignored alerts via `PUT /api/problems/{key}` (was a no-op)
- Dismiss stale custom-component problem when alerts are disabled in settings
- Hide server-ignored issues on the dashboard without a local seed
- Report SMART self-test progress and reconcile health check
- Emit share REMOVE event after DB delete
- Dismiss problem toast and badge on ignore
- Preserve stored password on password-less rename
- Return 200 on SMART disable success
- Persist falsy booleans on share update

### 🏗 Chore

## 2026.9.1-rc15

### ✨ Features

- Speed up Shares tab first paint with deferred Swagger load and cached user validity
- Dashboard news abstracts with type icons and version gate
- Replace smart_mode enum with smart_on toggle

### 🐛 Bug Fixes

- Simplify mount path suggestion retry logic
- Annotate mode-hidden standard shares with is_hidden
- Avoid logging full share struct with password flow
- Harden zip extraction against ZipSlip escape
- Bound-check loop minor before uint32 conversion

### 🏗 Chore

## 2026.9.0-rc14

### ✨ Features

- **Lab feature registry with maturity tiers**: lab-gated features now flow
  through a central registry (`GET /api/lab_features`) that assigns each feature
  an alpha or beta tier and computes availability server-side. Beta features are
  visible whenever `experimental_lab_mode` is enabled in any build; alpha
  features (currently the Home Assistant custom-component tools) are exposed
  only in development and prerelease builds and are unreachable in release
  builds even with Lab Mode on — enforcement is server-side only, so no
  frontend environment logic is needed for correctness. The frontend gates
  lab-gated surfaces — for example the NavBar smb.conf tab, HDIdle badge and
  disk metrics, HA custom-component panel, NetworkDevicesPanel, SMB over QUIC
  and add-on mDNS registration — through a single `useLabFeatures()` hook, and
  HDIdle's `useLabMode()` is now a thin wrapper over it.
- **Rclone cloud sync (lab feature, #954)**: mounted volumes can now be
  linked to a cloud provider behind `experimental_lab_mode`. A lab-gated
  Cloud Sync panel in the volume details offers a three-step link wizard
  (provider + credentials → OAuth account connect with automatic callback
  polling → remote folder), unlink with confirmation, a difference table
  grouped by local-only/remote-only/changed, and Push/Pull/Bidirectional
  sync actions — each with an optional side-effect-free dry run —
  featuring live progress (`rclone_task` WebSocket events),
  terminal-style log and abort. Dropbox is the first driver; the librclone
  RPC bridge is build-tag gated (`rclonelib`) with a stub fallback.

### 🐛 Bug Fixes

- **Colon mount paths rejected with a suggested retry**: mount point paths
  containing `:` are now rejected up front by a shared `ValidateMountPointPath`
  check (used by both the DB layer and the volume service) instead of failing
  later with an obscure error. The 406 response carries a `SuggestedPath` hint
  with the colon stripped, and the UI confirm dialog offers a one-click retry
  with the suggested path.

### 🏗 Chore

## 2026.8.0-rc13

### ✨ Features

- **Full mobile support**: the UI is now fully usable on phones (320–430px)
  and small tablets. Dashboard metric tables compact their cells and hide the
  sparkline charts on xs so they fit their containers, the SMART self-test
  status row wraps instead of overflowing, the setup wizard goes full-screen
  with a vertical stepper below `sm`, the notification center popover caps its
  width to the viewport, the volumes left panel clamps to `min(45%, 180px)` on
  phones, the NavBar hides the dev-inspector icon below `md`, and the
  Shares/Partitions action menus now use their compact form on xs. The viewport
  meta gains `viewport-fit=cover` and a `theme-color`. A 375px browser smoke
  test walks every main tab asserting no horizontal document overflow.

### 🐛 Bug Fixes

- **Volume stack hardening — phantom volumes, stale state, and mount safety**:
  stale-marking in the partition event handler is now scoped to the current
  partition (it used to write every stale mount point across all disks into the
  partition being processed, polluting it with phantom copies of other
  partitions' volumes), and whole-disk synthesized volumes are reconciled via
  provisional rechecks instead of lingering after their partition events
  settle. Mount point settings (startup flag, flags, custom flags) survive
  discovery re-persist instead of being wiped to defaults, and `PATCH` on a
  mount point now returns the flags it actually stored. `MountVolume` and
  `UmountVolume` enforce `ProtectedMode` and `ReadOnlyMode` and map the
  protected-mode rejection to HTTP 403 instead of 500/406, and volume load
  errors surface as a 500 instead of silently rendering an empty disk list.
- **Volume cache correctness**: the volume cache is warmed at boot without
  failing app start, partition maps are deep-copied before enrichment so
  concurrent SMART/HDIdle updates cannot alias into live data, `getVolumesData`
  no longer drops unmount/force-detach flag semantics, event-bus handler errors
  (including DB-persist failures on the mount path) are logged and propagated
  to emitters, and the SMART device-path lookup resolves partition IDs without
  a nil-pointer panic.
- **Automount resilience**: automount retry attempts are bounded with
  exponential backoff, and the udev monitor channels are drained on shutdown so
  the service exits cleanly without a lingering goroutine.
- **Volumes page (frontend)**: the volumes list now derives from the SSE
  payload once available (no more REST/SSE race emptying the list or showing
  `undefined` on REST errors), the automount toggle aggregates all toggles with
  `Promise.allSettled` and shows a single summary toast, volume label renames
  update optimistically via the RTK cache, and the mount dialog follows the
  standard `FormContainer` form pattern. The automount partition icon is now
  colored when any of its mount points is set to mount at startup (the old
  map-as-array lookup never matched), the SMART status panel respects
  read-only mode, and a console warning is emitted when a volume falls back to
  index-based identifiers.

- **HA Supervisor nil device fields**: `GetHardwareInfo` no longer panics when
  the HA Supervisor API returns a device with a non-nil `DevPath` but nil `Name`
  or `ById`. The device-matching loop now skips such entries gracefully, and the
  `ErrorNotFound` early-return path no longer dereferences a nil response.

### 🏗 Chore

## 2026.8.0-rc12

### ✨ Features

- **mDNS settings simplified — master/proxy model**: `addon_mdns_registration`
  is renamed to `mdns_registration` and becomes the **master switch** that
  enables or disables mDNS registration entirely (no longer gated behind
  `experimental_lab_mode`). The old `mdns_registration` is renamed to
  `use_component_mdns_proxy` and now selects the implementation: the Home
  Assistant custom component proxy (default) or SRAT's direct zeroconf
  registration. The two switches are no longer mutually exclusive — the master
  switch gates everything, and the proxy switch chooses the implementation.
  A DB migration converts existing `addon_mdns_registration=true` installs to
  `mdns_registration=true` + `use_component_mdns_proxy=false`.
- **App-based shared directory migration**: legacy Supervisor directory names
  (`addons` / `addon_configs`) are mapped to the new app-based layout
  (`local_apps` / `app_configs`). A new `standard_share_names` setting
  (`old` / `new` / `both`) selects which standard share names are exposed, the
  dashboard shows a deprecation alert for old share names, and `VerifyShare`
  marks a share unusable when its directory is missing. ([srat#898](https://github.com/dianlight/srat/issues/898))
- **Resizable left panel on volumes page**: the volumes page left panel is now
  drag-to-resize between 15–60 % (default 30 %) via a divider handle, with the
  width preference persisted to `localStorage`.
- **Visually coherent partition action icons**: `FontAwesomeSvgIcon` forwards
  `SvgIconProps` for uniform icon sizing, and the compact-menu breakpoint was
  widened so partition actions wrap cleanly instead of overflowing.

### 🐛 Bug Fixes

- **Support disks without partitions**: Disks with no partition table (raw "superfloppy" whole-disk filesystems) and filesystems the Home Assistant Supervisor does not report are now visible and mountable. ([srat#849](https://github.com/dianlight/srat/issues/849), [hassio-addons#716](https://github.com/dianlight/hassio-addons/issues/716))
- **Share validation and user disable corrected**: unusable shares serialize
  `is_valid:false`, standard directories are verified first with a reachable
  pre-exec check, invalid share data returns 422 instead of 500/201, and
  disabling a user now persists `is_valid` while passwords are redacted.
  ([srat#899](https://github.com/dianlight/srat/issues/899), [srat#900](https://github.com/dianlight/srat/issues/900), [srat#901](https://github.com/dianlight/srat/issues/901), [srat#902](https://github.com/dianlight/srat/issues/902), [srat#903](https://github.com/dianlight/srat/issues/903), [srat#904](https://github.com/dianlight/srat/issues/904))
- **Partitions missing from supervisor filesystems synthesized**: a fallback
  probe synthesizes missing child partitions from the parent disk, skipping
  filesystems the Supervisor already reported to avoid duplicates.
  ([srat#906](https://github.com/dianlight/srat/issues/906))
- **Packed SMART attribute values decoded**: packed raw SMART attributes (e.g.
  `power_on_time.hours` as 64-bit) are now decoded correctly from the smartlib
  backend, and the top-level `smartctl` temperature takes precedence over the
  ATA attribute health score.
- **User API fixes**: `readOnly` / `writeOnly` auth fields are emitted for user
  accounts, `has_default_password` is exposed for the admin user, the first-run
  wizard validates users, and legacy standard shares stay valid in the UI.

### 🏗 Chore

- **Remove addon mDNS interface selection**: addon-side mDNS now requires
  telemetry and smart modes and no longer exposes an interface whitelist.
- **Clean up dead UI actions** in the volumes tree view.
- **Dependency bumps**: complete go-github v90 migration, regenerate enums with
  goenums v0.7.0, update golang.org/x/net to v0.57.0.
- **Build fixes**: build the smartlib musl variant dynamically and disable the
  sanitizer in the zig musl CC step.

## 2026.7.0-rc11

### 🔧 Chore

- **Migrate to TypeScript 7.0 RC** (Go-based `tsgo` compiler):
  - Updated peer dependency to `typescript: ^7.0.1-rc`
  - Updated `@typescript/native-preview` to `7.0.0-dev.20260701.1`
  - Updated `tsconfig.json`, migration docs, and instruction files
  - Patches `esModuleInterop` default and other TS 7.0 defaults

### ✨ Features

- **HDIdle per-disk model** (Lab Mode feature): Replaced the global HDIdle
  enable/disable toggle with a fully per-disk configuration model gated behind
  Lab Mode (`experimental_lab_mode=true`). Key changes:
  - **Per-disk enable/disable**: each physical disk has its own HDIdle record
    (`enabled: yes|custom|no`); the service runs automatically when ≥1 disk is
    enabled. The five global `Settings.hdidle_*` fields have been removed.
  - **Dashboard suggestion badge**: HDDs that have not yet been configured show
    an inline "Enable HDIdle?" badge in the disk I/O table (visible only in Lab
    Mode). The badge provides **Ignore** (persists `suggestion_ignored=true`)
    and **Enable** (navigates to the per-disk card in the Volumes page).
  - **Non-rotational guard**: enabling HDIdle on an SSD/NVMe or a device with
    unknown rotational type opens a confirm dialog; accepting persists
    `force_enabled=true` so the warning does not repeat. The backend returns
    HTTP 409 if the flag is missing, preventing accidental spindowns of SSDs.
  - **Rotational detection**: `Disk.is_rotational` tri-state (HDD/SSD/unknown)
    is now derived from `/sys/block/<dev>/queue/rotational` (sysfs primary) with
    SMART `rotation_rate` as fallback. Unknown (e.g. USB enclosures) returns
    `nil` — treated as non-rotational for safety.
  - **Ignore-suggestion endpoint**: `POST /api/disk/{id}/hdidle/ignore-suggestion`
    persists the badge dismissal per disk.
  - **Adaptive polling**: the monitor goroutine polls every 60s when ≥1 disk is
    spun-up and slows to 5min when all monitored disks are already spun-down.
    The goroutine is never started when zero disks are enabled.
  - **readOnly threading**: the per-disk settings card now correctly propagates
    the `readOnly` flag from `VolumeDetailsPanel`.
- **mDNS Registration**: Added optional mDNS registration of the SRAT service for local network discovery. When enabled, the backend registers a `_srat._tcp` service with the system mDNS responder, advertising the service name, port, and metadata. This allows compatible clients to discover the SRAT service on the local network without manual configuration. The feature is controlled by a new `MDNSRegistration` boolean setting in the advanced settings section.
- **Addon-side Direct mDNS (Lab Mode feature)**: Added experimental addon-side
  mDNS/Zeroconf registration for the SMB service (`_smb._tcp`, port 445), gated
  behind Lab Mode (`experimental_lab_mode=true`). Key changes:
  - **Mutual exclusivity**: enabling `addon_mdns_registration` automatically
    disables the Home Assistant custom component `mdns_registration` setting
    and vice versa; validation enforces this in `ValidateSettings`.
  - **Instance name derivation**: the mDNS instance name is derived from the
    Samba hostname using the same NetBIOS sanitization (uppercase, truncate to
    15 characters, replace non-alphanumeric characters with `-`).
  - **Interface filtering**: loopback, down, and container/virtual interfaces
    (`docker*`, `veth*`, `hassio*`, `br-*`) are excluded from registration.
    An optional `addon_mdns_interfaces` whitelist overrides the auto-detected
    list; the frontend exposes the available interfaces from
    `SystemCapabilities.available_mdns_interfaces`.
  - **Lifecycle**: registration starts when settings change to enable the
    feature and shuts down cleanly on setting disable or addon stop via fx
    lifecycle hooks.
  - **TXT records**: the service advertises `path=/`.

### 🐛 Bug Fixes

- **HDIdle service permanently broken after first Stop()**: `Stop()` no longer
  leaves `stopChan` non-nil after close. Subsequent `Start()` calls now succeed
  (idempotent). Fixes a latent bug where the service refused to restart after
  any config PUT.
- **Nested mutex deadlock** in `GetDeviceStatus`, `GetProcessStatus`, and
  `observeDiskActivity`: calls to `IsRunning()` under an existing lock now read
  `stopChan` directly to avoid the deadlock inherent in re-acquiring an
  `RWMutex` that is not guaranteed reentrant.
- **`GetDeviceConfig` returned HTTP 500 when service disabled**: the guard
  `!s.config.Enabled → ErrorHDIdleNotSupported` has been removed. The config
  endpoint is now always available for inspection/configuration regardless of
  whether the monitor goroutine is running.
- **`disk_id` injected unsanitised into file path**: `hdidle_handler.go` was
  naïvely prefixing every `disk_id` with `/dev/disk/by-id/` without validation.
  Replaced by `HDIdleServiceInterface.ResolveDevicePath()` which probes three
  candidate paths (absolute `/dev/…`, by-id, kernel name) and rejects inputs
  containing path-traversal characters.

### 🔄 Breaking Changes

- `Settings.hdidle_enabled`, `hdidle_default_idle_time`, `hdidle_default_command_type`,
  `hdidle_default_power_condition`, and `hdidle_ignore_spin_down_detection` have
  been **removed** from the API and the DB (migration 00017 drops the
  corresponding rows from the `properties` table).
- `POST /api/hdidle/start` and `POST /api/hdidle/stop` have been **removed**.
  The service lifecycle is now fully automatic (driven by the per-disk records).
- `PATCH /api/disk/{id}/hdidle/config` has been **removed** (it was a dead spec
  entry with no handler).

### 🏗 Chore

- DB migration `00017` (`drop_global_hdidle_properties`): deletes the five
  obsolete global HDIdle property rows. Down migration re-seeds them with their
  original defaults for dev/test rollback.
- `events.PowerEvent` now carries a `Kind PowerEventKind` discriminant field
  (`config` or `status`) so subscribers can branch without comparing zero-values.
- Two new `dto.HDIdleDevice` fields (`SuggestionIgnored`, `ForceEnabled`) and
  matching GORM/generated-layer/converter updates. Schema columns are added by
  GORM `AutoMigrate` on the next startup — no manual migration needed.
- `openapi.json` is **not regenerated** in this branch — it requires a working
  Go toolchain and `go run ./cmd/srat-openapi`. **CI must run**
  `go run ./cmd/srat-openapi -dir=backend/docs` and
  `cd frontend && bun run gen:api` before merging to keep generated artifacts in
  sync. Three hand-edited generated files (`config_to_dto_conv_gen.go`,
  `dto_to_dbom_conv_gen.go`, `g/hdidle_device_config.go`) are aligned with their
  source directives — a `go generate ./...` run will produce the same output.

### 🔧 Maintenance

- **Multi-variant server release**: Release archives now ship three `srat-server` variants — `srat-server-static` (fully static, zero shared-library dependencies), `srat-server-musl` (dynamic linked against musl libc, built via Zig), and `srat-server-glib` (dynamic linked against glibc, built via CGO). The `srat-server` entry in the archive is a symlink that defaults to `srat-server-static`; the upgrade process automatically updates it to the best available variant for the running system (musl → glibc → static). `srat-openapi` is no longer included in release archives. `srat-cli` is always statically linked.

## 2026.5.0-rc9

### ✨ Features

- **Lab Mode**: Added a new "Lab Mode" section in Settings → Advanced with experimental features that can be enabled for testing and feedback.
- **SMART Integration Mode**: Replaced the `disable_smart` boolean toggle with a 3-option `smart_mode` enum (`none`, `legacy`, `direct`).
  - `none`: SMART integration disabled.
  - `legacy`: Uses the `smartctl` executable (previous default behavior).
  - `direct`: Uses the `libsmartmon_go.so` library back end (lab feature, requires lib availability at startup).
  - The `direct` option is only shown in the UI when experimental lab mode is enabled and `libsmartmon_go.so` is detected at runtime.
  - Backend detects `libsmartmon_go.so` availability at startup and exposes `lib_smart_available` in the settings API response.
  - DB migration 00016 converts existing `DisableSmart` boolean properties to the new `smart_mode` string value.

### 🐛 Bug Fixes

### 🏗 Chore

- **Static binary portability**: Default production builds (`CGO_ENABLED=0`) are now fully statically linked with zero shared-library dependencies, running unchanged on GNU/Linux systems using either glibc (Debian, Ubuntu) or musl (Alpine). The `libsmartmon_go.so` lib integration is now gated behind a new `smartlib` build tag so it no longer forces `libdl.so.2` dynamic linking in release binaries. Build with `--cgo` (which adds `-tags smartlib`) to opt in to the lib mode.

## 2026.5.0-rc8

### ✨ Features

- **Dashboard Actions: Mount and Share Wizard for Partitions**: Added an inline wizard from Dashboard action buttons so users can mount and share a selected partition without leaving the Dashboard. ([#633](https://github.com/dianlight/srat/issues/633))

### 🐛 Bug Fixes

### 🔄 Breaking Changes

### 🔧 Maintenance

- **Telemetry migration to Sentry**: Replaced Rollbar integration across backend and frontend while preserving the existing consent-mode behavior (`ask`, `all`, `errors`, `disabled`).
  - Backend now uses `sentry-go` with runtime environment detection and Sentry flush on shutdown.
  - Frontend now uses `@sentry/react` (`ErrorBoundary`, telemetry hook, and console error bridge).
  - Build/CI variables updated to `SENTRY_DSN` and `VITE_SENTRY_DSN`.
  - Rollbar dependencies and direct references removed from active source paths.
- **Optimize Continuous Disk Access**: Optimized service polling and state handling to reduce redundant disk reads/writes and lower continuous I/O pressure during normal operation. ([#636](https://github.com/dianlight/srat/issues/636))
- **Unify documentation tool excludes via single .docsignore file**: Consolidated documentation ignore rules into `.docsignore` so local runs, IDE checks, and CI validate the same file set consistently. ([#653](https://github.com/dianlight/srat/issues/653))

### 🧑‍🏫 Documentation

### 🏗 Chore

- Frontend lock-file maintenance updates from Renovate. ([#648](https://github.com/dianlight/srat/issues/648))
- Merge updates from `main` into the working branch.

## 2026.5.0-rc7

### 🙏 Thanks

We would like to thank all supporters for their contributions and donations.
With your donations, we are able to continue developing and improving this project. Your support is greatly appreciated.

> **Note**: This section tracks development progress and changes planned for the Release Candidate (RC). The final release notes will be organized and consolidated once the RC is ready for public testing.

### 🏗 Chore

- Change the frontend testing engine to vitest to be more stable and realistic.
- Add a new test on browser directly.

### 🐛 Bug Fixes

- **Reduce continuous disk access (#636)**: Optimized backend services to significantly reduce redundant disk I/O:
  - `DiskStatsService`: Heavy tick (every 60s) fetches SMART data and partition metadata via `syscall.Statfs`; lightweight ticks (5 of every 6) reuse cached data from the previous tick, eliminating `smartctl` invocations and VFS probes on every 10s poll.
  - `NetworkStatsService`: Settings are loaded from disk only on heavy ticks (every 60s); lightweight ticks reuse the in-memory cached settings.
  - `HealthHandler`: Expensive `smbstatus` subprocess and samba process status broadcasts are gated to heavy ticks (~every 60s) instead of every 5s.
  - `HDIdleService`: Disk power state (spun-up/spun-down) is tracked in memory; DB writes only occur on state transitions rather than on every polling cycle.
  - `AddonConfigWatcherService`: File modification timestamp (`mtime`) is checked before reading and hashing `options.json`, skipping the full read when the file has not changed.
  - Fixed `EnableSMART`/`DisableSMART` and `GetSmartInfo` emitting/returning `DiskId` set to the raw device path (`/dev/sda`) instead of the canonical device ID used to index the `DiskMap`. This caused SMART info to be silently lost after toggling SMART and caused the health API `per_disk_info[id].smart_info.disk_id` to show the raw path.
  - Fixed `volume_service` `OnSmart` handler calling `AddSmartInfo` for self-test progress events (which carry an empty `SmartInfo.DiskId`), producing hundreds of spurious `WARN` log entries every 5s during a running self-test.

## 2026.5.0-rc6

### 🐛 Bug Fixes

- Fix compile issue in github actions that was cause of freezed UI in some cases.

## 2026.5.0-rc5

### ✨ Features

- New startup wizard for first-run configuration of essential Samba settings (hostname, workgroup, admin password) and optional telemetry opt-in. The wizard is implemented as a multi-step dialog with a progress stepper and integrated with the existing guided tour system for contextual help. It is accessible from the Settings page and automatically shown on first run.

## 2026.04.0-rc4

### 🏗 Chore

- Correct release process.

## 2026.4.0-rc3

### 🔧 Maintenance

- **Backend Code Quality Refactor**: We are undertaking a comprehensive refactor to eliminate recurring Go anti-patterns across the codebase. This includes replacing `interface{}` with `any`, updating error handling to use `errors.AsType[T]`, modernizing goroutine management with `wg.Go`, extracting common helper functions, and improving context-aware logging. This refactor will enhance code readability, maintainability, and performance while adhering to modern Go best practices.
- **TypeScript 6.0 Migration**: The frontend codebase is being updated for compatibility with TypeScript 6.0 final, including removal of deprecated compiler flags, updating ECMAScript target, enabling new strict flags, and optimizing code for improved type inference. A comprehensive migration guide is being created to document the changes and prepare for the upcoming TypeScript 7.0 Go-based compiler.

## v2026.4.0-rc2 [ 🧪 Release Candidate ]

### ✨ Features

- **Interface IP Resolution**: Samba configuration now resolves network interface names to IP addresses at generation time, ensuring IPv4 preference is honored. The `--ipv4-only` CLI flag allows disabling IPv6 addresses in the `interfaces` directive. This prevents issues where interface names could resolve to IPv6 addresses, causing connectivity problems when IPv4 is preferred.
- **HACS Custom Component**: Added a Home Assistant custom component (`custom_components/srat/`) compatible with HACS for direct integration with Home Assistant. Supports UI configuration wizard, Supervisor add-on autodiscovery via slug whitelist, WebSocket-based real-time updates, and exposes sensors compatible with the existing SRAT HA integration (samba status, process status, volume status, disk health, per-disk I/O, and per-partition health). Includes full test suite using `pytest-homeassistant-custom-component` and Python code quality tooling (ruff, mypy) integrated into CI. _Early internal implementation serving as the foundation for upcoming releases._
- **Report Issue on GitHub**: Added new "Report Issue" functionality allowing users to easily create GitHub issues with automated diagnostic data collection:
  - Button in top navigation bar to open issue reporting dialog
  - Problem type selector (Frontend UI, HA Integration, Addon, or Samba problems)
  - Markdown-compatible description field
  - Optional data collection: contextual data (URL, navigation history, browser info, console errors), addon logs, and sanitized SRAT configuration
  - Automatic routing to appropriate repository (dianlight/srat or dianlight/hassos-addon) based on problem type
  - Pre-populated GitHub issue URL with diagnostic information
  - Downloads diagnostic files for attachment to the issue
- **Autoupdate with Signature Verification (#358)**: Implemented a new autoupdate mechanism using minio/selfupdate with cryptographic signature verification:
  - Added `--auto-update` flag to automatically download and apply updates without user acceptance
  - Updates are signed with minisign (Ed25519) signatures for security
  - Automatic restart when running under s6 supervision
  - Public key is embedded in the binary for signature verification
  - Build workflow automatically signs all release binaries
- **Allow Guest Setting**: Added new `Allow Guest` boolean setting in Settings → General section to enable anonymous guest access to Samba shares. When enabled, configures Samba with `guest account = nobody` and `map to guest = Bad User` for secure guest authentication.
- **Enhanced SMART Service [#234](https://github.com/dianlight/srat/issues/234)**: Implemented comprehensive SMART disk monitoring and control features including health assessment, temperature monitoring, and attribute tracking.
- **SMB over QUIC Support [#227](https://github.com/dianlight/srat/issues/227)**: Added comprehensive support for SMB over QUIC transport protocol with intelligent system detection and automatic fallback to TCP when QUIC is unavailable.
- **Autoupdate Service**: Implemented a back-end service for automatic updates from GitHub releases, with support for multiple channels (stable, beta, dev) and local development builds.
- **Telemetry Configuration**: Added UI in Settings to configure telemetry modes (Rollbar error tracking), dependent on internet connectivity and user consent.
- **Volume Mount Intelligence**: Enriched volume mount structs with partition and filesystem metadata to enable informed NFS vs CIFS export decisions and implemented proper volume-event handling for cache retry and invalidation. ([#500](https://github.com/dianlight/srat/issues/500))
- **Bidirectional Home Assistant WebSocket**: Introduced client-to-server WebSocket messaging, starting with a `helo` handshake that allows the custom component to announce its identity and version to the backend. ([#508](https://github.com/dianlight/srat/issues/508))
- **Disable SMART Integration Setting**: Added a new setting to disable SMART integration, helping mitigate excessive disk wake-ups in sleeping-disk scenarios. ([#499](https://github.com/dianlight/srat/issues/499))
- **Home Assistant Repairs Proxy Service**: Implemented a backend service to manage Home Assistant repairs via the custom component, with queued commands and lifecycle synchronization over WebSocket. ([#518](https://github.com/dianlight/srat/issues/518))
- **Overlay Helper System Improvements**: Refactored the TourEvents system for better accuracy and type safety, added comprehensive tests, and established frontend maintenance guidelines. ([#515](https://github.com/dianlight/srat/issues/515))
- Add repair service and proxy for Home Assistant integration

### 🐛 Bug Fixes

- **HA Config Flow Discovery Import**: Fixed Supervisor discovery flow import errors by using the new `HassioServiceInfo` module path with a compatibility fallback for older Home Assistant versions.
- **Udev Event Parsing Error Handling**: Improved handling of malformed udev events to prevent spurious error reports to Rollbar. Malformed events with invalid environment data are now logged at debug level instead of error level, reducing noise in error tracking while maintaining visibility for legitimate errors.
- **Issue Report Gist Offloading**: Fixed oversized issue report URLs by replacing large addon log and console error parameters with Gist links, preventing runaway URL growth when diagnostics are large.
- **Mount Point Type Defaulting**: Default missing mount point types on events to avoid NOT NULL constraint failures when persisting mount points.
- **Mount Conversion Type Derivation**: Ensure mount conversions derive mount point type from the mount path to prevent missing type values.
- **WebSocket Loading State**: Report WebSocket SSE loading as active until the socket is connected, and re-enable loading after disconnects.
- **Deterministic Mount Flag Metadata**: Ensure mount-flag metadata for shared options (for example, uid/gid) is derived from a consistent preferred adapter source to avoid nondeterministic descriptions and regex values.
- **Volumes TreeView ID Collisions**: Namespace volume tree item IDs by disk to prevent duplicate partition identifiers from crashing the Volumes tab.
- **Disk FSCK Status Population**: Populate fsck supported/needed fields in disk stats using filesystem service capability and state information.

### 🔄 Breaking Changes

- **Update Engine Replacement**: Replaced jpillora/overseer with minio/selfupdate for binary updates. The new implementation provides more reliable updates with cryptographic signature verification using minisign. Updates will now properly restart the service when running under s6 supervision.
- **SMB over QUIC Default Behavior Change**: The SMB over QUIC feature is now disabled by default. Users must explicitly enable it in the settings to use this functionality. This change aims to enhance security and stability by preventing unintended use of the experimental protocol.
- **Telemetry Service Update**: The telemetry service has been updated to use Rollbar for error tracking and monitoring. This change may require users to review their privacy settings and consent to data collection, as Rollbar collects different types of data compared to the previous telemetry solution.
- **Autoupdate Service Modification**: The autoupdate service has been modified to support multiple update channels (stable, beta, dev) and local development builds. Users may need to reconfigure their update preferences to align with the new channel system.
- **Disk Health Payload Update**: Per-partition disk health now reports `filesystem_state` and no longer includes the redundant `fsck_needed` field.
- **Partition Filesystem Support**: Per-partition disk health no longer includes `fsck_supported`; filesystem support is now reported on partitions as `filesystem_support`.

### 🔧 Maintenance

- **Custom Component Build Tooling**: Added ruff (lint + format) and mypy (type checking) tooling for the HA custom component with `pyproject.toml` configuration, `Makefile` targets (`make check`, `make lint`, `make format`, `make typecheck`), and CI integration in `validate-hacs.yaml`. Fixed all lint and type issues in existing code.
- **Go 1.26 Migration**: Upgraded Go version from 1.25.7 to 1.26.0, adopting new language features:
  - Replaced all `pointer.Bool/String/Int/Uint64/Of/Any()` calls with Go 1.26's built-in `new(expr)` syntax (~268 occurrences) and removed the `xorcare/pointer` dependency
  - Replaced all `interface{}` with `any` alias (147 occurrences) following Go modernizer patterns
  - Replaced `sync.WaitGroup` `Add(1)/Done()` patterns with `WaitGroup.Go()` method in production code
- **TypeScript 6.0 Final Migration**: Updated frontend TypeScript configuration for compatibility with TypeScript 6.0 final (March 23, 2026) and preparation for TypeScript 7.0 (Go-based):
  - Removed all deprecated compiler flags (`experimentalDecorators`, `useDefineForClassFields`, `baseUrl`, `outFile`)
  - Updated ECMAScript target from ES2021 to ES2022 for better modern feature alignment
  - Enabled `noImplicitOverride` strict flag (code already compliant)
  - Code optimizations leveraging TS 6.0 improved type inference (removed 11 unnecessary type assertions)
  - Updated `peerDependencies` to support TypeScript 6.0 final
  - Created comprehensive migration guide (`frontend/TYPESCRIPT_MIGRATION.md`) documenting completed work and remaining tasks for full TS 7.0 readiness
  - Project uses `@typescript/native-preview` (tsgo) for type checking
  - TypeScript 6.0 final is the last JavaScript-based version before the Go-native 7.0 compiler
- Updated dependencies to latest versions to ensure security and compatibility.

### 🏗 Chore

- Replace snapd osutil dependency with internal mount utilities based on moby/sys/mountinfo <!-- cspell:disable-line -->
- Align UI elements to HA [#81](https://github.com/dianlight/srat/issues/81)
- Create the base documentation [#80](https://github.com/dianlight/srat/issues/80)
- Display version from ADDON

## 2025.06.1-dev.801 [ 🧪 Pre-release ]

### ✨ Features

- First Fully functional version ready for first merge.

<!-- release-timestamp: 2026-12-20T20:37:38Z -->
