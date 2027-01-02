# Proposal

## Why

After pass 058 introduces `srat-agent`, `srat-server` must be able to use it transparently without breaking existing SambaNAS2 deployments. The target behavior:
- when a D-Bus agent is available, server uses it;
- when no D-Bus agent/name is available, server can start the agent itself (local fallback) so behavior remains functional;
- in haos-extended host mode, the host agent may already own the name and server must not start a conflicting agent.

This preserves backward compatibility while enabling one control contract across add-on and host deployments.

## What Changes

- Add an agent client abstraction in `srat-server` with two backends: D-Bus client (`io.dianlight.Srat`) and local fallback.
- Implement startup discovery: detect system/private bus availability and well-known name ownership.
- Implement fallback lifecycle: if no agent is reachable/ownable, server starts a local `srat-agent` instance (subprocess) and waits for readiness; server stops it on shutdown only when it started it.
- Add configuration mode: `auto` (default), `dbus-only`, `local-agent`, `direct-legacy` (temporary escape hatch).
- Integrate privileged operations in server through the abstraction (service control/status/config apply hooks) while keeping domain logic in server.
- Add add-on startup ordering for same-container mode (agent ready before server uses it) and host-mode detection for haos-extended.

## Capabilities

### New Capabilities

- `srat-server-agent-lifecycle`: Server-side agent discovery, D-Bus client use, and local fallback startup.

### Modified Capabilities

- `srat-server-process-control`: privileged ops routed through agent client abstraction in supported modes.

## Non-Goals

- No removal of legacy direct mode in first release (keep as escape hatch).
- No custom component D-Bus transport in this pass (can be a follow-up).
- No host DB/config ownership transfer.

## Impact

- **Backend:** server startup wiring, new agent client package, server process service integration, config flags.
- **Add-on:** s6 service startup scripts/order may be updated for agent+server.
- **Compatibility:** `auto` mode preserves working default by starting local agent when bus/name unavailable.
- **Risk:** startup deadlock/race; mitigated by readiness timeout, clear logs, fallback to legacy direct mode (configurable).
