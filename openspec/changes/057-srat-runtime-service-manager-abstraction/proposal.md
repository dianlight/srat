# Proposal

## Why

SRAT's backend currently controls Samba/NFS/WS/WSDD services through hardcoded S6 commands and container-specific paths (e.g. `s6-svc` under `/run/s6-rc/servicedirs/*`, `/etc/samba/smbusers`, `/etc/exports`). This couples the reusable Samba management logic to the SambaNAS2 add-on container runtime and blocks two targets: (1) running the same logic as a minimal host agent on haos-extended (systemd), and (2) exposing that logic through a stable local control plane (D-Bus) without rewriting business rules.

This is pass 1 of 3 for the SRAT agent architecture. It introduces a runtime abstraction with no behavior change for existing add-on users.

## What Changes

- Add a runtime service-manager abstraction for supervised processes (`Start/Stop/Restart/Reload/Status` and command capability checks) with an S6 implementation that preserves current command semantics and timeouts.
- Add a runtime profile/path abstraction for Samba/NFS/user-map/export/config locations and runtime mode (addon container vs host) so services do not hardcode container-only paths.
- Refactor `ServerProcessService` (and narrow call sites) to depend on the abstraction; keep default add-on wiring on S6.
- Add a `systemd` manager implementation behind the same interface for host/agent use (not default in add-on mode).
- Add tests covering S6 command selection parity, systemd command selection, and path/profile resolution.

## Capabilities

### New Capabilities

- `srat-runtime-service-manager`: Runtime-agnostic service control and path/profile selection for SRAT server/agent.

### Modified Capabilities

- `srat-server-process-control` (implementation detail): server process control uses an injected manager/profile instead of hardcoded S6 paths.

## Non-Goals

- No D-Bus API yet.
- No new `srat-agent` binary yet.
- No change to SambaNAS2 default runtime behavior.
- No change to the custom component transport.
- No host account/identity model redesign beyond path/profile injection points.

## Impact

- **Backend:** `backend/src/service/server_process_service.go`, new internal runtime/servicemanager packages, state/config wiring.
- **Compatibility:** default add-on mode keeps S6 commands/timeouts and existing config file targets.
- **Risks:** command parity regressions; mitigated by unit tests that assert exact S6 argv and existing integration test flow.
- **Dependencies:** none external; prepares pass 2 (agent) and pass 3 (server->agent D-Bus).
