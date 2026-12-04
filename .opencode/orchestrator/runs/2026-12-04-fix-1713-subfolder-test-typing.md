# run: fix-1713-subfolder-test-typing   status: active

request: Fix SRAT CI issue #1713 (build #7466 Test Frontend `tsc` failure on `ShareDetailsPanelSubfolder.test.tsx`) — acceptance: `mise run //frontend:test:ci` green; only `frontend/src/pages/shares/__tests__/ShareDetailsPanelSubfolder.test.tsx` changed; no component change; no test-semantic change
base: fix/1713-subfolder-test-typing @ 2e54159ce6ec78d1866b77f2bdddcbd3f77132d2
| id | kind | status | complexity | model | session | worktree/branch | validated_commit | rounds | depends_on |
| --- | --- | --- | --- | --- | --- | --- | --- | --- | --- |
| fix-subfolder-test-typing | implementation | ready | normal | session-default | - | - | - | 0 | - |
| verify-frontend-ci | verification | pending | normal | session-default | - | - | - | 0 | fix-subfolder-test-typing |

## Decisions

- 2026-12-04: Root cause = `@ts-expect-error` placed on `const { ShareDetailsPanel } =` line instead of immediately above `await import("...?query")`, causing TS2578 + TS2307 (tsc runs before vitest). — rejected: query `?query` removal / `declare module '*?*'`.
- 2026-12-04: Approach A (move `@ts-expect-error` one line down x2) chosen by user; matches `ShareEditForm.test.tsx` convention. — rejected: Approach B drop query imports, Approach C ambient module.
- 2026-12-04: No model pool config (`.opencode/orchestrator.md`, `~/.config/opencode/orchestrator.md` absent) → session-default model, no explicit `model`. 
- 2026-12-04: Orchestrated worktree + subagent + validated commit + merge (no push) chosen by user; overrides repo "no git writes" for this run.
- 2026-12-04: Plan approved by user.

## Findings & risks

- Runtime under Vitest is unverified (CI dies at `tsc` first); verification must run single-file vitest + full `test:ci`.
- `ShareDetailsPanel` has no module-level mutable state; `?query` fresh-module trick not strictly needed but kept per convention + intent.
- Repo instruction: no git writes unless asked — satisfied by explicit user approval this run; no push.
