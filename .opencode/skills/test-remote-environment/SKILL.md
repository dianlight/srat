---
name: test-remote-environment
description: Test on the Homeassitant Dev remote envoronment (test-case driven)
argument-hint: "Describe what to test and whether custom component interaction
  is needed (e.g., 'test share creation flow, include custom component: yes').
  Selected test cases will be proposed before execution."
---

# Test Remote Environment

Test the SRAT project against the live Home Assistant test environment. Deploys the backend binary via `mise //backend:build:remote`, starts the frontend dev server with `mise run //frontend:dev:remote`, controls the `local_sambanas2` addon (start/stop/restart) via the Home Assistant MCP, reads addon logs, and browses/validates the UI with Playwright at `http://localhost:3080/`.

This skill is **test-case driven**: every remote run is anchored to one or more test cases in `docs/test/{backend,frontend}/<func-id>.<test-id>_<description>.md` (see `test-plan` skill for the 3-phase format). A prepare phase proposes the cases to follow, allows creation of missing cases, tracks deviations during execution, and produces a timed summary with coverage suggestions.

## When to Use

- Validating a backend change against the real HA supervisor and Samba service
- Running end-to-end UI tests against a live backend
- Checking that the addon starts/restarts cleanly after a build change
- Investigating a bug that can only be reproduced on the real device
- Any time the user says "test remote", "deploy to test", "check HA", or "verify on addon"
- Verifying an addon-image fix (Dockerfile/rootfs) the way a real user receives it — true fresh install (uninstall + reinstall); see "Addon Image Fresh-Install Verification"

## Prerequisites

| Requirement | How to verify |
|---|---|
| `HOMEASSISTANT_IP` env var (default 192.168.0.68) | `echo ${HOMEASSISTANT_IP:-192.168.0.68}` — must return an IP address |
| `SUPERVISOR_URL` env var set | `echo ${SUPERVISOR_URL:-http://192.168.0.68/` — must return e.g. `http://192.168.0.68/`; used to derive `API_URL` for the frontend dev server |
| SSH access to HA | `ssh root@${HOMEASSISTANT_IP:-192.168.0.68} echo ok` |
| `sshfs` available for remote mount | `which sshfs` |
| HA MCP server connected | MCP tools `mcp_home-assistan_ha_*` or `home-assistant-dev` must be available |
| Frontend dependencies installed | `cd frontend && bun install` |

## Argument Handling (Custom Component Scope)

Before running the procedure, decide whether custom component deployment is in scope.

1. Parse the user argument for explicit intent:
   - Include custom component flow when argument contains intent like `include custom component: yes`, `with custom component`, or similar.
   - Skip custom component flow when argument explicitly says `include custom component: no`, `backend-only`, or similar.
2. If the argument is ambiguous **and** the requested test could interact with Home Assistant integration behavior, ask:
   - `Should I include custom component remote deployment/reload in this test? (yes/no)`
3. Run the optional custom component steps only when the answer is `yes`.

## Prepare Phase — Test Case Selection (MANDATORY FIRST STEP)

**Do not skip this phase.** Even if the user named a specific feature, you must discover, propose, and confirm the test case manifest before any build/deploy.

### Step 0 — Discover, Propose, and Confirm Test Cases

#### 0.1 Discover existing cases

Scan the repository for test cases:

```bash
ls -1 docs/test/backend/*.md docs/test/frontend/*.md 2>/dev/null | grep -v README
# or via Glob: docs/test/**/*.md
```

For each file, extract:
- File path and filename (`<func-id>.<test-id>_<description>.md`)
- First heading (`# Test Case: ...`) and `## Test Objective` paragraph
- Layer label (`backend` vs `frontend`)

Example inventory (from current repo):

| File | Func | Layer | Objective |
|---|---|---|---|
| `docs/test/backend/001.001_create-a-share.md` | 001 | backend | Verify new SMB share via API + smb.conf |
| `docs/test/frontend/001.001_create-a-share-ui.md` | 001 | frontend | Verify share creation via UI wizard |
| `docs/test/frontend/001.002_edit-a-share-ui.md` | 001 | frontend | Verify share edit via UI |
| `docs/test/backend/002.001_check-disk-health.md` | 002 | backend | Verify disk health + SMART via API |

If `docs/test/README.md` exists, also read it for naming conventions and func-id registry.

#### 0.2 Propose via multi-select

Present the discovered cases to the user with the `question` tool (multi-select). Always include an option to create more cases.

Use this shape:

```json
{
  "questions": [{
    "header": "Test Cases",
    "question": "Select test cases to execute for this remote run. Choose one or more, or add new cases.",
    "multiple": true,
    "options": [
      {"label": "001.001_create-a-share (backend)", "description": "Verify new SMB share via SRAT API + smb.conf"},
      {"label": "001.001_create-a-share-ui (frontend)", "description": "Verify share creation via UI wizard"},
      {"label": "001.002_edit-a-share-ui (frontend)", "description": "Verify share edit via UI"},
      {"label": "002.001_check-disk-health (backend)", "description": "Verify disk health + SMART"},
      {"label": "Add new test case(s)", "description": "Create missing case(s) via test-plan skill"}
    ]
  }]
}
```

- `multiple: true` is required — the user may select several cases in one run.
- Label format must be `file` + `layer` so the manifest is unambiguous.
- Keep descriptions short (one line from Test Objective).

#### 0.3 Handle "no cases" and "add more"

- **If no test case files are found** (only `README.md` or empty dirs), do not proceed to build. Inform the user and immediately delegate to the `test-plan` skill:

  > No test cases found in `docs/test/`. I will invoke the `test-plan` skill to create the cases to follow.

  Follow `.agents/skills/test-plan/SKILL.md` to create cases following `<func-id>.<test-id>_<description>.md` and the 3-phase format (Preparation, Execution, Validation). After creation, re-run discovery and re-propose.

- **If the user selects "Add new test case(s)"** (alone or with other cases), invoke `test-plan` before execution:

  1. Ask a follow-up via `question` (single select or free-form) to capture what cases to create, e.g.:

     ```
     What additional cases should be created? (e.g., "001.003_delete-a-share backend", "002.002_disk-failure-alert frontend")
     ```

  2. Delegate to `test-plan` skill to scaffold the files in the correct `docs/test/backend/` or `docs/test/frontend/` directory.
  3. Re-discover and confirm the updated manifest (selected old cases + newly created cases) before continuing.

- **If the user selects only existing cases**, that selection becomes the execution manifest.

#### 0.4 Confirm manifest and initialize tracking

- Echo the confirmed manifest in chat:

  ```
  Test manifest confirmed (3 cases):
  - [ ] docs/test/backend/001.001_create-a-share.md
  - [ ] docs/test/frontend/001.001_create-a-share-ui.md
  - [ ] docs/test/backend/002.001_check-disk-health.md
  Start time: 2026-08-27T10:00:00Z
  ```

- Record for each case:
  - `status`: `pending` → `running` → `pass` / `fail` / `skip`
  - `start_time` / `end_time` / `duration`
  - `deviations` (changes vs spec)
  - `evidence` (logs, screenshots, API responses)

- Record global `suite_start_time` (e.g., `date -u +%Y-%m-%dT%H:%M:%SZ` or `date +%s` for elapsed seconds) for the final summary.

This manifest drives Steps 1–8. Each case is executed sequentially following its own 3-phase (Preparation → Execution → Validation) with the shared remote environment prepared once (Steps 1–5) and per-case UI/log checks (Steps 6–7).

---

## Execution Profiles & Safety Preflight (recommended)

Before Step 0 confirmation, classify the run profile to avoid unsafe/shared-env disruption:

