# Bun 1.5 Frontend Upgrade Report

<!-- DOCTOC SKIP -->

Date: 2026-12-19
Scope: `frontend/` toolchain upgrade to Bun 1.5.0 (canary), adoption of `bun check`, coverage under Bun runtime, and evaluation of `bun test` migration.

## Summary

| Metric                                   | Before (Bun 1.4) | After (Bun 1.5)            | Δ                   |
| ---------------------------------------- | ---------------- | -------------------------- | ------------------- |
| Type check `bun tsc --noEmit`            | ~3.4 s           | `bun check` ~0.5 s         | **~6.8x faster**    |
| Unit test suite (960 tests, Bun runtime) | ~46 s            | ~28 s                      | **~39% faster**     |
| Coverage (was Node runtime only)         | Node runtime     | Bun runtime (crash fixed)  | workaround removed  |
| `bun test` native migration              | n/a              | evaluated, **not adopted** | slower + setup gaps |

## Changes

### Toolchain pins

- `.mise.toml`: `bun = "canary"` (now resolves to 1.5.0); updated comment.
- `frontend/package.json`: `engines.bun >=1.5.0`, `packageManager: bun@1.5.0`, `@types/bun 1.5.0`.
- `bunfig.toml`: removed canary-only comments for `bun lint`.

### Type checking

- All `bun tsc --noEmit` invocations → `bun check` (mise tasks, package.json scripts, instructions).
- `bun check` is a port of typescript-go; ~3.7x faster than `tsc` 7.1 with lower memory.

### Coverage

- `//frontend:test:ci` now runs on the Bun runtime (`bun --bun x vitest run --coverage`). The 1.4 `@vitest/coverage-v8` merge crash is fixed in 1.5.
- Removed the "never combine --bun with --coverage" caveat from instructions.

### Docs / instructions updated

- `AGENTS.md`, `.opencode/instructions/frontend_test.instructions.md`, `.opencode/instructions/typescript-7-es2022.instructions.md`: Bun 1.5 references.

## Features evaluated

### Adopted

- **`bun check`** for type checking — major speedup.
- **Coverage under Bun runtime** — removes the Node-runtime workaround.

### Evaluated, NOT adopted

- **`bun test` native migration**: ran the full suite under `bun test --environment=happy-dom`; result was ~100 s (vs ~46 s on Vitest+Bun) with 321 failures due to missing setup files (happy-dom setup, MSW) and React transform differences. **Vitest stays.**
- **MSW on Bun runtime**: still broken (`fetch` opens real sockets → `FETCH_ERROR`). MSW-backed tests must still run on Node runtime.
- **ferrimock (Rust MSW drop-in)**: evaluated — own handlers work on Bun and are ~1.8x faster, but cannot consume MSW-generated handlers (napi type mismatch). No OpenAPI→ferrimock codegen exists. **Re-evaluate on next Bun/MSW/ferrimock update.**

## Breaking changes reviewed (Bun 1.4 → 1.5)

- Async assertions in `bun test` need `await` — not applicable (we keep Vitest).
- `Bun.serve()` / `bun build` default to production — verify `bun.build.ts` flags (no change needed, explicit NODE_ENV used).
- `.env` auto-loading — no `.env` files in frontend; no impact.

## Verification

- `bun check`: ✓ No type errors in 301 files (0.5 s).
- `bun --bun x vitest run`: 959 passed, 1 skipped (28 s).
- `bun lint --no-script`: passes.
- `bun fmt --check`: passes (incremental gate unchanged).
