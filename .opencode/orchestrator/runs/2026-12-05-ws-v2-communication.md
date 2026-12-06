# run: ws-v2-communication   status: done
request: Implement WS v2 component↔addon communication (more stable/efficient) — acceptance: backend `/ws` supports negotiated v2 JSON envelope (no SSE-text), keeps v1 compat; monotonic per-connection seq + client dedup/order guard; snapshot on connect (hello + volumes + shares + dirty tracker + any safely cached status); inbound helo/repair_lifecycle/problem_lifecycle still work; backend + custom component tests pass; docs updated as needed.
base: main @ 212f23046d2bf9bfed6cdabb784273790e55d1a1

| id | kind | status | complexity | model | session | worktree/branch | validated_commit | rounds | depends_on |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| ws-v2-backend | implementation | validated-no-commit | complex | default | ses_db7ac62e9ffetVuSJng3RzKew8 | /Users/ltarantino/.local/share/opencode/worktree/srat-ws-v2/ws-v2-communication / feat/ws-v2-communication | (no-commit; AGENTS forbids git writes) | 2 |  |
| ws-v2-component | implementation | validated-no-commit | normal | default | ses_db7881de5ffemDF6KDVdHg8W2L | /Users/ltarantino/.local/share/opencode/worktree/srat-ws-v2/ws-v2-communication / feat/ws-v2-communication | (no-commit; AGENTS forbids git writes) | 0 | ws-v2-backend |

## Decisions
- 2026-12-05: User approved plan and selected scope "Envelope + snapshot + seq/dedup (Recommended)" (JSON v2 envelope, proto negotiation via helo, monotonic seq/idempotency, full snapshot on connect, keep existing ping/pong; no replay buffer). (rejected: full replay/resume buffer now; minimal framing only)
- 2026-12-05: No model config found (`.opencode/orchestrator.md`, `~/.config/opencode/orchestrator.md`); use session default model for all tasks (per fallback rule).
- 2026-12-05: Keep v1 SSE-text compatibility during rollout (dual-stack) to avoid breaking older components.
- 2026-12-05: Snapshot on connect includes hello + current volumes + shares + dirty tracker + safely cached status already available; no replay buffer.

## Findings & risks
- Current transport: `/ws` with SSE-style text frames inside WS; no ack/replay/resume; full snapshots; reconnect/flap logic in custom component.
- Risk: protocol negotiation mismatch could break HA component connection; mitigate with dual-stack v1/v2 and tests.
- Risk: per-connection seq resets on reconnect (accepted; no replay buffer).
- Risk: snapshot completeness depends on cached state in broadcaster/services; only include safely available cached data.
- Existing worktrees present (unrelated): fix/apple-streams-fat-shares, issue-954-rclone.
- Run-start ledger not committed (AGENTS.md forbids git writes without explicit user request).

- 2026-12-05 ws-v2-backend report (ses_db7ac62e9ffetVuSJng3RzKew8): modified `backend/src/api/ws.go`, `backend/src/api/ws_test.go`, `backend/src/dto/helo.go`, `backend/src/service/broadcaster_service.go`, `backend/src/service/broadcaster_service_test.go`; added `backend/src/dto/websocket_envelope.go`. Claims v2 JSON envelope, helo negotiation (protocol_version/proto/capability ws_v2), per-connection seq, 200ms v1 fallback, snapshots hello+volumes+shares+dirty. Targeted ws/broadcaster tests + vet passed. Full `mise run //backend:test` failed on pre-existing unrelated `TestResolveShareDirectoryCreatesFoldersLikeVolumeRoot` (claims also fails on main). No commit.
- 2026-12-05 ws-v2-backend review (ses_db797b023ffesRIm76nVUn4vxH): BLOCKING race - 200ms timer can default to v1 while helo arrives; SendFunc may win mutex and send v1 (seq>0) preventing v2 upgrade. Needs fix (serialize negotiation before first send / deterministic first-message handling). Non-blocking: lock scope wide, seq gap on marshal error, snapshot coverage/tests gaps.
- 2026-12-05 ws-v2-backend re-review (ses_db797b023ffesRIm76nVUn4vxH): BLOCKING still - if no first message within 200ms handler defaults v1 and starts broadcaster; a later v2 helo (first message) makes resolveNegotiation no-op but handleInboundMessage flips sender to v2 => mixed v1/v2 stream. Fix: make negotiation single-source-of-truth; do not flip protocol in handleInboundMessage after resolution.
- 2026-12-05 ws-v2-backend review round 3: no blocking issues (reviewer ses_db797b023ffesRIm76nVUn4vxH confirmed). Validation: `go -C src vet -tags embedallowed_no ./...` PASS in worktree backend; `go -C src tool gotest -p 1 -count=1 -timeout 120s -tags embedallowed_no ./api/... ./dto/...` PASS; service packages PASS with `-skip TestResolveShareDirectoryCreatesFoldersLikeVolumeRoot` (pre-existing on main). No commit created due to AGENTS "No git writes" rule.
- 2026-12-05: Decision - run ws-v2-component in same worktree/branch (disjoint scope: custom_components/srat/*) because ws-v2-backend has no commit SHA (AGENTS forbids git writes) but changes are needed as contract baseline. (rejected: create second worktree from base and duplicate backend changes; rejected: ask worker to commit)
- 2026-12-05 ws-v2-component report (ses_db7881de5ffemDF6KDVdHg8W2L): modified `custom_components/srat/websocket_client.py` and `custom_components/tests/test_websocket_client.py`. Adds helo protocol_version=2+ws_v2 capability, v2 JSON envelope parsing with v1 SSE fallback, per-connection seq dedup/gap logging, seq reset on reconnect. Tests: 35 passed (targeted) + 128 passed (full custom_components), ruff lint pass; mypy failed on pre-existing unrelated `srat/repairs.py` RepairsFlowResult import.
- 2026-12-05 ws-v2-component review (ses_db7826d4affeyttuwdy14a1LhW): no blocking issues; minor non-blocking suggestions (seq missing/invalid logging contract, v2-shaped missing-event diagnostics, extra edge-case tests).
- 2026-12-05: Run complete. Both tasks validated in worktree; no commits/merge performed due to AGENTS no-git-writes rule. User must decide commit/merge/PR.