| Profile | Scope | Typical skips |
|---|---|---|
| `read-only` | GET/health/capabilities/volumes/shares/users/settings read checks, UI smoke | Any POST/PUT/DELETE/PATCH, mount/share/user mutation, addon restart |
| `api-safe` | Non-destructive API checks + reversible setting/user/share ops with explicit rollback | Factory reset/install, protection-mode toggles, mDNS/secure-mode toggles, mount provisioning |
| `ui-smoke` | Frontend load + key tabs read-only + a few safe interactions via Playwright | Mutating flows, destructive dialogs, restart-dependent cases |
| `full` | All cases, with per-case safety gates | Only where preconditions impossible |

**Preflight matrix (record per case before execution):** `safe | unsafe | env-blocked | unknown`. For `unsafe`/`env-blocked`, do not execute; mark `skip` with reason unless user explicitly confirms risk.

**WS/auth preflight:** if WS cases are in scope, verify RFC6455 handshake with required Origin/session/ingress context. A raw 403/400 means treat WS cases as `env-blocked` until an authenticated path is available (ingress/session token or HA proxy path), not as product failure.

**Manifest persistence:** write the run manifest to exactly one durable location: `docs/test/runs/<YYYY-MM-DDTHHMMSSZ>-remote.json`. Do **not** keep a `/tmp` copy or any other scratch copy. All failures, notes, warnings, deviations, evidence references, and skip reasons must be registered in that JSON file (and summarized in the final report). Evidence files (screenshots, logs, command output) must use repo-relative paths under `docs/test/runs/<timestamp>-evidence/` (or another repo-relative evidence directory), never `/tmp`.

## Procedure

### Step 1 — Build and deploy the backend

Run in the `backend/` terminal (background, it may take a minute):

```bash
mise //backend:build:remote --variant musl
```

- `--variant musl` is now the default in `backend/.mise.toml`; pass it explicitly to make the intent visible. The s6 launcher runs `srat-server-musl` whenever it exists, so static-only deploys install but never execute.
- This cross-compiles for `amd64`, then `rsync`s the binaries into `/addon_configs/local_sambanas2/upgrade/` on the HA host.
- Wait for the message `Remote build and deployment completed.` before proceeding.
- If `HOMEASSISTANT_IP` is not set, ask the user or check `.env`/shell profile.
- **`srat_update_channel` preflight (mandatory before any dev-binary deploy):** the fsnotify upgrade watcher only runs on the `develop` channel. With `none` there is no watcher process, so rsync alone leaves the old binary running however many times the staged files are rewritten. Read the full original options object with `ha_addon_info`, set the whole object with `srat_update_channel: "develop"` via `ha_set_addon_options` (the options call REPLACES the object — send every field), restart the add-on, confirm `srat` runs with `-update-channel develop`, and restore the recorded original options object after the run. Build a newer version than the running one, otherwise the develop updater skips installation as older/same.
- Pre-deploy checks (fail fast before building):
  - Running binary version (ground truth is the `telemetry configured ... version=` boot line, NOT `ha apps info` which shows the addon package version). The develop updater refuses builds that semver-compare older — rebuild with a newer `-dev` version when needed.
  - `leave_front_door_open` addon option: when `true` the `-addon` flag is omitted so SecureMode is off (CORS/WS stay permissive, HA middleware skipped) — know which mode you are smoke-testing.
  - `GIST_TOKEN` must be non-empty in the build environment. A binary built with an empty `config.GistToken` starts, calls `log.Fatalf("Failed to create GitHub client: %v", err)` in `backend/src/internal/appsetup/appsetup.go`, and exits 1; s6 then halts the add-on. Supply the token through the secret card (or an approved local env) before building, and verify the add-on stays started after deployment.

### Step 1a — Confirm the new binary actually executes (MANDATORY)

The s6 `srat/run` script prefers `/usr/local/bin/srat-server-musl` whenever it exists, so a static-only deploy installs but never runs. And the develop-channel updater refuses binaries that semver-compare older than the running one (e.g. `2026.8.0-dev.99` < `2026.8.0-rc13` because `dev` < `rc`), logging `same version or older as current, skipping installation` with no restart. Never trust a deploy from transfer logs alone:

```bash
# 1. Which variant executes right now (want your just-built file: fresh mtime)?
ssh -p 22222 root@$HOMEASSISTANT_IP 'ls -la /mnt/data/supervisor/app_configs/local_sambanas2/upgrade/'
ssh root@$HOMEASSISTANT_IP 'docker exec app_local_sambanas2 sh -c "ps -o pid,etime,args | grep srat-server | grep -v grep"'
# 2. Deployed-build pre-check: a version-gated endpoint must flip state.
#    Example: a newly added route answers 200 now (404 on the old binary):
curl -s -o /dev/null -w '%{http_code}\n' http://$HOMEASSISTANT_IP:3000/api/lab_features
# 3. New boot line carries the expected version/environment:
ssh root@$HOMEASSISTANT_IP 'ha addons logs local_sambanas2' | grep -a 'telemetry configured' | tail -n1
```

If the process predates the transfer, the endpoint still 404s, or the version line is stale: deploy the missing variant too (musl via `build --zig`, which the launcher prefers) and/or rebuild with a version that compares newer than the running one (core bump, e.g. `2026.8.1-dev.1` over `2026.8.0-rc13`; `-dev` alone still classifies `development` via `EnvironmentFromVersion`). Only proceed to Step 2 when all three checks agree.

If no watcher process exists inside the container (`ps aux | grep srat` shows only `srat-server`), the update channel is almost certainly `none`: switch it to `develop` and restart first, then retry. The staged upgrade directory survives container restarts.

Triggering the watcher on an already-staged file: the develop fsnotify watcher seeds mtimes at startup and only reacts to Write/Create events, so `touch` (ATTRIB-only) never fires it. Force a content rewrite using a temp file in the SAME directory (never host `/tmp` — large binaries can fill the temp filesystem — and never rewrite in place without a backup): `cp staged /addon_configs/local_sambanas2/upgrade/staged.tmp && cat staged.tmp > staged && rm staged.tmp`, then watch for `Detected updated files in develop channel`. Same-dir temp names are ignored by the watcher allowlist; the `cat >` rewrite emits the Write events that retrigger installation, and the temp copy survives for retry if interrupted.

### Step 2 — Restart the addon to pick up the new binary

Use the Home Assistant MCP to restart the addon:

```
mcp_home-assistan_ha_restart_addon  →  slug: "local_sambanas2"
```

Wait ~10 seconds for the addon to fully start before proceeding.

#### Step 2a — Toggle a runtime mode flag without losing the dev binary

Cases that need `-protected-mode`, `-ro` (read-only) or secure mode must not restart the
container: a container restart re-runs the addon entrypoint and can re-install the released
binary, discarding the dev build you just deployed. Edit the **live** s6 service dir and
restart only the `srat` service — s6 re-evaluates the full `run` script, so the flag takes
effect and the deployed binary is preserved.

```bash
# Resolve the live dir (the /etc/s6-overlay path is NOT what s6 runs)
docker exec app_local_sambanas2 sh -c '
  P=$(pgrep -f "s6-supervise srat" | head -1)
  SDIR=$(readlink -f /proc/$P/cwd)
  cp "$SDIR/run" "$SDIR/run.orig"                                 # one-time backup
  sed -i "s|^SRAT_ARGS=\"-port|SRAT_ARGS=\"-protected-mode -ro -port|" "$SDIR/run"
  kill -TERM "$(pgrep -f srat-server-musl)"                        # s6 restarts the service
'

# Verify the flag reached the process, then assert the observable effect
docker exec app_local_sambanas2 sh -c 'ps aux | grep -o "srat-server-musl.*" | head -1'
curl -s http://192.168.0.68:62983/api/health
```

