# Design

## Context

SRAT currently mixes Samba business logic with runtime control details. `ServerProcessService` builds S6 commands (`s6-svc -T ...`) and writes to fixed paths (`/etc/samba/smbusers`, `/etc/exports`, template-driven smb.conf path). It also already contains reusable logic we must keep: dirty-data soft/hard restart decisions, `smbcontrol` reload, `testparm` validation, config generation, and `smbstatus` parsing.

The target architecture (from investigation) is a minimal privileged agent controlled over D-Bus, reusable in SambaNAS2 add-on and haos-extended host. This pass only extracts runtime seams so later passes can add D-Bus/agent without changing behavior.

## Goals / Non-Goals

**Goals:**
- Preserve existing SambaNAS2 add-on behavior.
- Make service control and runtime paths injectable.
- Support S6 now, systemd later, through one interface.
- Keep changes testable on macOS/Linux CI.

**Non-Goals:**
- D-Bus transport, agent process lifecycle, host packaging.

## Decisions

### 1. Introduce a narrow `ServiceManager` interface
Interface (shape):
```go
type ServiceManager interface {
    Start(ctx context.Context, name ServiceName) error
    Stop(ctx context.Context, name ServiceName) error
    Restart(ctx context.Context, name ServiceName) error
    Reload(ctx context.Context, name ServiceName) error
    Status(ctx context.Context, name ServiceName) (ServiceStatus, error)
    Mode() RuntimeMode // s6|systemd|direct
}
```
`ServiceName` is an enum (`smbd`, `nmbd`, `wsddn`, `nfsd`, `srat-server` optional) to avoid arbitrary command execution.

### 2. Keep S6 as default implementation with parity tests
`S6ServiceManager` moves existing argv/timeouts from `serverProcesses` into code-owned definitions. Tests assert command vectors unchanged for add-on mode.

### 3. Add `SystemdServiceManager` for host mode
Uses `systemctl` (or later D-Bus org.freedesktop.systemd1 adapter) behind same interface. Initial implementation may shell `systemctl` through the existing command executor for parity/testing; D-Bus systemd can be an internal follow-up without changing callers.

### 4. Runtime profile
```go
type RuntimeProfile struct {
    Mode           RuntimeMode
    SambaConfigPath string
    SambaUsersMapPath string
    NFSExportsPath string
    // ... explicit paths only
}
```
Profile is selected by config/env (default: current add-on profile).

### 5. No backward-incompatible state update
No DB schema change. No config key rename required; only additive optional config/env.

## Risks / Trade-offs

- **Risk:** subtle restart behavior drift. **Mitigation:** argv parity tests + existing restart/dirty-tracker tests.
- **Risk:** systemd mode untested in CI on macOS. **Mitigation:** unit-test command selection; runtime tests run on Linux/haos target.
- **Trade-off:** interface includes `srat-server` for completeness but agent mode may not manage it.

## Migration Plan

1. Add interface + S6 impl + profile (no call-site change).
2. Switch `ServerProcessService` to injected manager/profile.
3. Add systemd impl + tests.
4. Keep default config as S6.

Rollback: revert wiring to S6 impl; no data migration.

## Open Questions

- Whether systemd control should use `systemctl` binary or systemd D-Bus in the first host build (both fit behind interface).
