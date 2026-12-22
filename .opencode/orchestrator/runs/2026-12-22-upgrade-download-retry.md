# run: upgrade-download-retry   status: active
request: Fix #1818 upgrade download i/o timeout for srat_aarch64.zip — acceptance: explicit HTTP timeouts + bounded retry with backoff (>=1 retry on transient network errors), clear user-facing error and no partial state on final failure, unit tests for retry and final failure, no regression in existing upgrade tests.
base: issue-1818-agile-koala @ 828dc5393 (main @ de3d9ef94)

| id | kind | status | complexity | model | session | worktree/branch | validated_commit | rounds | depends_on |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| impl-timeout-retry | implementation | pending | normal | session-default | - | this worktree / issue-1818-agile-koala | - | 0 | - |
| verify-e2e | verification | pending | normal | session-default | - | this worktree @ integration commit | - | 0 | impl-timeout-retry |
| pr | integration | pending | normal | session-default | - | issue-1818-agile-koala | - | 0 | verify-e2e |

## Decisions
- 2026-12-22: Single implementation task; current issue worktree doubles as the task worktree/branch (no nested worktree) — ledger records it so integration still targets immutable commits.
- 2026-12-22: Fix scope = "Minimal: explicit timeouts + bounded retry with backoff" (user choice, UI block). Rejected: pre-validating release/asset availability (non-200 already surfaced clearly; 2026.12.2 exists), re-checking metadata on timeout (does not help a network timeout).
- 2026-12-22: No remote test for a transient CDN TCP timeout (not reliably reproducible); unit-test reproduction via httpmock error responder. User did not request one on approval.
- 2026-12-22: metadata_constants.go generated with version 2026.12.3-dev.0 (gitignored build prerequisite).

## Findings & risks
- `DownloadAndExtractBinaryAsset` (backend/src/service/upgrade_service.go:742) uses `http.DefaultClient.Do(req)`: no explicit timeout, no retry.
- Existing tests: backend/src/service/upgrade_service_test.go (httpmock-based download tests, success/500/zip errors). No transient-network test yet.
- Issue's "release may not exist" clue is moot: GitHub release 2026.12.2 exists (Latest).
