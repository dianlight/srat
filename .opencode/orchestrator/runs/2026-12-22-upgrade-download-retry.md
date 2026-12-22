# run: upgrade-download-retry   status: active
request: Fix #1818 upgrade download i/o timeout for srat_aarch64.zip — acceptance: explicit HTTP timeouts + bounded retry with backoff (>=1 retry on transient network errors), clear user-facing error and no partial state on final failure, unit tests for retry and final failure, no regression in existing upgrade tests.
base: issue-1818-agile-koala @ 828dc5393 (main @ de3d9ef94; rebased onto origin/main 862a3b1f1 on 2026-12-22)

| id | kind | status | complexity | model | session | worktree/branch | validated_commit | rounds | depends_on |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| impl-timeout-retry | implementation | validated | normal | session-default | ses_d6302dd93ffeCRm5l9QlpFI0ks | this worktree / issue-1818-agile-koala | b9a42c1b6 | 1 rework | - |
| verify-e2e | verification | done | normal | session-default | ses_d62f8a4e4ffeQTEer7VjmY9jJj | this worktree @ b9a42c1b6 | b9a42c1b6 | 2 reviews | impl-timeout-retry |
| pr | integration | working | normal | session-default | - | issue-1818-agile-koala | - | 0 | verify-e2e |

## Decisions
- 2026-12-22: Single implementation task; current issue worktree doubles as the task worktree/branch (no nested worktree) — ledger records it so integration still targets immutable commits.
- 2026-12-22: Fix scope = "Minimal: explicit timeouts + bounded retry with backoff" (user choice, UI block). Rejected: pre-validating release/asset availability (non-200 already surfaced clearly; 2026.12.2 exists), re-checking metadata on timeout (does not help a network timeout).
- 2026-12-22: No remote test for a transient CDN TCP timeout (not reliably reproducible); unit-test reproduction via httpmock error responder. User did not request one on approval.
- 2026-12-22: metadata_constants.go generated with version 2026.12.3-dev.0 (gitignored build prerequisite).
- 2026-12-22: Adopted reviewer non-blocking items: no drain of error bodies (stalled body could hang), drop dead fallback, drop redundant transport defaults. Skipped: 429 Retry-After/jitter, extra errno classes, transport-clone test helper (out of scope / smaller diff).
- 2026-12-22: Rebased onto origin/main before first push (branch not yet on remote, so no force-push needed); all SHAs in this ledger are post-rebase.

## Findings & risks
- `DownloadAndExtractBinaryAsset` (backend/src/service/upgrade_service.go:742 pre-fix) used `http.DefaultClient.Do(req)`: no explicit timeout, no retry.
- Existing tests: backend/src/service/upgrade_service_test.go (httpmock-based download tests, success/500/zip errors). No transient-network test before this run.
- Issue's "release may not exist" clue is moot: GitHub release 2026.12.2 exists (Latest).
- Flake observed: `internal/appsetup` failed once during a full-suite run at 6a8fd5a3a, passed on rerun and in both full runs afterwards (log: /private/var/folders/_n/6b7jwbns0d99ps9k6g54pqs00000gn/T/opencode/backend-test-6a8fd5a3a.log).
- Residual risk: transport timeout values not unit-tested (httpmock replaces the transport); mid-body drops after 200 are not retried (outside approved scope).
