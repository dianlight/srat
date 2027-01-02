# Tasks

## 1. D-Bus contract and agent skeleton

- [ ] 1.1 Define D-Bus bus name, object path, and versioned interface XML/spec for `Manager1` and `Samba1` — verified by spec/doc review.
- [ ] 1.2 Add `cmd/srat-agent` entrypoint with lifecycle/logging and runtime profile selection — verified by build.
- [ ] 1.3 Implement D-Bus service registration and ownership handling (fail-safe when name already owned) — verified by unit/integration test.

## 2. Privileged operations

- [ ] 2.1 Implement service control methods via `ServiceManager` (S6/systemd) — verified by tests.
- [ ] 2.2 Implement `GetStatus()` using existing smbstatus parsing logic — verified by tests.
- [ ] 2.3 Implement config validation/apply with atomic write + testparm + rollback — verified by tests.
- [ ] 2.4 Implement capabilities/version/deployment mode reporting — verified by tests.

## 3. Packaging and policy

- [ ] 3.1 Add host systemd unit and D-Bus policy artifacts/examples for haos-extended — verified by lint/static review.
- [ ] 3.2 Add add-on container startup script wiring (disabled by default / behind mode flag) — verified by container smoke test.
- [ ] 3.3 Document security boundary and allowed callers — verified by docs.

## 4. Verification

- [ ] 4.1 Run backend lints/tests (`go test`, repo-required checks) — verified by green run.
- [ ] 4.2 Run test-remote-environment skill flow for HAOS/add-on target validation when implementing — verified by remote test report.
