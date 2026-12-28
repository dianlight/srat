<!-- START doctoc generated TOC please keep comment here to allow auto update -->
<!-- DON'T EDIT THIS SECTION, INSTEAD RE-RUN doctoc TO UPDATE -->

- [SRAT Settings Documentation](#srat-settings-documentation)
  - [General Settings](#general-settings)
    - [Hostname](#hostname)
    - [Workgroup](#workgroup)
    - [Local Master](#local-master)
    - [Compatibility Mode](#compatibility-mode)
    - [Allow Guest](#allow-guest)
    - [Samba mDNS Announce](#samba-mdns-announce)
  - [Network Settings](#network-settings)
    - [Devices](#devices)
      - [Bind All Interfaces](#bind-all-interfaces)
      - [Interfaces](#interfaces)
      - [Multi Channel](#multi-channel)
      - [SMB over QUIC](#smb-over-quic)
    - [Access Control](#access-control)
      - [Allow Hosts](#allow-hosts)
  - [Telemetry Settings](#telemetry-settings)
    - [Telemetry Mode](#telemetry-mode)
  - [Home Assistant Settings](#home-assistant-settings)
    - [Export Stats to Home Assistant](#export-stats-to-home-assistant)
    - [Advertise to Home Assistant](#advertise-to-home-assistant)
    - [Use Home Assistant mDNS Proxy](#use-home-assistant-mdns-proxy)
    - [Use Network File System for Home Assistant Integration (Experimental)](#use-network-file-system-for-home-assistant-integration-experimental)
    - [Configuration Change Detection](#configuration-change-detection)
  - [Alerts Settings](#alerts-settings)
    - [Protected Mode Alert](#protected-mode-alert)
    - [Add-on Configuration Changed Alert](#add-on-configuration-changed-alert)
    - [Custom Component Alerts (Lab)](#custom-component-alerts-lab)
    - [Ignoring Alerts](#ignoring-alerts)
  - [Implementation Details](#implementation-details)
    - [Template Generation](#template-generation)
    - [back-end Storage](#back-end-storage)
    - [API Endpoint](#api-endpoint)
    - [Frontend Integration](#frontend-integration)
    - [Lab Feature Tiers (Alpha/Beta)](#lab-feature-tiers-alphabeta)
    - [Environment Variables](#environment-variables)
  - [Related Documentation](#related-documentation)

<!-- END doctoc generated TOC please keep comment here to allow auto update -->

# SRAT Settings Documentation

This document provides detailed information about all SRAT settings available in the web UI and REST API.

## General Settings

### Hostname

- **Type**: String
- **Default**: System hostname
- **Description**: The NetBIOS name for this Samba server (max 15 characters, alphanumeric and hyphens)
- **Example**: `sambanas` or `home-nas`

### Workgroup

- **Type**: String
- **Default**: `NOWORKGROUP`
- **Description**: The Windows workgroup name for this Samba server (max 15 characters, alphanumeric and hyphens)
- **Example**: `WORKGROUP` or `HOMELAB`

### Local Master

- **Type**: Boolean
- **Default**: `true`
- **Description**: When enabled, this server will participate in local master browser elections
- **Impact**: Affects network browsing and server visibility on Windows networks

### Compatibility Mode

- **Type**: Boolean
- **Default**: `false`
- **Description**: When enabled, allows older SMB/CIFS clients (NT1 protocol) to connect. Useful for legacy devices
- **Impact**: Security - disabling this is more secure as NT1 is deprecated
- **NBT transport**: On Samba 4.23+, enabling this also adds the `nbt` transport (`server smb transports = tcp, nbt`, plus `, quic` when SMB over QUIC is on), re-enabling NetBIOS on port 139, which Samba 4.23+ disables by default. On Samba < 4.23 the `nbt` transport is already enabled by default, so no `server smb transports` line is emitted there.

### Allow Guest

- **Type**: Boolean
- **Default**: `false`
- **Description**: When enabled, allows anonymous guest access to Samba shares
- **Configuration**: When enabled, the following settings are added to the Samba global configuration:
  - `guest account = nobody` - Sets the guest account to the 'nobody' user
  - `map to guest = Bad User` - Maps unknown users to the guest account
- **Security Implications**:
  - Enabling this allows unauthenticated access to shares marked as `guest ok`
  - The guest account is mapped to the 'nobody' user for security isolation
  - Only enable if you trust all clients on your network or have proper firewall rules
- **UI Location**: Settings → General → Allow Guest toggle
- **API Field**: `allow_guest` (boolean)

### Samba mDNS Announce

- **Type**: Boolean
- **Default**: `false`
- **Description**: Master switch for announcing the Samba server on the local network as an `_smb._tcp` mDNS/Zeroconf service. When enabled, other devices can discover the server automatically.
- **Implementation**: The announcement is performed either by the Home Assistant custom component (when `use_component_mdns_proxy` is enabled) or directly by the SRAT add-on (when `use_component_mdns_proxy` is disabled). See [Use Home Assistant mDNS Proxy](#use-home-assistant-mdns-proxy) below.
- **Service Details**:
  - Service type: `_smb._tcp`
  - Domain: `local.`
  - Port: `445`
  - TXT record: `path=/`
  - Instance name: derived from the Samba hostname using NetBIOS sanitization (uppercase, truncate to 15 characters, replace non-alphanumeric characters with `-`)
- **Requirements**: At least one eligible network interface must be available
- **Interface Filtering (direct mode only)**:
  - Loopback interfaces are excluded
  - Down interfaces are excluded
  - Container/virtual interfaces (`docker*`, `veth*`, `hassio*`, `br-*`) are excluded
  - The `interfaces` whitelist can restrict registration to specific interfaces
- **UI Location**: Settings → General → Samba mDNS Announce
- **API Field**: `mdns_registration` (boolean)

## Network Settings

### Devices

#### Bind All Interfaces

- **Type**: Boolean
- **Default**: `false`
- **Description**: When disabled (default), Samba only binds to specified interfaces. When enabled, binds to all available interfaces
- **Interfaces**: Configure specific network interfaces when this is disabled

#### Interfaces

- **Type**: String Array
- **Default**: Empty (requires binding all interfaces or explicit selection)
- **Description**: List of network interfaces to bind to (for example, `eth0`, `wlan0`). **Note**: Interface names are automatically resolved to IP addresses during Samba configuration generation. This ensures that when IPv4 is preferred (via `--ipv4-only` flag), only IPv4 addresses are used. The loopback address `127.0.0.1` is always included regardless of this list.
- **Example**: `["eth0", "docker0"]` (these will be converted to IPs like `192.168.1.10 172.17.0.1` in `smb.conf`)

#### Multi Channel

- **Type**: Boolean
- **Default**: `false`
- **Description**: Enables SMB3 multi-channel support for improved performance with multiple network paths

#### SMB over QUIC

- **Type**: Boolean
- **Default**: `true`
- **Description**: Enables QUIC transport protocol for SMB3 (requires Samba 4.23.0+)
- **Performance**: Can provide better performance and lower latency for remote connections
- **Requirements**: Requires Samba 4.23.0 or later

### Access Control

#### Allow Hosts

- **Type**: String Array (IPv4 CIDR, IPv6 CIDR, or single IPs)
- **Default**: Common private subnets
- **Description**: Network addresses/CIDR blocks allowed to connect to Samba
- **Examples**:
  - `192.168.1.0/24` - Allow entire subnet
  - `10.0.0.0/8` - Allow class A private range
  - `fe80::/10` - Allow IPv6 link-local

## Telemetry Settings

### Telemetry Mode

- **Type**: Enum
- **Options**:
  - `Ask` - Prompt user on first run
  - `All` - Send all telemetry data
  - `Errors` - Send only error data
  - `Disabled` - Do not send any telemetry
- **Default**: `Ask`
- **Description**: Controls what usage data and error reports are sent for improvement and debugging

## Home Assistant Settings

### Export Stats to Home Assistant

- **Type**: Boolean
- **Default**: `true`
- **Description**: When enabled, exports share statistics and Samba server statistics to Home Assistant as entities

### Advertise to Home Assistant

- **Type**: Boolean
- **Default**: `false`
- **Description**: When enabled, the add-on advertises itself via Supervisor discovery so the SRAT custom component can discover it automatically. Only enable this after installing the custom component. When disabled (default), no discovery message is sent, so Home Assistant never attempts a `srat` config flow and never logs "Cannot find integration srat" on restart.
- **Requirements**: The SRAT custom component must be installed for discovery to succeed
- **UI Location**: Settings → HomeAssistant → Advertise to Home Assistant
- **API Field**: `enable_ha_discovery` (boolean)

### Use Home Assistant mDNS Proxy

- **Type**: Boolean
- **Default**: `true`
- **Description**: Selects the mDNS implementation. When enabled (and the [Samba mDNS Announce](#samba-mdns-announce) master switch is on), the Home Assistant custom component registers the Samba server as an `_smb._tcp` mDNS/Zeroconf service on the Home Assistant instance. When disabled, the SRAT add-on registers the service directly instead, which works without the custom component.
- **Requirements**:
  - The Samba mDNS Announce master switch must be enabled (see General settings)
  - For component proxy mode: the Home Assistant custom component must be installed and connected, and Home Assistant must have a working Zeroconf/mDNS stack
- **Availability**:
  - The toggle is disabled when the master switch is off
  - The toggle is disabled when the custom component is not connected
- **UI Location**: Settings → HomeAssistant → Use Home Assistant mDNS Proxy
- **API Field**: `use_component_mdns_proxy` (boolean)

### Use Network File System for Home Assistant Integration (Experimental)

- **Type**: Boolean
- **Default**: `false`
- **Status**: ⚠️ **Experimental Feature**
- **Description**: When enabled, Home Assistant will mount shares using NFS protocol instead of SMB/CIFS. This can provide better performance and efficiency for Home Assistant integrations.
- **Requirements**:
  - NFS server must be properly configured on the system
  - The `exportfs` command must be available on the system
  - Network File System support must be available in Home Assistant
- **Availability**:
  - If the `exportfs` command is not found on the system, this setting will automatically be disabled (set to `false`) and cannot be enabled
  - The system checks for NFS availability when the setting is updated
- **Benefits**:
  - Potentially better performance compared to SMB/CIFS
  - Lower overhead for Home Assistant operations
  - Native Linux protocol for file sharing
- **Considerations**:
  - This is an experimental feature and may have compatibility issues
  - Ensure your Home Assistant setup supports NFS mounts
  - Test thoroughly before using in production environments
  - The setting will be automatically disabled if NFS tools are not available
- **UI Location**: Settings → HomeAssistant → Use NFS for HA
- **API Field**: `ha_use_nfs` (boolean)

### HA Native Storage Mode (Lab)

- **Type**: Enum (`off`, `on`, `auto`)
- **Default**: `auto`
- **Status**: ⚠️ **Lab feature** (shown only when Experimental Lab Mode is on)
- **Description**: Chooses the backend used for local disks. `auto` offers both the SRAT local mount and the Home Assistant mount API when the detected HA version supports native local-disk storage (HA preselected) and keeps HA mount detection on. `on` offers only the Home Assistant backend and requires version support; when unsupported, nothing can be mounted and the volumes page shows a "not supported on this HA version" warning. `off` offers only the SRAT local backend and disables HA path detection.
- **Requirements**: The Home Assistant backend requires Supervisor >= 2026.10.1 and Home Assistant Core >= 2026.11.0. The capability is detected at runtime and defaults to unsupported until both versions are known.
- **Related capability**: `GET /api/capabilities` reports `ha_native_storage_supported` (boolean) and `ha_native_storage_mode_effective` (the configured mode after defaults).
- **Ownership**: Disks mounted through Home Assistant are recorded with `ha_mount_name`; SRAT can unmount only those. Format, check and relabel stay blocked for every HA-backed mount point.
- **UI Location**: Settings → General → HA Native Storage (lab)
- **API Field**: `ha_native_storage_mode` (enum)

### Configuration Change Detection

- **Purpose**: Automatically detects when the addon's configuration has changed externally and notifies the user
- **How It Works**:
  - **Primary Detection**: Listens to Home Assistant Supervisor events for configuration changes
  - **Fallback Detection**: Uses file system monitoring (fsnotify) to detect changes to the configuration file on disk
  - **Deduplication**: Changes are deduplicated using content hashing to avoid duplicate notifications from the same change
- **Detection Behavior**:
  - Configuration changes can occur externally (for example, via Home Assistant UI or API)
  - When a change is detected, a manifest Repair issue `addon_config_changed` is automatically created
  - The Repair issue provides users with a convenient way to reload the addon through the Home Assistant UI
- **User Notification**:
  - A yellow warning banner appears at the top of the SRAT web UI when a configuration change is detected
  - The banner reads: "The addon configuration has been updated. Please reload the page to apply changes."
  - Contains an "Ignore" button to dismiss the banner
  - Contains a "Reload" button to immediately reload the web UI
- **Auto Dismiss**:
  - The banner automatically dismisses when the user reloads the web page
  - This prevents stale notifications after the configuration has been applied
- **Repair Issue Lifecycle**:
  - The Repair issue `addon_config_changed` is automatically created when a change is detected
  - The issue is automatically resolved (closed) when the addon is reloaded or restarted
  - Users can also manually resolve the issue through Home Assistant's Repairs interface
- **Technical Details**:
  - The system monitors the `/homeassistant/custom_components/srat/manifest.json` file for changes
  - Configuration file changes trigger a `app_config_changed` WebSocket event sent to connected clients
  - Detection is event-driven and low-overhead, using efficient file watching and content hashing

## Alerts Settings

- **UI Location**: Settings → Alerts
- **Purpose**: Master switches for every alert SRAT raises in the dashboard
  and in Home Assistant. Turning an alert off dismisses any existing problem
  and suppresses future ones until re-enabled.

### Protected Mode Alert

- **Type**: Boolean
- **Default**: `true`
- **Description**: Warns while the add-on runs in protected mode, when no
  disks can be mounted. Raised as problem `protected_mode` with error
  severity, so it surfaces as an ignorable Home Assistant repair issue when
  the custom component is connected, or as a persistent notification
  otherwise.
- **API Field**: `alert_protected_mode` (boolean)

### Add-on Configuration Changed Alert

- **Type**: Boolean
- **Default**: `true`
- **Description**: Enables the `addon_config_changed` problem raised by
  [Configuration Change Detection](#configuration-change-detection).
- **API Field**: `alert_addon_config_changed` (boolean)

### Custom Component Alerts (Lab)

- **Type**: Boolean
- **Default**: `true`
- **Description**: Enables the `custom_component_restart_required` and
  `custom_component_missing` problems.
- **Availability**: Only shown when lab mode is enabled (and hidden in
  production builds, like all `ha_custom_component` alpha surfaces).
- **API Field**: `alert_custom_component` (boolean)

### Ignoring Alerts

- Ignoring an alert (dashboard Ignore button, or ignoring the Home Assistant
  repair issue) suppresses it permanently: the backend stores the ignore and
  never re-raises the alert, nor notifies Home Assistant about it again.
- Dismissing/resolving an alert only hides it once; it is raised again on the
  next reconcile while its condition still holds.
- Re-enable an ignored alert from Settings → Alerts, or re-arm it from the
  dashboard (Re-enable button on ignored issues).

## Implementation Details

### Template Generation

The `AllowGuest` setting is rendered into the Samba configuration file during template generation via the smb.gtpl template:

```gotmpl
username map = /etc/samba/smbusers
{{if .allow_guest -}}
guest account = nobody
map to guest = Bad User
{{- end }}
```

SRAT also generates `/etc/samba/smbusers` on startup and on user/config changes. This file contains mappings for usernames that include spaces, mapping each Samba username to a normalized Unix username with spaces removed.

Example:

```text
johndoe = "john doe"
```

### back-end Storage

Settings are stored in the database and mapped between:

- **DTO Layer**: `dto.Settings.AllowGuest` (pointer to boolean with default false)
- **Config Layer**: `config.Config.AllowGuest` (boolean)
- **Database**: `Property` table with key `"AllowGuest"`

### API Endpoint

- **Path**: `/api/settings`
- **Method**: `GET` (retrieve), `PATCH` (update)
- **Field Name**: `allow_guest`
- **Request Example**:

  ```json
  {
    "allow_guest": true
  }
  ```

### Frontend Integration

- **Location**: Settings page → General section
- **Component**: SwitchElement (toggle switch)
- **Label**: "Allow Guest"
- **ID**: `allow_guest`

### Lab Feature Tiers (Alpha/Beta)

Lab-gated settings are managed through a central feature registry in the Go
back-end (`GET /api/lab_features`) instead of a single flat
`experimental_lab_mode` switch. Every lab feature is assigned a maturity tier
that determines its availability:

- **Beta** — visible when the `experimental_lab_mode` setting is enabled, in
  any build. Currently: HDIdle per-disk control (`hdidle`), the smb.conf view
  (`smb_conf`), SMB over QUIC (`smb_over_quic`), Use NFS for Home Assistant
  (`ha_use_nfs`), add-on side mDNS registration (`addon_mdns`), and share
  subfolders (`share_subfolders`, see [Share Subfolders](SHARE_SUBFOLDERS.md)).
- **Alpha** — development and prerelease builds only; completely unreachable
  in release (production) builds regardless of Lab Mode. Currently: Home
  Assistant custom-component tools (`ha_custom_component`).
- **GA (promoted)** — the feature is enabled by default and is removed from
  the registry; its Lab Mode gating is deleted from the code.

Enforcement is server-side only: alpha features are omitted from
`GET /api/lab_features` and rejected with HTTP 403 by gated handlers in production
builds, so no frontend environment logic is required for correctness. The
frontend consumes the registry through the `useLabFeatures()` hook
(`isAvailable(key)`) to show or hide lab-gated UI.

### Environment Variables

These variables tune back-end behavior outside the settings UI. They are read
once at startup.

- `SRAT_LOG_BODIES` — re-enables HTTP request/response body logging for
  debugging (`true` to enable, anything else disables). Bodies are **not**
  logged by default because they may contain credentials (Samba user
  passwords, HA mount password) that bypass the `Secret` masking applied at
  the struct level. Only enable temporarily while troubleshooting, and never
  in production with real credentials.

  ```bash
  SRAT_LOG_BODIES=true ./srat-server
  ```

- `SRAT_MOCK` — enables mock mode for tests (`true`).
- `SRAT_INGRESS_ORIGIN` — Home Assistant frontend origin trusted for
  CORS/WebSocket in add-on mode.
- `SRAT_ALLOWED_ORIGINS` — comma-separated extra trusted origins.
- `SUPERVISOR_NETWORK` — allowed Supervisor network CIDR/IPs for the Home
  Assistant IP allowlist.

## Related Documentation

- [SMB over QUIC Implementation](SMB_OVER_QUIC_IMPLEMENTATION.md)
- [Telemetry Configuration](TELEMETRY_CONFIGURATION.md)
- [Home Assistant Integration](HOME_ASSISTANT_INTEGRATION.md)
