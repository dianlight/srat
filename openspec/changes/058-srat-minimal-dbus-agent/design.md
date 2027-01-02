# Design

## Context

Pass 057 extracts runtime/service control seams. This pass introduces a minimal `srat-agent` that exposes privileged operations over D-Bus. The agent is intended to run:
- on haos-extended host (systemd, host system bus), and
- inside SambaNAS2 add-on container (same container as server initially) when needed.

Key findings:
- Core has `/run/dbus` mounted (ro). Add-ons get it with `host_dbus: true`.
- D-Bus well-known name ownership is exclusive.
- Socket mount does not guarantee permission; D-Bus policy and container confinement still apply.
- SRAT already has logic for `testparm`, `smbcontrol` reload, `smbstatus -j`, config generation.

## Goals / Non-Goals

**Goals:**
- Define stable D-Bus contract for SRAT privileged ops.
- Implement thin, auditable agent.
- Support host systemd and add-on container runtime.
- Make integration safe when both host and add-on agent are present.

**Non-Goals:**
- Owning SRAT SQLite DB or share/user domain model.
- Replacing SRAT REST/WebSocket UI.

## Decisions

### 1. Bus name and interfaces
Bus name: `io.dianlight.Srat`

Objects/interfaces (versioned):
- `io.dianlight.Srat.Manager1`
  - `Ping() -> s`
  - `GetVersion() -> s`
  - `GetCapabilities() -> as`
  - `GetDeploymentMode() -> s` (`host|addon|local`)
- `io.dianlight.Srat.Samba1`
  - `GetStatus() -> s` (JSON payload from smbstatus parser)
  - `TestConfig(configPath|payload mode TBD) -> (b, s)`
  - `ApplyConfig(payload) -> (b, s)` (atomic write+validate+reload/restart policy)
  - `Reload() -> (b, s)`
  - `Restart() -> (b, s)`
  - `Start() -> (b, s)`
  - `Stop() -> (b, s)`

(Exact signatures finalized in implementation spec; keep versioned names stable.)

### 2. Thin-agent boundary
Agent owns only privileged/host-execution operations:
- execute allowlisted service actions via ServiceManager (057)
- validate/apply Samba/NFS config files atomically
- read Samba status
- report health/capabilities

Agent does NOT own:
- SRAT DB, share/user CRUD semantics, migrations
- frontend/API session model
- Supervisor-specific business rules

### 3. Ownership and conflict rule
- Single D-Bus well-known name owner.
- Host agent is preferred owner on haos-extended.
- Add-on/standby agent must not replace host owner; if name already owned, it enters standby or exits non-destructively (configurable).
- Clients select by name availability + `GetCapabilities()`.

### 4. Security
- D-Bus policy file shipped for host install (allow root/agent owner; allow intended callers).
- No arbitrary command/method args; only enum service names and validated payloads.
- Config apply uses temp file + `testparm` + atomic rename + backup/rollback.
- Audit log for mutating operations.

### 5. Packaging/runtime
- Host: systemd unit `srat-agent.service`, enabled at boot on haos-extended image.
- Add-on: executable bundled in image; started by s6/init script when mode requires.
- Same binary, different runtime profile.

## Risks / Trade-offs

- **D-Bus policy/app confinement risk:** may work in one context but not another. Mitigation: explicit policy + smoke tests on HAOS VM and add-on.
- **Name conflict:** two agents present. Mitigation: deterministic ownership and standby mode.
- **Over-broad interface:** security risk. Mitigation: thin allowlisted API.

## Migration Plan

1. Land agent binary + interface behind feature flag.
2. Run in host test image only.
3. Add add-on mode after pass 3 integration.
4. No state migration.

Rollback: stop agent service; srat-server continues existing direct mode.

## Open Questions

- Whether config apply should accept full file payloads or typed config fragments (payloads are simpler for first pass).
- Whether to use systemd D-Bus for service control in host mode or `systemctl` behind manager (manager abstracts either).
