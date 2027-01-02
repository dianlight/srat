# Proposal

## Why

SRAT needs a minimal privileged control plane that can be reused in two deployment modes without duplicating Samba management logic:
- **haos-extended host mode:** agent runs on host at boot and exposes management over system D-Bus.
- **SambaNAS2 add-on mode:** agent can run next to `srat-server` (same container) and expose the same interface.

Investigation findings (2027-01-02, SRAT repo + HAOS/Supervisor source inspection):
- HA Core container mounts host D-Bus (`/run/dbus` bind, read-only) via Supervisor.
- HA Supervisor apps can mount host D-Bus when `host_dbus: true` (SambaNAS2 already enables it).
- SRAT already contains reusable Samba logic (config generation, `testparm` validation, `smbcontrol` reload, `smbstatus` parsing, share/user services) but it is coupled to S6/container paths.
- Existing external D-Bus Samba managers (e.g. system-config-samba) are not drop-in for HAOS/SRAT; SRAT Go backend is the better base.

This pass adds the agent and D-Bus contract. It does not require `srat-server` to switch to it yet.

## What Changes

- Add new `srat-agent` executable (Go, same repo) providing a minimal privileged D-Bus service.
- Define versioned D-Bus contract (bus name + interfaces) for: health/version/capabilities, Samba service control, config validation/apply, and status/session readouts.
- Implement thin-agent scope: **privileged host operations only**; no ownership of SRAT DB/config domain model.
- Reuse SRAT runtime/service-manager abstraction from 057 for `s6` and `systemd` execution.
- Provide host packaging artifacts for haos-extended (systemd unit + D-Bus policy) and add-on/container run mode.
- Add security constraints: allowlisted operations, no shell passthrough, strict input validation, explicit bus-name ownership rules.

## Capabilities

### New Capabilities

- `srat-dbus-agent`: Minimal D-Bus SRAT agent for privileged Samba/host operations.

### Modified Capabilities

- none (server continues existing path; pass 3 integrates).

## Non-Goals

- No full SRAT DB/config ownership move into agent.
- No custom-component D-Bus transport yet.
- No forced cutover of SambaNAS2 to agent.
- No REST API in agent.

## Impact

- **Backend:** new `cmd/srat-agent`, internal dbus server package, reuse service/runtime packages.
- **HAOS packaging (external repo follow-up):** systemd unit and D-Bus policy files (artifacts defined here).
- **Compatibility:** additive; existing srat-server and WebSocket integration keep working.
- **Security:** agent is privileged; interface must be narrow and auditable.
