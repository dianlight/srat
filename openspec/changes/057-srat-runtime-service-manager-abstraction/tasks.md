# Tasks

## 1. Runtime abstraction

- [ ] 1.1 Add `internal/servicemanager` package with `ServiceManager` interface, service names, runtime mode, and error types — verified by Go unit tests.
- [ ] 1.2 Implement `S6ServiceManager` with command vectors/timeouts matching current `serverProcesses` behavior — verified by argv parity tests.
- [ ] 1.3 Implement `SystemdServiceManager` command mapping for `smbd`/`nmbd`/`wsddn`/`nfsd` (`start/stop/restart/reload/status`) — verified by unit tests.
- [ ] 1.4 Add runtime profile/path resolver (addon default, host profile) with no change to default add-on paths — verified by unit tests.

## 2. ServerProcessService refactor

- [ ] 2.1 Inject manager/profile into `ServerService` and replace hardcoded `s6-svc` command selection — verified by existing server process tests.
- [ ] 2.2 Replace hardcoded `sambaUsersMapFile`/`nfsExportsFile` with profile paths — verified by tests.
- [ ] 2.3 Keep `smbcontrol` reload and `testparm` validation behavior unchanged — verified by tests.

## 3. Compatibility verification

- [ ] 3.1 Run `go test` for affected backend packages and full backend test gate used by SRAT — verified by green run.
- [ ] 3.2 Run linter/format checks required by repo before handoff — verified by green run.
- [ ] 3.3 Document additive config/env knobs in change notes/docs touched by implementation — verified by doc review.
