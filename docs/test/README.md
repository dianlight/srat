# Test Cases

This directory contains test case specifications for the SRAT project. Test cases are designed to be executed on remote test environments with Home Assistant and the SRAT addon.

## Naming Convention

Test case files follow the pattern `<func-id>.<test-id>_<description>.md`, where:

- `func-id`: 3-digit number identifying the UI macro functionality (e.g., `001` for share operations, `002` for disk operations)
- `test-id`: 3-digit number identifying the specific test within the functionality
- `description`: lowercase with hyphens replacing spaces

Example: `001.001_create-a-share.md` - first share creation test

## Directory Structure

- `docs/test/backend/` - Backend test cases (API, service, GORM helpers)
- `docs/test/frontend/` - Frontend test cases (UI, components, RTK queries)

## Test Case Format

Every test case must contain exactly 3 phases:

### 1. Preparation

- Steps necessary to set and check the environment necessary for the test
- If preparation fails and cannot be completed, the test is **skipped**
- Include specific commands, state checks, and prerequisites
- Must verify the test environment is in a known good state before execution

### 2. Execution

- Steps to test and assert the correct execution
- Must include specific assertions and expected outcomes
- Scripts should minimize token usage and alternative interpretation
- Include expected vs. actual outcome comparisons

### 3. Validation (Optional)

- Final validation to test and validate the execution
- Used to confirm the test objective was met
- May include post-condition checks, state verification, or cleanup

## Execution Environment

- Tests are designed for remote execution with Home Assistant OS
- SRAT addon must be installed and running
- Access to Samba shares, disks, and Home Assistant components as specified
- Tests may require specific addon configurations or addon states

## Running Tests

Test cases can be executed using the Home Assistant test framework or manually via SSH/terminal access to the addon container.

## Batch Execution Order

Remote runs should prefer batching selected cases by shared preparation and global state instead of executing them in file order. This section is the authoritative batch map for the `test-remote-environment` skill. Run only the selected cases, preserve the documented intra-batch order, and keep destructive batches isolated.

| Batch | Shared setup or state            | Cases                                                                                                                                                         | Sequencing notes                                                                                                            |
| ----- | -------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| B0    | Suite preflight and deploy       | all selected cases                                                                                                                                            | Deploy once, verify the binary executes, capture baseline snapshots, and start the frontend once when UI cases are selected |
| B1    | Read-only baseline               | frontend `003.009`, `003.011`, `003.012`, `003.013`, frontend `007.001`, frontend `007.003`, `008.001`, `010.003`, `010.004`, `010.006`                       | Establish a clean baseline before mutations                                                                                 |
| B2    | SMART and disk health            | `002.001` → `002.002` → `002.003` → `002.004`                                                                                                                 | Read-only checks first, then lifecycle and edge cases; keep `002.005` for B6                                                |
| B3    | Lab OFF                          | backend `007.003`, `003.001` → `003.002` → `003.003` → `003.004`, optional frontend `007.006` lab-off half                                                    | Set lab mode OFF once and reuse frontend, partition variables, and mount state                                              |
| B4    | Normal stateful UI and API       | non-protected `001.*`, remaining non-protected `003.*`, `004.001`-`004.004`, `004.007`, `006.001`, `006.002`, `006.005` last                                  | Protection OFF, default lab mode; share fixtures and cleanup between cases                                                  |
| B5    | mDNS direct, no custom component | `007.004` → `007.005` → `007.007` → `007.008` → `007.006`                                                                                                     | One `dns-sd` window, one direct-mode settings group, component absent, one baseline restore                                 |
| B6    | Custom component installed       | `006.007`, frontend `006.003`, frontend `003.010`, `002.005`                                                                                                  | Deploy and reload once, then run every component-dependent case                                                             |
| B7    | Protection ON                    | `001.007` backend + frontend, `001.010`, `003.025`, backend `006.003`, `006.004`, `006.006`, `007.009`, `008.002`, `008.004`, `008.005`, `008.003`, `008.006` | Toggle protection once and keep problem/ignore cases in a controlled order                                                  |
| B8    | SecureMode and door options      | `010.001` → `010.002` → `010.003` → `010.004` → `010.005`; `010.006` isolated                                                                                 | Addon options replacements are disruptive; quarantine them                                                                  |
| B9    | Credential and DB destructive    | `004.005` → `004.006`, then `009.001` → `009.002`                                                                                                             | Admin mutations first, then DB wipes; restore from the suite-level pristine snapshot                                        |

## Intra-batch Ordering Rules

- B3: keep `003.001` → `003.002` → `003.003` → `003.004` together because they reuse the lab-OFF setup and the same partition state.
- B4: run `006.005` last because its restart and malformed-frame checks invalidate other WebSocket listeners.
- HA-mount cases: run detection and guards, then propagation, then persistence pairs; generate fresh mount names and check stale rows before each mount.
- Destructive filesystem cases: run read-only and label checks first, `003.006` set-label next, and `003.005` destructive format last. Treat a stale label as a cache bug instead of reformatting.
- User cases: run tab/read-only, create, edit/share chips, and delete before admin rename/password changes. Run wizard-sensitive UI cases before B9.
- B7 dashboard cases: run `008.002` → `008.004` → `008.005` → `008.003` → `008.006` because the ignore flow changes problem state.
- B5: run withdrawal (`007.006`) after the broadcast cases, then restore the original settings once.
- B8: keep `010.002` after `010.001` because it depends on the door-closed setup; end with `010.005`.
- B9: use WAL-aware snapshots, explicit database filenames, no glob deletes, and one final baseline restore.

## Maintaining Batches

- When adding, removing, renaming, or changing a case, update its batch assignment in this file in the same change. Choose the batch whose shared setup and addon mode already satisfies the case Preparation section.
- If a case changes global prerequisites such as lab mode, protection mode, custom component state, mDNS mode, door options, or database state, move it to the matching batch in the same change.
- Prefer shared fixtures: one deploy for the run, one frontend startup for the UI phase, and one pristine settings snapshot, WebSocket listener, or log cursor per batch.
- Keep destructive or global-option cases (`004.005`, `004.006`, `009.*`, `010.*`) out of ordinary batches.
- Fix duplicate case IDs (`003.014` and `001.012`) before adding batch references that depend on them.
- Replace hardcoded commit or branch prerequisites with capability checks so cases remain valid as builds move.
