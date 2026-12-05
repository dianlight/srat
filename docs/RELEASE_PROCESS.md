<!-- START doctoc generated TOC please keep comment here to allow auto update -->
<!-- DON'T EDIT THIS SECTION, INSTEAD RE-RUN doctoc TO UPDATE -->

**Table of Contents** _generated with [DocToc](https://github.com/thlorenz/doctoc)_

- [Release process (GitHub Actions)](#release-process-github-actions)
  - [Purpose](#purpose)
  - [Mandatory rule: Never release manually](#mandatory-rule-never-release-manually)
  - [How it works](#how-it-works)
  - [Usage](#usage)
    - [From the command line (via mise)](#from-the-command-line-via-mise)
    - [From GitHub CLI](#from-github-cli)
  - [Manual trigger from GitHub UI](#manual-trigger-from-github-ui)
  - [What happens behind the scenes](#what-happens-behind-the-scenes)
  - [Prerequisites](#prerequisites)
  - [Troubleshooting](#troubleshooting)
    - [Build failed after CHANGELOG was updated](#build-failed-after-changelog-was-updated)
    - [Re-running a failed release](#re-running-a-failed-release)
  - [Where to look in the repo](#where-to-look-in-the-repo)

<!-- END doctoc generated TOC please keep comment here to allow auto update -->

# Release process (GitHub Actions)

This document explains how to create a release using the automated GitHub Actions workflows.

## Purpose

The release process automates version tagging, changelog management, building, and publishing. All running server-side in GitHub Actions. No local polling or waiting required.

## Mandatory rule: Never release manually

Releases **must** be performed exclusively through the corrected GitHub Action (`release.yaml`, invoked via `mise run release` or `gh workflow run release.yaml`).

- **Do NOT** run `git tag`, `git push` of a release tag, or hand-edit `CHANGELOG.md` to cut a release. Manual tagging bypasses `build.yaml`'s release detection (which keys off the `chore(release): <version>` commit produced by `release.yaml`) and will not create the published GitHub release or reset the CHANGELOG for the next cycle.
- If a release is needed, trigger the workflow and let it commit, tag, build, and publish. Do not emulate the workflow locally.
- This rule is non-negotiable for this project; see `AGENTS.md`.

## How it works

The release is orchestrated by two GitHub Actions workflows:

1. **`release.yaml`** - Triggered manually. Calculates the version (or uses a provided one), updates `CHANGELOG.md`, commits and pushes directly to `main`.
2. **`build.yaml`** - Triggered by the push to `main`. Detects the release commit via its message, builds all artifacts, creates a **published** GitHub release (not draft), and resets `CHANGELOG.md` for the next development cycle.

```mermaid
flowchart TD
    A[Developer triggers release] --> B[release.yaml]
    B -->|Commits CHANGELOG to main| C[build.yaml triggers]
    C -->|Tests + Build + Published release| D[✅ Release live]
    C -->|Resets CHANGELOG| E[Next dev cycle]
```

## Usage

### From the command line (via mise)

```sh
# Auto-calculate version (next patch for current year.month)
mise run release

# Specify exact version
mise run release -- --version 2026.07.1
```

### From GitHub CLI

```sh
# Auto-calculate version
gh workflow run release.yaml --ref main

# Specify version
gh workflow run release.yaml --ref main -f version=2026.07.1
```

## Manual trigger from GitHub UI

1. Go to **Actions → Release → Run workflow**
2. Optionally enter a version (e.g. `2026.07.1`). Leave empty for auto-calculation.
3. Click **Run workflow**

The workflow will handle everything automatically. You can monitor progress in the Actions tab.

## What happens behind the scenes

| Step | Workflow       | What it does                                                        |
| ---- | -------------- | ------------------------------------------------------------------- |
| 1    | `release.yaml` | Calculates version (or uses input)                                  |
| 2    | `release.yaml` | Replaces `## [ 🚧 Unreleased ]` with `## <version>` in CHANGELOG.md |
| 3    | `release.yaml` | Commits and pushes CHANGELOG.md directly to `main`                  |
| 4    | `build.yaml`   | Detects release commit from commit message                          |
| 5    | `build.yaml`   | Runs backend, frontend, and custom component tests                  |
| 6    | `build.yaml`   | Builds all binaries and HACS component                              |
| 7    | `build.yaml`   | Creates a **published** GitHub release (not draft) with all assets  |
| 8    | `build.yaml`   | Resets CHANGELOG.md for next development cycle                      |

## Prerequisites

- GitHub Actions must be enabled for the repository
- The `GITHUB_TOKEN` must have `contents: write` permission (default for Actions)
- A clean `CHANGELOG.md` with an `## [ 🚧 Unreleased ]` section

## Troubleshooting

### Build failed after CHANGELOG was updated

The CHANGELOG commit was pushed but `build.yaml` failed. To recover:

- Check the build failure in Actions → build
- Fix the issue and push to `main`
- The build will re-trigger and detect the release commit

### Re-running a failed release

The release workflow is **idempotent** — it is safe to re-run:

- If the CHANGELOG already has the version (from a previous partial run), the timestamp is updated to force a commit.

```sh
# Re-trigger the full release process (safe to run multiple times)
gh workflow run release.yaml --ref main

# Or re-trigger just the build if the release commit is already on main
gh workflow run build.yaml --ref main
```

## Where to look in the repo

- Release workflow: `.github/workflows/release.yaml`
- Build workflow (creates release + resets CHANGELOG): `.github/workflows/build.yaml`
- CHANGELOG: `CHANGELOG.md`
- Legacy script (deprecated): `scripts/release.sh`
