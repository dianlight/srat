# Design

## Context

Pass 057 provides runtime manager abstraction. Pass 058 provides `srat-agent` over D-Bus. The server must now consume that contract without breaking existing add-on behavior.

Constraints/findings:
- D-Bus name has one active owner.
- Host agent (haos-extended) may already own name at boot.
- In add-on container there may be no usable host system bus policy for owning the custom name; or host_dbus may be available depending on config.
- User requirement: "If no dbus namespace exists the server can start the agent itself".

## Goals / Non-Goals

**Goals:**
- Transparent server behavior across host/add-on modes.
- No backward incompatibility in default upgrade.
- Deterministic startup and conflict handling.

**Non-Goals:**
- Making custom component talk D-Bus directly (future pass).

## Decisions

### 1. Agent client interface in server
```go
type PrivilegedAgent interface {
    Ping(ctx context.Context) error
    GetCapabilities(ctx context.Context) ([]string, error)
    StartService(ctx context.Context, name string) error
    StopService(ctx context.Context, name string) error
    RestartService(ctx context.Context, name string) error
    ReloadService(ctx context.Context, name string) error
    GetSambaStatus(ctx context.Context) (*dto.SambaStatus, error)
    ValidateConfig(ctx context.Context, payload ConfigPayload) error
    ApplyConfig(ctx context.Context, payload ConfigPayload) error
    Close() error
}
```
Implementations: `DBusAgentClient`, `LocalProcessAgent` (starts subprocess and connects), `DirectLegacyAdapter` (wraps existing in-process logic).

### 2. Mode selection (`auto` default)
- `auto`:
  1. If configured D-Bus address/name is reachable and owned, use it.
  2. If name not owned but D-Bus is usable, start local agent and wait for registration.
  3. If D-Bus unavailable, start local agent over private unix socket/session bus (or fall back to direct legacy adapter if agent cannot run).
- `dbus-only`: fail fast with actionable error.
- `local-agent`: always start local agent.
- `direct-legacy`: current behavior (escape hatch).

### 3. Startup/lifecycle
- Server tracks whether it spawned the agent (`spawnedByServer=true`).
- Only spawned agent is stopped by server on graceful shutdown.
- Readiness probe: `Ping` + `GetCapabilities` with timeout/backoff.
- If host-owned agent disappears, server retries discovery; does not kill host agent.

### 4. Same-container add-on mode
Preferred order in S6: start `srat-agent` (or server spawns it). Server blocks briefly on readiness before first privileged op. This matches "agent register before server start/use".

### 5. Host mode
On haos-extended, systemd starts `srat-agent` at boot and owns bus name. Server detects existing owner and connects; it never spawns a second agent.

### 6. Backward compatibility
- Default remains functional for existing SambaNAS2 installs.
- No DB schema changes.
- Config keys additive.
- Legacy direct path retained for one deprecation window.

## Risks / Trade-offs

- **Startup race/deadlock:** mitigated by bounded wait, clear status logs, fallback mode.
- **Dual implementation drift (direct vs agent):** mitigated by routing through one abstraction and parity tests.
- **D-Bus unavailable in minimal env:** mitigated by private bus/local fallback or direct-legacy escape hatch.

## Migration Plan

1. Add abstraction + direct-legacy adapter (no behavior change).
2. Add D-Bus client.
3. Add local agent spawn/fallback.
4. Flip default to `auto`.
5. Keep `direct-legacy` until two stable releases.

Rollback: set mode `direct-legacy`.

## Open Questions

- For no-system-bus environments, prefer private D-Bus socket or in-process adapter as the "local agent" fallback? (Private socket keeps one protocol; in-process is simpler.)
- Should the enabler add-on expose host agent only when no host owner exists, or be a separate explicit mode?