| Flag | Observable effect to assert |
| --- | --- |
| `-protected-mode` | WS `hello.protected_mode:true`, `GET /api/problems` contains `protected_mode`, dashboard card + disabled Mount/Hide |
| `-ro` | WS `hello.read_only:true`, mutating endpoints 403 (`POST /api/volume/mount`), Settings form disabled |
| `-secure-mode` | secure-mode banner / owner-scoped shares in `/api/shares` |

Restore by copying the backup back and killing the server again:

```bash
docker exec app_local_sambanas2 sh -c '
  P=$(pgrep -f "s6-supervise srat" | head -1); SDIR=$(readlink -f /proc/$P/cwd)
  cp "$SDIR/run.orig" "$SDIR/run" && rm -f "$SDIR/run.orig"
  kill -TERM "$(pgrep -f srat-server-musl)"
'
```

Confirm the process line no longer carries the flag, `GET /api/problems` is empty again, and
`ha addons info local_sambanas2` still reports `protected: false`. Leave ~15 s for startup.
Interacting with `bashio` vars in the same script is safe: `bashio::app.protected` is only
consulted when the script runs, so the flag mirrors the addon option the same way.

### Step 3 — Verify runtime health via logs (core first, then addon)

First fetch Home Assistant core logs (this is where custom component Python logs and tracebacks appear):

```
mcp_home-assistan_ha_core_logs
```

Then fetch addon logs:

```
mcp_home-assistan_ha_addon_logs  →  slug: "local_sambanas2"
```

**Look for:**
- In core logs: `custom_components.srat` import/setup errors, tracebacks, config-entry failures
- `"srat-server started"` or equivalent startup message
- No `FATAL` or `panic` lines
- No `permission denied` errors for the data directory

**If the addon failed to start:**
- Check for `panic` stack traces or `signal: killed` (OOM)
- Stop the addon, wait 5 s, start it again
- Re-read logs after restart

Addon control commands:
```
mcp_home-assistan_ha_stop_addon   →  slug: "local_sambanas2"
mcp_home-assistan_ha_start_addon  →  slug: "local_sambanas2"
```

### Step 4 — (Optional) Deploy custom component when requested

Only run this step when the argument indicates custom component interaction (or user confirms `yes` when asked).

Deploy the custom component to the remote HA environment:

```bash
cd custom_components && mise run install:remote
```

Then reload Home Assistant configuration/core as needed via MCP:

```
mcp_home-assistan_ha_reload_config  →  component: "core"
```

Verify no configuration/runtime errors after deploy (check core logs first, then addon logs):

```
mcp_home-assistan_ha_check_config
mcp_home-assistan_ha_core_logs
mcp_home-assistan_ha_addon_logs  →  slug: "local_sambanas2"
```

**Look for:**
- No Python import errors from `custom_components/srat`
- No `Config entry` setup failures
- No `ERROR`/`Traceback` lines introduced immediately after reload

### Step 5 — (Optional) Start the frontend dev server

Only needed when testing UI changes. Run in the `frontend/` terminal (background):

```bash
export HOMEASSISTANT_IP=192.168.0.68
export SUPERVISOR_URL=http://192.168.0.68/
export API_URL=http://192.168.0.68:3000/  # must be env var — -a flag alone is NOT enough
mise run //frontend:dev:remote
```

- `API_URL` **must be an env var** (`http://192.168.0.68:3000/` for remote). The Bun macro `getApiUrl()` is evaluated at import time (`frontend/src/index.html` imported at `frontend/bun.build.ts:8`) **before** `build()` sets `process.env.API_URL`; passing `-a http://...` alone leaves the macro as `dynamic` → same-origin `http://localhost:3080/` + `ws://localhost:3080/ws` (returns HTML 200, not WS, so `useVolume` shows `Error loading volumes: [object Object]`). See `openspec/changes/045_full-mobile-support.md:65`.
- **Phase-0 baked-URL check (mandatory before any UI case):** `scripts/env.sh` (sourced by every mise shell via root `.mise.toml` `[env]`) **overwrites a pre-set `API_URL`** — historically it derived `${SUPERVISOR_URL%/}:3000/` unconditionally, so an exported `API_URL=http://<ip>:62983/` was silently replaced and the bundle baked `:3000` (browser showed `ERR_CONNECTION_REFUSED` on every API call with 0 app errors). After starting the server, verify the BAKED url, not the flag:
  ```bash
  BUNPID=$(pgrep -f "bun.build.ts -w" | head -1); ps eww -p $BUNPID | tr ' ' '\n' | grep "^API_URL"
  JS=$(curl -s http://localhost:3080/ | grep -oE '/_bun/client/[^"]+\.js' | head -1); curl -s "http://localhost:3080$JS" | grep -oE "192\.168\.0\.[0-9]+:[0-9]+" | sort -u
  ```
  Both must show the backend port (`:62983` when no host socat exists). If the bundle bakes `:3000`, kill the server, ensure `scripts/env.sh` respects pre-set `API_URL`, and restart (a `touch` hot-rebuild is NOT enough — the macro bakes at server startup).
- `SUPERVISOR_URL` is the canonical source; derive `API_URL` as `${SUPERVISOR_URL%/}:3000/` if not set explicitly. Always verify with:
  ```bash
  curl -H "Origin: http://localhost:3080" http://192.168.0.68:3000/api/volumes -v  # expect Access-Control-Allow-Origin: http://localhost:3080
  curl -H "Connection: Upgrade" -H "Upgrade: websocket" http://192.168.0.68:3000/ws -v  # expect SSE frames id:/event:/data:
  ```
  The WS URL is `new URL("ws", apiUrl.replace(/^http/, "ws"))` → `ws://192.168.0.68:3000/ws` via `socat TCP-LISTEN:3000 → 127.0.0.1:64289`.
- **Never bypass `tsc`**: `mise run //frontend:dev:remote` runs `//frontend:generate` (`rtk-query-codegen-openapi` + `bun tsc --noEmit`) first. If it fails with `TS6133: 'container' is declared but its value is never read` / `TS2339`, the dev server will not start. **Do not** fall back to `bun --hot run bun.build.ts -w -s ./out -a ...` — expose the full `tsc` error block, fix unused `container`/`within` destructurings (e.g. `const { container } = await render...()` → `await render...();`) and `import { within }` removal, then retry. `mise run //frontend:dev:remote` will fail fast if `3080` is occupied by a non-stale process (only a stale `python3 -m http.server 3080` is auto-killed by `ensure-dev-port`).
- This compiles TypeScript, starts a watch build, and serves the frontend at **`http://localhost:3080/`**.
- Keep the terminal visible — TypeScript type errors and HMR output appear in stdout.
- Wait for the line `Bun.serve listening on :3080` before opening the browser.

### Step 6 — Browse and validate the UI with Playwright (per test case)

For each test case in the manifest, execute its **Execution** (and **Validation**) steps using Playwright when the case is frontend-layer, or via API/SSH when backend-layer. Navigate to the app:

```
mcp_playwright_browser_navigate  →  url: "http://localhost:3080/"
```

Take a screenshot to verify the page loaded:

```
mcp_playwright_browser_take_screenshot
```

Then use Playwright tools as needed to interact with the UI:
- `mcp_playwright_browser_click` — click buttons, links, menu items
- `mcp_playwright_browser_fill_form` — fill in forms
- `mcp_playwright_browser_snapshot` — get DOM accessibility snapshot for assertions
- `mcp_playwright_browser_evaluate` — run JavaScript in the page context
- `mcp_playwright_browser_console_messages` — read browser console output (check for JS errors)
- `mcp_playwright_browser_network_requests` — inspect API calls and responses
- `mcp_playwright_browser_wait_for` — wait for an element or condition before continuing

