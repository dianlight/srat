# SRAT — SambaNAS Rest Administration Tool

<p align="center">
  <img src="docs/full_logo.png" alt="SRAT logo" width="240">
</p>

<p align="center">
  **Modern, friendly web UI + REST API to configure Samba on Home Assistant.**<br>
  Disks · Volumes · Mounts · Shares · Users · Health — in one place.
</p>

<p align="center">
  <a href="https://github.com/dianlight/srat/releases/latest"><img src="https://img.shields.io/github/v/release/dianlight/srat?include_prereleases&style=for-the-badge" alt="Release"></a>
  <a href="https://github.com/dianlight/srat/actions"><img src="https://img.shields.io/github/actions/workflow/status/dianlight/srat/build.yaml?style=for-the-badge" alt="Build"></a>
  <a href="https://codecov.io/github/dianlight/srat"><img src="https://img.shields.io/codecov/c/github/dianlight/srat?style=for-the-badge" alt="Coverage"></a>
  <a href="https://github.com/dianlight/srat/blob/main/LICENSE"><img src="https://img.shields.io/github/license/dianlight/srat?style=for-the-badge" alt="License"></a>
  <a href="https://hacs.xyz"><img src="https://img.shields.io/badge/HACS-Custom-41BDF5?style=for-the-badge" alt="HACS"></a>
</p>

<p align="center">
  <a href="https://github.com/sponsors/dianlight"><img src="https://img.shields.io/github/sponsors/dianlight?style=for-the-badge&logo=githubsponsors&color=EA4AAA" alt="Sponsor"></a>
  <a href="https://www.buymeacoffee.com/ypKZ2I0"><img src="https://img.shields.io/badge/Buy%20me%20a%20coffee-FFDD00?style=for-the-badge&logo=buymeacoffee&logoColor=black" alt="Buy me a coffee"></a>
  <a href="https://opencode.ai/go?ref=HKKSCM481M"><img src="https://img.shields.io/badge/OpenCode%20Go%20Referral-5%20credit-7C3AED?style=for-the-badge" alt="OpenCode Go referral"></a>
</p>

---

## ✨ Why SRAT

- **One screen for everything** — disks, volumes, mounts, shares, users, health.
- **No YAML** — legacy SambaNAS YAML config is being retired; SRAT is the new way.
- **REST API first** — automate everything, script your NAS.
- **Home Assistant native** — addon + HACS custom component, Supervisor autodiscovery.
- **Reliable by design** — WAL SQLite, bounded buffers, cancellation, health monitoring.
- **Open source (Apache 2.0)** — fork it, extend it, contribute.

## 📊 Project status

- **Stable:** `2026.10.1` — disks, partitionless volumes, mounts, Samba shares/users, dashboard, HA integration, SMART/health.
- **Beta** (enable `experimental_lab_mode`): HDIdle per-disk, smb.conf view, NFS for HA, SMB over QUIC, addon mDNS, share subfolders.
- **Alpha** (excluded from release builds): HA custom-component tools.

## 🚀 Install

[![Add-on repository](https://my.home-assistant.io/badges/supervisor_add_addon_repository.svg)](https://my.home-assistant.io/redirect/supervisor_add_addon_repository/?repository_url=https%3A%2F%2Fgithub.com%2Fdianlight%2Fhassio-addons)

or beta:

[![Beta repository](https://my.home-assistant.io/badges/supervisor_add_addon_repository.svg)](https://my.home-assistant.io/redirect/supervisor_add_addon_repository/?repository_url=https%3A%2F%2Fgithub.com%2Fdianlight%2Fhassio-addons-beta)

Repositories: [stable](https://github.com/dianlight/hassio-addons) · [beta](https://github.com/dianlight/hassio-addons-beta)

### Home Assistant custom component (HACS)

1. HACS → Integrations → Custom repositories → add `https://github.com/dianlight/srat` (Integration).
2. Search "SRAT", install, restart HA.

Or manual: download `srat.zip` from [releases](https://github.com/dianlight/srat/releases).

## 🖼️ Examples

| Volumes                                                                        | Shares                                                                          |
| ------------------------------------------------------------------------------ | ------------------------------------------------------------------------------- |
| ![Volumes](docs/test/runs/20261218T160010Z-evidence/b15-003009-ui-volumes.png) | ![Shares](docs/test/runs/20261218T160010Z-evidence/rg-078-new-share-dialog.png) |

| Home Assistant panel                                                            | Mount dialog                                                               |
| ------------------------------------------------------------------------------- | -------------------------------------------------------------------------- |
| ![HA panel](docs/test/runs/20261218T160010Z-evidence/rk-095-ha-panel-labon.png) | ![Mount](docs/test/runs/20261218T160010Z-evidence/rg-075-mount-dialog.png) |

| Dashboard overview                                                                 |
| ---------------------------------------------------------------------------------- |
| ![Dashboard](docs/test/runs/20261218T160010Z-evidence/rl-100-dashboard-before.png) |

## 💖 Support / Donate

If SRAT helps you, please consider supporting development:

- [GitHub Sponsors](https://github.com/sponsors/dianlight)
- [Buy me a coffee](https://www.buymeacoffee.com/ypKZ2I0)

Referral: <a href="https://opencode.ai/go?ref=HKKSCM481M"><img src="https://img.shields.io/badge/OpenCode%20Go%20Referral-5%20credit-7C3AED?style=for-the-badge" alt="OpenCode Go referral"></a> — you get $5 credit, I get $5.

## 📚 Docs

- [Settings](docs/SETTINGS_DOCUMENTATION.md)
- [SMB over QUIC](docs/SMB_OVER_QUIC.md)
- [Share Subfolders](docs/SHARE_SUBFOLDERS.md)
- [Telemetry](docs/TELEMETRY_CONFIGURATION.md)
- [HA Integration](docs/HOME_ASSISTANT_INTEGRATION.md)

## 🤝 Contribute

Releases automated via GitHub Actions:

```sh
mise run release
mise run release -- --version 2026.07.1
gh workflow run release.yaml --ref main
```

See [Release process](docs/RELEASE_PROCESS.md).

## 📄 License

[Apache 2.0](./LICENSE)
