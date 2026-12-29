<div align="center">

<img src="assets/icon.png" width="160" height="160" alt="Deal Watcher logo">

### Native Linux and Windows Facebook Marketplace deal watcher.

Fresh listings first, alerts 24/7 by desktop notification and/or email. No account needed beyond your own Facebook login, no ads and no tracking. Your config, deals database and Facebook session stay on your computer.

[![Release](https://img.shields.io/github/v/release/mrrwhoo1/Deal-Watcher?logo=github&label=Release)](https://github.com/mrrwhoo1/Deal-Watcher/releases/latest)
[![Downloads](https://img.shields.io/github/downloads/mrrwhoo1/Deal-Watcher/total?logo=github&label=Downloads)](https://github.com/mrrwhoo1/Deal-Watcher/releases)
[![Stars](https://img.shields.io/github/stars/mrrwhoo1/Deal-Watcher?style=flat&logo=github)](https://github.com/mrrwhoo1/Deal-Watcher/stargazers)
[![Linux](https://img.shields.io/badge/Linux-x86__64-FCC624?logo=linux&logoColor=black)](#installation--updating)
[![Windows](https://img.shields.io/badge/Windows-x86__64-0078D6?logo=windows&logoColor=white)](#installation--updating)
[![Go](https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go&logoColor=white)](#build-from-source)
[![Fyne](https://img.shields.io/badge/UI-Fyne-2C68FF)](https://fyne.io/)
[![Under 20 MB](https://img.shields.io/badge/Executable-%3C%2020%20MB-brightgreen)](#downloads)
[![License: GPL-3.0](https://img.shields.io/badge/License-GPL%20v3-blue?logo=gnu)](LICENSE)

[**Download executables**](https://github.com/mrrwhoo1/Deal-Watcher/releases/latest) &nbsp;|&nbsp; [Features](#features) &nbsp;|&nbsp; [First-time setup](#first-time-setup) &nbsp;|&nbsp; [Build from source](#build-from-source)

</div>

---

## Contents

- [Downloads](#downloads)
- [What's new](#whats-new)
- [Features](#features)
- [First-time setup](#first-time-setup)
- [Installation / Updating](#installation--updating)
- [GUI](#gui)
- [Alerts and configuration](#alerts-and-configuration)
- [CLI flags](#cli-flags)
- [Updates](#updates)
- [Important notes](#important-notes)
- [Build from source](#build-from-source)
- [Open source](#open-source)

---

Native Linux and Windows desktop app that watches Facebook Marketplace in **your chosen location** for fresh deals and alerts you 24/7 by desktop notification and/or email.

Built with Go and Fyne — the GUI and CLI share one codebase. No Python runtime, Node, Playwright, Qt, or bundled Chromium.

Works for any Marketplace area, category, and currency: pick from Phones, Clothes, Cars, Shoes, Houses, or your own custom search terms, then set your location, price range, and include/exclude keywords. The starter Phones preset targets popular phone models and excludes iCloud/activation lock, FRP, for-parts, bad-ESN, and similar listings — everything is editable in the GUI.

Source code and releases: https://github.com/mrrwhoo1/Deal-Watcher

## Downloads

Get the UPX-compressed executables from the [latest release](https://github.com/mrrwhoo1/Deal-Watcher/releases/latest), or build them locally into `dist-go/`:

| File | Size | Notes |
|---|---|---|
| `DealWatcher-linux.upx` | ~16.3 MiB (< 20 MB) | Linux x86_64, glibc 2.35+ (Ubuntu 22.04 compatible) |
| `DealWatcher-windows.upx.exe` | ~13.8 MiB (< 20 MB) | Windows x86_64 |

Uncompressed builds (`DealWatcher-linux`, `DealWatcher-windows.exe`) are also produced locally for anyone who prefers not to run UPX-packed binaries.

## What's new

- **Fresh listings first**: searches use newest-first sorting and the past-day filter, with deeper accumulated scrolling (up to 80 listings per search), badge/price filtering, and a retry for slow page loads, so minutes-old posts surface instead of relevance-ranked old listings.
- **Live posted ages**: reads Facebook's embedded `creation_time`, displays ages that advance with time, and offers live Deals filters — `Recent (7 min)`, `Today`, `3 days`, `Week`, `All`.
- **Category presets**: Phones, Clothes, Cars, Shoes, Houses, plus custom "Other" terms; selecting a preset auto-fills include/exclude keywords and generates `search_urls`.
- **Listing descriptions in email alerts**: fetches seller descriptions from item pages in parallel with a best-effort timeout.
- **Clickable desktop notifications**: clicking a notification opens the listing in your default browser on Linux and Windows.
- **Customizable appearance**: System/Light/Dark mode, 7 accent colour themes, 5 font families, 4 font sizes.
- **Visible browser download**: if no supported browser is installed, a popup says so before downloading a portable Chromium once.

## Features

- Watch Marketplace search URLs for new listings every few minutes, 24/7, with jitter between checks.
- Filter by city, price range, maximum listing age, include/exclude keywords, and "great deal" price thresholds.
- Desktop alerts (`gdbus`, `notify-send`, `kdialog` on Linux; PowerShell balloon toasts on Windows) and optional Gmail/SMTP email alerts.
- SQLite dedupe database so the same listing is only alerted once; scanned history and deals persist across restarts.
- Uses your installed Chrome, Chromium, Edge, or Brave via CDP; downloads a portable Chromium once into the app data directory when no supported browser exists.
- Headless CLI loop (`--cli`), single scan (`--once`), visible Facebook login (`--login`), and `--version`.
- Font family/size, theme mode, and colour palette choices saved between launches.

## First-time setup

1. Run the executable. On first launch it creates a starter `config.yaml` (Phones preset with example location and price range) in the app data directory:
   - Linux: `~/.local/share/phone-deal-watcher/`
   - Windows: `%LOCALAPPDATA%\PhoneDealWatcher\`
2. Log in to Facebook once so Marketplace search works:
   - In the GUI, click **Facebook login** (Settings) or **Facebook Login** (Dashboard), sign in in the visible browser window, then close that browser window.
   - Or from a terminal: `./DealWatcher-linux.upx --login` / `.\DealWatcher-windows.upx.exe --login`
3. Click **Start Watching** in the GUI, or run `--cli` for 24/7 headless mode.

The browser window used for login is separate from your everyday browser profile (`.fb_profile` in the app data directory); your Facebook session stays local.

## Installation / Updating

**Linux**

```bash
chmod +x DealWatcher-linux.upx
./DealWatcher-linux.upx
```

To launch it by name from a terminal or file manager:

```bash
cp DealWatcher-linux.upx ~/.local/bin/dealwatcher
chmod +x ~/.local/bin/dealwatcher
```

**Windows**

Double-click `DealWatcher-windows.upx.exe`. If SmartScreen prompts, choose **More info → Run anyway**.

**Updating**

Download the newest executable from [GitHub Releases](https://github.com/mrrwhoo1/Deal-Watcher/releases/latest) and replace the old one. Your `config.yaml`, `deals.db`, `watcher.log`, and `.fb_profile` live in the app data directory and are kept, so you do not need to log in to Facebook again or lose scanned history.

## GUI

Native Fyne app, System/Light/Dark mode, 7 colour themes (Indigo, Orange, Green, Red, Teal, Pink, Cyan), 5 bundled font families (Noto Sans, Modern Sans, Compact, Classic Serif, Monospace), and 4 font sizes (Small to Extra Large).

- **Dashboard** — status, deal/alert counters, activity feed (clickable alerts), Start / Stop / Check now / Restart / Facebook login, and compact Exit button.
- **Deals** — matched deals with price, live posted age, description, open-link icon, and clickable Marketplace rows; filter by `Recent (7 min)`, `Today`, `3 days`, `Week`, or `All`.
- **Preferences** — category presets and custom "Other" terms, price range, maximum listing age (`Today (1 day)`, `3`, `7`, `14`, `30 days`, `Any age`), include/exclude keywords, and auto-generated `search_urls`.
- **Settings** — appearance (theme mode, colour theme, font, font size), scan interval, headless browser toggle, desktop notifications, location/city, Facebook login, reset scanned deals, and shortcuts to open the config and data folders.
- **About** — version (`--version` reports `Deal Watcher <version>`), developer, GitHub links, and **Check for updates**.

Changes to appearance apply immediately; watcher settings take effect after restarting the watcher.

## Alerts and configuration

`config.yaml` is stored in the app data directory and is gitignored (it may contain your Gmail App Password). Defaults use neutral placeholders (`yourgmail@gmail.com` / `YOUR_GMAIL_APP_PASSWORD`); no personal address, password, or Facebook session is embedded in the source or executables.

To enable email alerts, set `alerts.email.enabled: true` and fill in your SMTP settings. Gmail requires an **App Password**, not your account password (`smtp.gmail.com`, port `587` with STARTTLS or `465` with TLS).

To use the app outside the starter example, set your Marketplace city/link under **Settings → Location**, then set `price.min`, `price.max`, `currency` (for example `USD` or `ZMW`), and any `great_deals` thresholds in your local currency units. Price filtering compares the numeric value from the listing's price text, so matching those numbers to your local currency matters.

Useful settings:

| Section | Keys |
|---|---|
| `location` | `city`, `search_urls` (generated automatically from chosen categories/keywords) |
| `price` | `min`, `max` (in your local currency units) |
| `categories`, `custom_terms` | selected presets and custom search terms |
| `include_keywords`, `exclude_keywords` | match filters; presets fill these automatically |
| `alerts` | `desktop`, `email.enabled`, `smtp_host`, `smtp_port`, `smtp_user`, `smtp_password`, `from_addr`, `to_addr` |
| `watcher` | `interval_minutes` (default 7), `jitter_seconds`, `max_listings_per_search` (default 80), `headless`, `profile_dir`, `max_age_days`, `skip_if_age_unknown`, `db_path`, `log_path` |

Desktop notifications are time-bounded; after repeated failures they pause for 5 minutes so email alerts keep flowing. Clicking a desktop notification opens the matching listing in your default browser.

## CLI flags

```bash
./DealWatcher-linux.upx             # native GUI (default)
./DealWatcher-linux.upx --cli       # 24/7 watcher loop, no GUI
./DealWatcher-linux.upx --once      # one scan and exit
./DealWatcher-linux.upx --login     # visible browser for Facebook login, then one scan
./DealWatcher-linux.upx --test-alert
./DealWatcher-linux.upx --version
./DealWatcher-linux.upx --help
```

Windows uses `.\DealWatcher-windows.upx.exe` with the same flags.

## Updates

On startup and via **About → Check for updates**, the app queries `https://api.github.com/repos/mrrwhoo1/Deal-Watcher/releases/latest`. Results are cached for 6 hours in `update_cache.json`; draft, prerelease, and non-official releases are ignored.

## Important notes

- Facebook Marketplace access requires a one-time Facebook login. Posting times, sorting, and available cards depend on what Facebook provides and can change without notice; some listings may have no readable posted date.
- Desktop notifications on Linux need a working Freedesktop notification daemon (`gdbus`, `notify-send`, or `kdialog`). If no daemon responds, email alerts still work.
- If no supported browser (Chrome, Chromium, Edge, Brave) is installed, the app shows a popup explaining that none was found and downloads a portable Chromium once into the app data directory. This can take a few minutes and requires internet access.
- Keep your `config.yaml` private — it holds your SMTP credentials. Never share it or commit it to git.
- Respect Facebook's terms of service and applicable laws, and use Deal Watcher responsibly.

## Build from source

Requires Go 1.24+ and cgo. From the repo root:

```bash
./build.sh
```

Install the Fyne build dependencies first (Debian/Ubuntu):

```bash
sudo apt-get install gcc pkg-config libgl1-mesa-dev xorg-dev libxkbcommon-dev libxxf86vm-dev
```

Optional extras before running `./build.sh`:
- Windows cross-compile: `sudo apt-get install gcc-mingw-w64-x86-64`
- Under-20 MB compressed executables: UPX 4.2.4 (`upx` on PATH), e.g.
  ```bash
  curl -L -s https://github.com/upx/upx/releases/download/v4.2.4/upx-4.2.4-amd64_linux.tar.xz | tar -xJ
  sudo cp upx-4.2.4-amd64_linux/upx /usr/local/bin/
  ```
- The Windows `.exe` embeds `assets/icon.ico` as `IDI_ICON1` for the Explorer/file icon; the GUI icon and dashboard logo come from the embedded `assets/icon.png`.

GitHub Actions (`.github/workflows/build.yml`) builds and compresses both executables on new `v*` tags or manual dispatch.

## Open source

Deal Watcher is licensed under the **GNU General Public License v3.0 (GPL-3.0)**.

Copyright © 2026 Maron H. Chilomo.

You may use, study, modify, and redistribute this project under the terms of the GPL-3.0. If you distribute modified versions of GPL-covered code, you must comply with the licence's applicable conditions, including providing the corresponding source code as required.

See the [`LICENSE`](LICENSE) file for the full licence text and [`NOTICE`](NOTICE) for the project copyright and third-party licensing notice. The full GPL-3.0 text and the complete list of third-party modules and their licences ([`assets/third_party_licenses.txt`](assets/third_party_licenses.txt)) are also available in the app under **About → Open-source licences**.

Source code, issues, and releases: https://github.com/mrrwhoo1/Deal-Watcher

### Third-party components

Deal Watcher uses open-source libraries including Fyne, chromedp, modernc.org/sqlite, yaml.v3, and their transitive dependencies, plus bundled Liberation font files. These components retain their respective copyrights and are subject to their own licence terms (mostly MIT, BSD-2/3-Clause, Apache-2.0, ISC, and SIL OFL 1.1 for the fonts). The GPL-3.0 licence for Deal Watcher does not replace or override those terms.

Please review the applicable third-party licences before redistributing the application or its bundled components.