**Per-case execution rules:**
- Before each case, set `case_start_time` and update manifest to `running`.
- Follow the test case's **Preparation** checks first — if any preparation step fails and cannot be completed, mark the case `skip` and continue to the next case (document reason).
- Then follow **Execution** steps exactly, asserting expected outcomes. Capture evidence (API status, `testparm` output, screenshots, console messages).
- Then run **Validation** steps.

**API payload note (mount/share cases):** `POST /api/volume/mount` and share create/update validate the flat `dto.MountPointData`. Never hand-craft a `{path}`-only object — it fails with 422 `expected required property is_mounted to be present` (and a duplicate-folder probe then returns generic 422 instead of the expected 409). Take the full object from `GET /api/volumes` (the mount row's `mount_point_data` value) and pass it as `mount_point_data` / the mount request body. Re-read it after mounting so `is_mounted:true` is included.

**smb.conf verification note:** SRAT sanitizes share names for Samba: hyphens become underscores, so a share named `sfam-123` appears as `[SFAM_123]`. Match the underscore form and use `grep -A12` (the `path =` line sits ~9 lines below the section header), e.g. `docker exec app_local_sambanas2 grep -iE -A12 '^\\[SFAM_123\\]' /etc/samba/smb.conf | grep -E '^\\[|^[[:space:]]*path ='`. A case that greps the hyphenated name will wrongly report a failure.

**Common validation checks:**
- WebSocket status indicator in the NavBar is green (connected)
- No red error banners on page load
- Browser console has no uncaught errors
- Network requests return 2xx status codes

**MUI TreeView / ToggleButtonGroup interaction note:**
- `browser_snapshot` may return only `RootWebArea` for MUI components that use virtual trees or custom rendering (e.g., `SimpleTreeView`, `ToggleButtonGroup`)
- Use `browser_eval` with JavaScript DOM queries as a fallback: `document.querySelector(...)` or React fiber access via `__reactFiber$<hash>`
- For `ToggleButtonGroup` clicks, React fiber handler invocation is often the only reliable method (MUI resists synthetic `PointerEvent`/`MouseEvent` dispatch)
- **Synthetic JS `.click()` never drives MUI TreeView/combobox selection** (proven 2026-10-13: `element.click()` via evaluate leaves `localStorage` untouched and selection unchanged). Always use the Playwright click tool with a snapshot `ref`, and **take a fresh snapshot before every click** — refs renumber on each render, stale refs silently miss or hit blockers (modal backdrops, notification popovers). If a click times out on an intercepting overlay, dismiss it first (`Escape`) and re-snapshot.

**Settings restore rule (proven 2026-10-13, twice):**
- `PUT /api/settings` REPLACES the whole object — any restore from a mid-run `GET` snapshot re-applies that run's mutations. Always save a pristine `ORIG` JSON at case start and restore exclusively from it. Never chain restores (`GET` → tweak → `PUT`) across cases; re-fetch ORIG per case.

### Step 7 — Read logs again after UI interaction (core first, then addon) — per test case

After each test case's actions, re-read logs to catch backend and integration errors:

```
mcp_home-assistant_ha_core_logs
```

Then:

```
mcp_home-assistant_ha_addon_logs  →  slug: "local_sambanas2"
```

Look for new `ERROR` or `WARN` lines correlating with the case's actions. Append findings to that case's evidence. If a case fails, keep its logs for the summary.

**Console-error triage rule (proven 2026-10-13):** `browser_console_messages` accumulates across navigations — never judge by totals. Attribute errors to time windows: transient `ERR_CONNECTION_RESET`/WS-handshake errors during an addon restart are expected noise; React duplicate-key warnings from mount-flag chips are a pre-existing UI issue (see #1394-adjacent notes), not case failures. Only errors appearing *after* the case's actions with no prior occurrence count as new evidence.

### Step 7a — Verify cache-sensitive data freshness (recommended, per case when applicable)

When testing features that modify backend state (config saves, DB writes) and then read it back via a different API endpoint, stale caches can produce misleading test results. After any state-mutating action (save, create, delete), verify the data is consistent across all read paths.

**Known pattern — HardwareService cache (30-min TTL):**
- `SaveDeviceConfig` writes to DB but may not invalidate `HardwareService` cache
- `/api/disk/{id}/hdidle/config` reads DB directly (fresh)
- `/api/volumes` reads from `HardwareService` cache (may be stale)
- Result: individual endpoint shows correct data, volumes endpoint shows stale `supported=false`

**Known pattern — DiskMap partition name after format/label (see #1063):**
- `POST /filesystem/format` and `PUT /filesystem/label` complete at FS level, but the post-format volume-cache refresh may not update the in-memory `DiskMap` partition `Name`
- `GET /filesystem/label?partition_id=<id>` reads the live filesystem (fresh)
- `GET /api/volumes` partition `name` may still show the old label (stale)
- Result: Volumes tree shows the old label even though `blkid`/`lsblk` and the label endpoint show the new one

**Mandatory freshness assertion after any format or set-label op** (before declaring a tree/label check passed):
1. Within 30s of the format/label task completing, assert `GET /api/volumes` partition `name` equals `GET /filesystem/label?partition_id=<id>` (`label` field)
2. If they differ after 30s, do NOT retry the format — treat as a stale-DiskMap bug: file it (see #1063), then restart the addon to clear the cache and re-verify

**Verification approach:**
1. After a state-mutating action, restart the addon to clear all in-memory caches:
   ```
   mcp_home-assistant_ha_stop_addon   →  slug: "local_sambanas2"
   Wait 5 seconds
   mcp_home-assistant_ha_start_addon  →  slug: "local_sambanas2"
   ```
2. Re-read the data from the affected endpoint after restart
3. Compare with the direct-read endpoint to confirm consistency

**When to apply this step:**
- Testing config save flows (HDIdle, shares, users, settings)
- Testing any feature where a POST/PUT is followed by a GET on a different endpoint
- Testing format/label flows (filesystem ops) — the mandatory freshness assertion above applies
- Investigating data inconsistencies between individual and list endpoints

### Reusable helper — filesystem share end-to-end test script

For the "all supported filesystems on share use" scenario (format → mount → share → external SMB-client access matrix → cleanup), use the reusable helper below. Deploy it to the host once per session, then invoke with `<fs_type> <partition_id> <label>`:

```bash
# Deploy (from local machine):
ssh root@${HOMEASSISTANT_IP:-192.168.0.68} -p 22222 'mkdir -p /mnt/data/supervisor/app_configs/local_sambanas2/scratchpad'
ssh root@${HOMEASSISTANT_IP:-192.168.0.68} -p 22222 'cat > /mnt/data/supervisor/app_configs/local_sambanas2/scratchpad/test_fs.sh' < docs/test/helpers/test_fs.sh
ssh root@${HOMEASSISTANT_IP:-192.168.0.68} -p 22222 'chmod +x /mnt/data/supervisor/app_configs/local_sambanas2/scratchpad/test_fs.sh'

# Run for each filesystem type:
ssh root@${HOMEASSISTANT_IP:-192.168.0.68} -p 22222 'bash /mnt/data/supervisor/app_configs/local_sambanas2/scratchpad/test_fs.sh <fs> <partition_id> <LABEL>'
```

The helper (stored at `docs/test/helpers/test_fs.sh`) performs: format (force), 20s wait, mount with default flags, share creation (admin/fsuser1/fsuser2 rw, fsuser3 ro, guest_ok=false), 10s Samba regen wait, SMB-client verification (guest denied, admin rw, user1 rw, user2 rw, user3 ro), and cleanup (test dirs, share, unmount). It uses the Samba `smbclient` binary inside the addon container (`docker exec app_local_sambanas2 smbclient ...`), so it is independent of host-side client installation. Supported fs types that pass: ext4, vfat, ntfs, exfat, btrfs, f2fs. Known failures: xfs (mkfs.xfs 7.x incompatibility, false success — see issue #1517). Skip: apfs (no volume), gfs2/hfsplus/reiserfs/zfs (not supported).

### Handling Changes to Test Cases During Execution

If during Steps 6–7 you discover that the test case spec is incomplete, inaccurate, or needs deviation (e.g., missing preparation step, changed API path, UI flow differs, additional assertion needed):

1. **Pause** execution of that case — do not silently diverge.
2. **Ask the user** via `question` tool:

   ```json
   {
     "questions": [{
       "header": "Test Case Change",
       "question": "Case 001.001_create-a-share differs from spec: API now requires 'browseable' field. Update the test case file?",
       "options": [
         {"label": "Yes, update case", "description": "Apply change to docs/test/...md and continue"},
         {"label": "No, deviate only", "description": "Run deviated step but keep file unchanged"},
         {"label": "Skip case", "description": "Skip this case and log deviation"}
       ]
     }]
   }
   ```

3. Act on the answer:
   - `Yes, update case` → edit the corresponding `docs/test/**/*.md` file to reflect the corrected Preparation/Execution/Validation, note the change in the manifest `deviations`, then continue.
   - `No, deviate only` → execute the deviated step, record the deviation in evidence, but leave the file unchanged.
   - `Skip case` → mark `skip`, record reason, proceed to next case.

Record every deviation in the final summary.

### Step 8 — Clean up

- Close the Playwright browser if no longer needed: `mcp_playwright_browser_close`
- The frontend dev server can be left running in the background or stopped with Ctrl+C in the frontend terminal.

### Step 9 — Summary, Timing, and Coverage Suggestions (MANDATORY LAST STEP)

After all cases in the manifest have been attempted, produce a comprehensive summary **before closing**.

#### 9.1 Per-case results and timing

Record elapsed time using the suite timestamps (`suite_start_time` → `suite_end_time` = `date -u +%Y-%m-%dT%H:%M:%SZ` and `duration = end - start` in seconds/minutes). Persist the manifest/evidence summary to `docs/test/runs/<timestamp>-remote.json` (the only durable run record; do not create a `/tmp` copy) and reference it in the report. For each case, report:

| # | Test Case | Layer | Result | Duration | Evidence / Notes |
|---|---|---|---|---|---|
| 1 | `001.001_create-a-share` | backend | ✅ pass | 42s | API 201, smb.conf ok, screenshot `...` |
| 2 | `001.001_create-a-share-ui` | frontend | ❌ fail | 58s | POST /api/shares 500 after save, console error X |
| 3 | `002.001_check-disk-health` | backend | ⏭️ skip | 5s | Preparation failed: no disks detected |

Result legend: `✅ pass` / `❌ fail` / `⏭️ skip`.

Include total suite time:

```
Suite time: 3 cases, 2 pass / 1 fail / 0 skip, total 1m 45s (avg 35s/case)
Started: 2026-08-27T10:00:00Z — Ended: 2026-08-27T10:01:45Z
```

#### 9.2 Coverage gap analysis and suggestions

Check whether all functions are tested:

1. Build the func-id inventory from `docs/test/**` (group by `func-id`):
   - `001` share operations → cases: `001.001`, `001.002` ...
   - `002` disk operations → cases: `002.001` ...
2. Compare against known SRAT functional areas (from `docs/test/README.md`, `docs/` and recent code). At minimum, check these buckets:
   - 001 shares (create/edit/delete/list) — include `001.013_share-subfolders-api` (several shares/one volume) and `001.014_share-subfolder-lab-gating-api` (Lab gating, partial-update preservation, disabled-share folder reuse and re-enable 409)
   - 002 disks/health/SMART
   - volumes/mounts, users, settings, hardware/HDIdle, WebSocket, HA integration, Samba service, addon config

3. If any func-id or functional area has zero cases, or a case file exists but was not selected for this run, suggest follow-up cases. Example suggestion block:

   > **Coverage suggestions:**
   > - Func `001` missing `001.003_delete-a-share` (backend) — no deletion test selected.
   > - No test case for `HDIdle config save` (hardware service cache) — consider `003.001_hdidle-save-and-verify`.
   > - Frontend `volumes` list not covered — consider `004.001_volumes-list-ui`.
   >
   > Create these via `test-plan` skill? (yes/no)

4. If the user accepts, delegate to `test-plan` to scaffold the suggested cases. Offer to run them in a follow-up remote session.

#### 9.3 Deliverable

The skill returns a comprehensive test report including:

- **Test manifest**: selected cases and any cases created via `test-plan` during Step 0
- **Build status**: success/failure and any errors encountered
- **Addon health**: start status, logs analysis, and any runtime issues
- **Custom component status** (if deployed): deployment success, runtime errors
- **Per-case results**: pass/fail/skip, duration, evidence, deviations (with user decisions)
- **Timing**: per-case and total suite time
- **Cache consistency** (if state-mutating tests ran): verified data freshness across endpoints after cache-sensitive operations
- **Coverage suggestions**: untested func-ids / functional areas and proposed new cases (with `test-plan` follow-up)
- **Cleanup status**: proper browser and server termination

## Decision Tree

```
Prepare Phase (Step 0) — MANDATORY
├── Discover docs/test/** cases
├── Present multi-select (existing cases + "Add new test case(s)")
├── No cases found OR user selected "Add new"
│   └── Invoke test-plan skill → create cases → re-discover → re-confirm manifest
└── Manifest confirmed → record suite_start_time

Build successful? (Step 1)
├── No  → Check Go errors, fix, retry Step 1
└── Yes → Addon start OK? (Steps 2-3)
                     ├── No  → Read logs (Step 3), stop/start, check again
                     └── Yes → Custom component included?
                                            ├── Yes → Run Step 4 (deploy/reload/check)
                                            └── No  → Continue
                                                                ↓
                                                            UI test needed? (Step 5)
                                                            ├── No  → For each case: run Execution (API/SSH) → Logs (Step 7)
                                                            └── Yes → Start frontend (Step 5) → For each case: Playwright (Step 6) → Logs (Step 7) → Handle deviations (ask user)

Per-case handling:
- Preparation fails → mark skip → next case
- Execution deviates from spec → ask user (update file / deviate only / skip) → record deviation
- After each case → record case_end_time and evidence

Pre-check (Phase 0) before any mount/HA-mount-related case (func-id `003` volumes, `002` disks):
- Record which mount paths are HA-owned before choosing a detection strategy: `GET /api/volumes` `is_ha_mounted` flags + `ha mounts info` (Supervisor-managed paths under `/media/`, `/share/`, `/backup/`).
- Do NOT default to interval-mount-table polling as the fix path; prefer the existing udev event → `SyncPartitionMountData` → EventBus → WS propagation chain, and only add a watcher if HA-initiated mount events cannot be sourced otherwise.
- If no mount-table/HA-mount change-propagation case exists, suggest adding one via `test-plan` (e.g. `003.021_ha-mount-change-propagation-uds-ws-events`).
- Stale HA mount rows suppress the MountPointEvent needed for share re-association. Before a case that creates an HA mount, check `GET /api/volumes` for rows matching the planned mount name; if one exists, generate a fresh name (for example `srat_t23_$(date +%s)`) and record the deviation. Existing stale rows cannot be purged through the SRAT API, so HA-mount test names must be unique/fresh per run.
- After a mount or ownership transition, poll the Samba config (`testparm` section) for up to 30 seconds instead of a fixed 12-second wait; Samba's soft restart has taken ~27 seconds on this host.
- Treat `supervisor_service.go` `Mounting error ... mount_activation_error` (Supervisor CIFS 400) as known environment noise on share-creation cases: it does not affect SMB export or writes, and does not fail the "No new ERROR" assertion.
- External SMB client fallback chain: native `smbclient` → mise-managed `smbclient-ng` (`mise install`, binary `smbclient-ng`) → macOS `mount_smbfs` as last resort. When `smbclient` is unavailable on the test host, prefer the mise-managed `smbclient-ng`; note it is an interactive client with different flags than Samba `smbclient`, so adapt commands accordingly. If neither SMB client is usable, use macOS `mount_smbfs` for read/write round-trip checks.
- HA-mount test names must be unique/fresh per run (for example `srat_t<case>_$(date +%s)`) because stale HA mount rows cannot be purged through the SRAT API and suppress the MountPointEvent needed for share re-association.
- When creating a share on a path that was previously mounted by HA, the Samba `smbclient` binary may only exist inside the addon container; connect to `//192.168.0.68` from there using the exported uppercase name with hyphens replaced by underscores.

All cases done → Step 9 Summary
├── Per-case table + total suite time
├── Coverage gap analysis (func-ids not tested)
└── Suggest new cases via test-plan if gaps remain → ask user
```

## Troubleshooting Reference

| Symptom | Likely cause | Action |
|---|---|---|
| `HOMEASSISTANT_IP is not set` | Env var missing | Set `export HOMEASSISTANT_IP=<ip>` in the shell |
| `SUPERVISOR_URL is not set` / blank API_URL | Env var missing | Set `export SUPERVISOR_URL=http://<ip>/` in the shell |
| `rsync: connection refused` | SSH not running / wrong IP | Verify SSH access manually |
| Custom component errors are missing in addon logs | Looking at wrong log source | Check `mcp_home-assistan_ha_core_logs` first; custom component Python errors are logged in Home Assistant core logs |
| Addon fails to start, `signal: killed` | OOM or binary mismatch | Check if PPROF port conflicts; rebuild without `PPROF=1` |
| Addon fails to start, Mach-O format error | Cross-compilation produced macOS binary | Ensure `GOOS=linux` is set in all build export sections of `backend/.mise.toml` (zig-musl, glibc, static) |
| Addon starts but API 404s | Old binary still running | Stop, wait 5 s, start again |
| Custom component fails after deploy | Reload/setup error in HA | Run `mcp_home-assistan_ha_check_config`, then inspect addon/core logs for traceback and fix component imports/schema |
| Frontend build loop / TS errors | Type error in changed file | Fix the error shown in frontend terminal stdout |
| Playwright blank page | Frontend not yet ready | Wait for `Bun.serve listening on :3080` in terminal |
| WebSocket not connecting | Proxy / CORS | Check `mise run //frontend:dev:remote` stdout for proxy errors |
| Browser console CORS errors | API_URL mismatch | Verify `HOMEASSISTANT_IP` matches `API_URL` in `.mise.toml` `dev:remote` |
| Individual API returns correct data but list API returns stale/defaults | In-memory cache stale (e.g., HardwareService 30-min cache) | Restart addon to clear cache, re-read from list endpoint; file bug if `Save*` methods don't call `Invalidate*` |
| Volumes tree still shows old label after format, but `GET /filesystem/label` and `blkid` show the new label | Stale in-memory `DiskMap` partition `Name` — post-format refresh doesn't update it (see #1063) | Do NOT re-format; restart addon to clear cache and re-verify tree; file bug (post-format refresh must set `DiskMap` name from label + emit disk update) |
| UI panel hidden despite correct DB data | Backend cache stale → `supported=false` → frontend visibility gate blocks rendering | Restart addon, verify panel appears; report as cache invalidation bug |
| Direct API access needed | Cannot reach backend API externally | Use `docker exec addon_local_sambanas2 curl -sL http://localhost:64289/api/...` from the HA host (no auth required — internal-only API) |
| `smbpasswd -L` fails / shows help | `smbpasswd -L` is broken in the addon container | Use `pdbedit -a -u <username>` instead to set Samba passwords; `pdbedit -L` to list existing users |
| No test cases found in docs/test/ | Fresh repo or cases not yet created | Invoke `test-plan` skill to scaffold cases before building |
| User wants more coverage | Func-id gaps detected | Delegate to `test-plan`, then re-run remote test with new manifest |
| Deploy transferred but old code still runs; `lab_features` still 404s or version line stale | s6 `srat/run` prefers `srat-server-musl`; static-only deploy never executes | Deploy the musl variant too (`build --zig`); verify with Step 1a (`ps` + endpoint flip + version line) |
| Browser hits `:3000` with `ERR_CONNECTION_REFUSED` while server was started with `-a :62983` | `scripts/env.sh` overwrote the exported `API_URL` (macro bakes at server startup; hot-rebuild won't fix) | Check server env (`ps eww`) + baked bundle URL (Step 5 Phase-0 check); fix `env.sh` to respect pre-set `API_URL`; restart server |
| Embedded `srat.zip` contains BOTH root files and nested `srat/` dup | `zip -qr` merges into the stale gitignored artifact instead of recreating | `rm backend/src/internal/assets/srat.zip` and rebuild via `package-hacs`; verify `unzip -l \| grep -c "srat/"` → 0 |
| Format-spare candidate selected | Partition may carry an LVM signature or data despite looking empty | Before ANY format: `lsblk -o NAME,SIZE,FSTYPE,LABEL` + API `fs_type`; refuse LVM members / oversized partitions without explicit re-confirmation; note protected mode blocks `mkfs` (`Operation not permitted`) and `mount` (403) unconditionally |
| `same version or older as current, skipping installation` in addon logs, no restart | Updater refuses semver-older binaries (`2026.8.0-dev.99` < `2026.8.0-rc13`); `-dev` alone does not imply newer | Rebuild with a version comparing newer than running (core bump, e.g. `2026.8.1-dev.1` still classifies `development`); same-version reinstalls are allowed on the develop channel |
| Watcher installs only `srat-cli`, server binaries never applied (`Detected updated files ... [srat-cli]` only) | One rsync burst transfers cli+server; 500 ms debounce fires on cli while the server file still transfers, then the install restarts the service and later file events are lost (seenModTimes reseeded at startup) | Deploy variants one at a time with a pause, or retrigger per file: `cat <file> > <file>.tmp && cat <file>.tmp > <file> && rm <file>.tmp` in the upgrade dir (plain `touch` emits only ATTRIB, which the watcher ignores — needs Write/Create); wait ~50 s per file for install+restart |
| Deployed-build pre-check: which binary actually runs? | Stale image binary or wrong variant can silently serve old code | Triple-check: `md5sum` installed vs upgrade-dir file, fresh `telemetry configured ... version=<expected>` line, and middleware/log caller line numbers matching source (e.g. `ha_middleware.go:66`; a different line like `:99` means stale code) |
| Full addon restart loses `/usr/local/bin` changes | Restart recreates the container from the image; only the host upgrade dir (`/mnt/data/supervisor/app_configs/local_sambanas2/upgrade/`) persists | After any full restart, re-verify md5/version and retrigger the watcher install if needed; in-container (watcher-triggered) restarts preserve binaries |
| `set_addon_options` resets unrelated options (channel none, loglevel warning) | The options call REPLACES the whole options object | Always send the complete options payload (`srat_update_channel`, `auto_update`, `log_level`, `leave_front_door_open`, `disable_ipv6`, `clean_upgrade_dir`, `factory_reset`, `use_external_kernel_modules`); verify with `get_addon_options` after |
| Direct-LAN 401s never observable via `:3000` | Host socat `:3000 → 127.0.0.1:64289` makes every external request arrive as loopback `127.0.0.1` (trusted) | Do not assert 401 from LAN through `:3000`; IP-rejection is covered by `ha_middleware_test.go` unit tests; live-verify the allow path (200 + `homeassistant` fallback warn) and caller line instead |
| HA UI `:8123` unreachable; ingress session APIs 401/404 with addon token | Lab HA serves HTTPS on 443 (self-signed); Supervisor restricts ingress session minting/`validate_session` to HA user auth (`@require_home_assistant`) | Use `curl -sk https://<ip>/...` for HA/ingress; expect bogus-session → 401 from the proxy; valid-session passthrough needs HA user creds (record as untested-live, not failed) |
| Host `/dev/root` 100% full (`df -h /`); `docker exec` or writes fail | 253 MB rootfs fills easily; zram `/tmp` is only 15 MB | Never write to `/` or `/tmp` on the host and never use `docker cp` for large files; transfer straight into `/mnt/data/supervisor/app_configs/local_sambanas2/upgrade/` (bind-mount, plenty of space) via tmp-file + `chmod 0755` + atomic `mv` |
| Mutating API call returns `000` (timeout/reset) but the change applied server-side (verified via follow-up GET) | Wedged synchronous event path: an emitter goroutine is stuck inside a sync `Emit*` (e.g. DirtyDataService `timerMutex` self-deadlock, see srat#1279) — the DB write commits before the emit hangs | Do NOT retry blindly (dup-key/double-apply risk — verify via GET first). Confirm the wedge: `health` shows `dirty data tracker` timeouts and/or smb.conf mtime frozen. Capture a SIGQUIT stack dump before restarting: start a hanging call in background, `docker exec app_local_sambanas2 sh -c "kill -QUIT <srat-pid>"`, then `docker logs app_local_sambanas2` and look for goroutines parked in `sync.Mutex.Lock` with srat frames (holder + waiters). File it with the dump excerpt |
| `POST /api/filesystem/format` 422 `expected required property filesystemType` | Field is `filesystemType` (not `fstype`); id field is `partitionId` | Send `{"partitionId":"...","filesystemType":"...","label":"...","force":false,"verbose":true}` |
| `PATCH /api/volume/settings` 422 `expected required property is_mounted/type` | `PatchMountPointData` embeds full `dto.MountPointData` — required fields must be present at top level too, not just inside `mountPointData` | Merge: copy `mountPointData` fields to top level alongside `path`/`root`/`mountPointData` (fetch current object from `GET /api/volumes`, flip the flag, merge, send) |
| After any addon (re)start, share/user/settings mutations hang but mount/format/label/check/GETs work | First RESTART timer cycle wedges the dirty tracker (srat#1279: AfterFunc holds `timerMutex` across sync RESTART emit → self-deadlock via CLEAN → `stopTimer`); only the boot-first-cycle smb.conf write lands | Until #1279 is fixed: perform share/user/settings mutations only if strictly needed and verify each via GET; prefer mount/format/label/check flows and unit-level verification for smb.conf logic; note the limitation in the case evidence instead of re-running wedged calls |
| Where to keep Playwright screenshots | No repo convention; worktree root pollutes the diff | Save under `docs/test/runs/<timestamp>-evidence/` with case-scoped names (`<case-id>_<desc>.png`, e.g. `003-007-mounted-live-refresh.png`), record the repo-relative path in the manifest evidence column, and leave files untracked as run evidence. Never save screenshots or other evidence under `/tmp` |

## Increase Custom Component Verbosity

Use this when custom component behavior is unclear and you need deeper diagnostics.

1. Enable debug logs in Home Assistant `configuration.yaml` (test environment):

```yaml
logger:
     default: info
     logs:
         custom_components.srat: debug
         custom_components.srat.websocket_client: debug
         custom_components.srat.coordinator: debug
```

2. Reload Home Assistant core to apply logger config changes:

```
mcp_home-assistan_ha_reload_config  →  component: "core"
```

3. Read Home Assistant core logs first:

```
mcp_home-assistan_ha_core_logs
```

4. Correlate with addon logs if needed:

```
mcp_home-assistan_ha_addon_logs  →  slug: "local_sambanas2"
```

5. After debugging, revert logger entries to `info` (or remove them) to avoid noisy logs.

**Notes:**
- Custom component Python logs are emitted in **Home Assistant core logs**, not addon logs.
- Prefer temporary debug enablement only during active investigation.

## Addon Info Reference

Get detailed addon state (version, options, state):

```
mcp_home-assistan_ha_addon_info  →  slug: "local_sambanas2"
```

Update addon options before restart:

```
mcp_home-assistan_ha_set_addon_options  →  slug: "local_sambanas2", options: { ... }
```

## Addon Image Fresh-Install Verification

Use when a fix lives in the addon Dockerfile/rootfs (not the srat binary) and must be verified the way a real user receives it: uninstall + reinstall. A factory reset is NOT enough; dev-binary deploys (upgrade dir) do NOT exercise the addon image.

Key facts (learned 2026-09-30, srat#1246):

- **Supervisor always pulls the image from the registry on install** — preloading with `docker save | ssh docker load` does NOT work (manifest fetch 404s, then pull fails). The tag must exist in GHCR.
- **Dev HA host is amd64 (x86_64)** — build with `docker buildx build --platform linux/amd64 --build-arg BUILD_ARCH=amd64` (SRAT downloads `srat_x86_64.zip`; arm64 builds fail with `no matching manifest for linux/amd64`).
- **GHCR auth**: `echo $(gh auth token) | docker login ghcr.io -u dianlight --password-stdin` (gh CLI has `write:packages` + `delete:packages`).
- **Install a locally built image**: build → `docker push ghcr.io/dianlight/addon-sambanas2:<unique-tag>` (e.g. `2026.9.1-iss1246`) → bump `version:` in host `/addons/hassio-addons/sambanas2/config.yaml` → `docker restart hassio_supervisor` (plain `ha supervisor reload` does NOT rescan the local repo) → uninstall → install.
- **Uninstall does NOT wipe `/addon_configs/<slug>`** — move it aside (`mv /addon_configs/local_sambanas2 /addon_configs/local_sambanas2.old-<tag>`) for a truly fresh state; supervisor only removes its own `/data/apps/data/<slug>`.
- **Fresh install runs the RELEASED srat binary** (SRAT_VERSION build arg in the image), not dev builds — binary-level fixes are invisible until a release is pinned.
- **`EnableHaDiscovery` defaults to `false`** (`dto/settings.go`) — default fresh installs never register supervisor discovery, so discovery symptoms (e.g. the unregister 404) cannot reproduce without enabling `enable_ha_discovery` first.
- **Dockerfile build gotcha**: base `ghcr.io/hassio-addons/base:21.0.5` pins `libcrypto3/libssl3=3.5.8` in world while Alpine serves `openssl-3.5.9` → `apk add openssl` fails; workaround `apk add -u libcrypto3 libssl3` before adding packages.
- **Cleanup**: delete the test tag after the run: `gh api -X DELETE /user/packages/container/addon-sambanas2/versions/<version-id>` (list first: `gh api /user/packages/container/addon-sambanas2/versions --jq '.[] | {id, name}'`).

## Usage Examples

### Example 1: Test backend cases with multi-select

```
User: "Test share creation on remote"
Agent: [Step 0] Discovers 4 cases, proposes multi-select
User: selects [001.001_create-a-share (backend), 002.001_check-disk-health (backend)]
Agent: manifest confirmed (2 cases), starts build → addon restart → per-case API execution → summary (2 pass, total 1m 10s)
```

### Example 2: No cases yet — create via test-plan

```
User: "Test HDIdle save flow on remote"
Agent: [Step 0] No HDIdle cases found
Agent: "No test cases found for HDIdle. Invoke test-plan to create 003.001_hdidle-save-and-verify?"
User: yes
Agent: delegates to test-plan → creates docs/test/backend/003.001_hdidle-save-and-verify.md → re-proposes manifest → executes
```

### Example 3: Add more cases during prepare

```
User: "Test share flows, include custom component: yes"
Agent: [Step 0] Proposes 4 existing cases + "Add new test case(s)"
User: selects [001.001_create-a-share-ui, 001.002_edit-a-share-ui, Add new test case(s)]
Agent: asks what to create → user: "001.003_delete-a-share-ui"
Agent: test-plan creates 001.003 → manifest now 3 cases → proceeds to build → per-case UI tests → summary suggests additional volumes tests
```

### Example 4: Deviation during execution

```
Agent: [Step 6] Case 001.001 expects POST /api/shares but API now requires `browseable` field
Agent: asks "Update test case file? (Yes update / No deviate only / Skip)"
User: "Yes, update case"
Agent: edits docs/test/backend/001.001_create-a-share.md, records deviation, continues
```

### Example 5: Summary with coverage suggestions

```
Agent: [Step 9] Summary:
Suite time: 2 cases, 2 pass, total 1m 45s
Coverage: func 001 covered, func 002 covered, but no cases for volumes/mounts or users
Suggestion: Create 004.001_volumes-list and 005.001_create-user via test-plan?
User: yes → delegate to test-plan
```

## Return Values

This skill returns a comprehensive test report including:

- **Profile & preflight**: execution profile, per-case `safe/unsafe/env-blocked/unknown`, and skip taxonomy
- **Test manifest**: selected cases and any cases created via `test-plan` during Step 0; persisted to `docs/test/runs/<timestamp>-remote.json`
- **Build status**: success/failure and any errors encountered
- **Addon health**: start status, logs analysis, and any runtime issues
- **Custom component status** (if deployed): deployment success, runtime errors
- **Per-case results**: pass/fail/skip, duration, evidence, deviations
- **Timing**: per-case and total suite time (started/ended timestamps, avg per case)
- **Cache consistency** (if state-mutating tests ran): verified data freshness across endpoints after cache-sensitive operations
- **Coverage suggestions**: untested func-ids / functional areas and proposed new cases (with `test-plan` follow-up)
- **Cleanup status**: proper browser and server termination

## Error Handling

This skill gracefully handles:

- Missing environment variables
- No test cases found (delegates to `test-plan`)
- SSH connection failures
- Build compilation errors
- Addon startup failures
- Custom component deployment issues
- Frontend server startup problems
- Playwright browser errors
- Network connectivity issues
- Test case preparation failures (marks skip)
- Deviations from spec (asks user, records decision)

All errors are logged with actionable guidance, and the skill provides clear next steps for resolution.
## Preflight additions (learned 2026-12-18 full-suite run)

- **SMART preflight**: `smart_on` defaults to `false` in `dto.Settings`. Before any case touching `/api/disk/*/smart/*`, set it with a full-object `PUT /api/settings` (`smart_on:true`), verify `/api/capabilities` → `lib_smart_available:true` and that at least one disk returns 200 on `/api/disk/{id}/smart/health`; restore `smart_on:false` (or the recorded original) at teardown. Without this the endpoints return 409 "SMART integration is disabled in settings".
- **HA credential preflight**: cases that read HA entity state (`sensor.srat_*`) need a Home Assistant long-lived access token. Ask for it in the startup questions (alongside Samba credentials) and store it as `HA_TOKEN`. If absent, mark those cases `skip` with reason `env-blocked: no HA token` instead of attempting.
- **Socat listener cleanup**: after every addon (re)start, kill *all* `socat TCP-LISTEN:3000` processes before starting exactly one fresh listener (`pkill -f "socat TCP-LISTEN:3000"` then `nohup socat TCP-LISTEN:3000,fork,reuseaddr TCP:127.0.0.1:<port> &`). Multiple listeners accumulate across restarts and cause inconsistent routing.
- **Resumable shards**: for suites larger than ~20 cases, split execution into shards of ≤5 cases and persist progress to `docs/test/runs/<stamp>-remote.json` after each shard so a session can be resumed without re-running completed cases.

## Hard rules (2026-12-19 full-suite lessons)

### Test subject invariance (NEVER mix builds)
The subject under test must be identical for the whole suite. A case that recreates the addon container (factory reset, full restart, protection-mode toggle) re-installs the released image binary and wipes the upgrade dir: after such a case you MUST re-deploy the same dev build, verify the running version (`telemetry configured ... version=` or `strings /usr/local/bin/srat-server-musl`), and only then continue. Record the running version per case in the manifest. If re-deploying is impossible, stop and ask the user; never continue silently on the released binary.

### Environment gaps are never silently accepted
If a fixture is missing (HA-managed mount, `srat.zip`, NTFS/SMART-capable disk, HA long-lived token), either provision it (recipes below) or ask the user. A skip must carry the exact probe output and the reason.

### srat.zip packaging preflight (before HACS zip cases, e.g. 007.011 / 010.006)
`mise run //backend:build` embeds the HACS zip at `backend/src/internal/assets/srat.zip`. Before running zip-layout cases:
1. Probe: `test -f backend/src/internal/assets/srat.zip || test -f /mnt/data/supervisor/app_configs/local_sambanas2/upgrade/srat.zip` on the host.
2. If missing, regenerate: `rm -f backend/src/internal/assets/srat.zip && mise //custom_components:package-hacs -- --output backend/src/internal/assets/srat.zip --version <ver>` and copy it to the host upgrade dir if the case reads it there.
3. Verify layout: `unzip -l srat.zip | grep -c "srat/"` must be 0 (no nested dup).
If the artifact still cannot be produced, ask the user instead of skipping silently.

### HA long-lived token (Phase-0 question)
Ask once for an HA long-lived access token for cases that read `sensor.srat_*` via `https://<host>/api/states` (e.g. 002.005, 003.010). With no token those cases are blocked-with-reason (see srat#1791), not silently skipped.

### Manifest writes: validated helper only
Never redirect jq output straight onto the manifest. Use:
```bash
.opencode/skills/test-remote-environment/scripts/manifest-patch.sh \
  docs/test/runs/<stamp>-remote.json \
  '(.cases[] | select(.id=="042")) |= (.status="pass" | .duration_s=120)'
```
It patches a copy, validates JSON and the case count, then moves atomically. An invalid or truncating patch leaves the manifest untouched.

### MUI locator helpers (Playwright)

Reusable recipes for the recurring MUI interaction problems seen in live runs:

```ts
// Row by visible name inside a MUI tree (names live on p[aria-label], rows nest).
const rowFor = (page, name) =>
  page.locator('[role="treeitem"]').filter({ hasText: name }).first();

// Icon button by its MUI svg test id (icons get auto testids such as "DeleteIcon").
const iconButton = (scope, iconTestId) =>
  scope.locator(`button:has(svg[data-testid="${iconTestId}"])`);

// Autocomplete poppers intercept nearby clicks: dismiss before submitting.
await page.keyboard.press("Escape");
```

- Prefer `getByRole("textbox", { name })` over `getByLabel`: MUI labels also match trailing icon buttons.
- Hover tooltips intercept pointer events; press `Escape` or use `force: true` deliberately.
- React Router stores app state under `history.state.usr`; assert on that, not `history.state` directly.
