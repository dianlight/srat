# Tasks

## 1. Client abstraction

- [ ] 1.1 Add `internal/agentclient` abstraction and `DirectLegacyAdapter` wrapping current privileged ops — verified by parity unit tests.
- [ ] 1.2 Add D-Bus client implementation for `io.dianlight.Srat` (`Ping/GetCapabilities/Service control/Status/Config ops`) — verified by integration tests with mock bus.
- [ ] 1.3 Add mode config (`auto|dbus-only|local-agent|direct-legacy`) with default `auto` — verified by config tests.

## 2. Discovery and fallback lifecycle

- [ ] 2.1 Implement bus/name discovery and readiness probe with timeout/backoff — verified by tests.
- [ ] 2.2 Implement local agent subprocess spawn when no agent is available; track spawned ownership — verified by tests.
- [ ] 2.3 Ensure server does not stop or replace a host-owned/external agent — verified by tests.
- [ ] 2.4 Handle D-Bus unavailable case per selected fallback (private bus or direct-legacy) with clear logs — verified by tests.

## 3. Server integration

- [ ] 3.1 Route `ServerProcessService` privileged operations through agent client abstraction — verified by existing service tests.
- [ ] 3.2 Keep domain logic (dirty tracker, config generation decisions) in server; agent executes privileged actions only — verified by code review/tests.
- [ ] 3.3 Wire startup/shutdown in `cmd/srat-server` and add-on scripts for same-container ordering — verified by smoke test.

## 4. Verification and compatibility

- [ ] 4.1 Run backend lint/test gates and affected package tests — verified by green run.
- [ ] 4.2 Add/refresh docs for modes and deployment scenarios (host agent, add-on agent, fallback) — verified by doc review.
- [ ] 4.3 Run test-remote-environment skill flow for add-on and haos-extended scenarios before marking complete — verified by remote test report.
