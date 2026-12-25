# Phone Deal Watcher (Facebook Marketplace)

A small local tool that watches Facebook Marketplace searches for phone deals in Lusaka, Zambia and alerts you by **desktop notification** and/or **email**.

It is designed to be run on your own always-on machine (24/7) and to be conservative (polling every few minutes) to reduce account risk.

## What it does
- Opens your saved Marketplace search URLs (Playwright, persistent login session)
- Collects recent listings
- Filters by price (ZMW 500–3500 by default), include keywords (Pixel 5-7 Pro, iPhone XR-12, Samsung S20-S22, Infinix, Itel)
- Rejects deal-breakers like "iCloud locked" / "activation lock" / FRP / "for parts"
- Scores "HOT" deals using per-model target prices in `config.yaml`
- Sends desktop + email alerts for new matches
- Stores seen listings in `deals.db` so you don't get spammed

## Setup

### 1) Install Python deps
```bash
cd /home/mrrwhoo/projects/phone-deal-watcher
python3 -m venv .venv
source .venv/bin/activate
pip install -r requirements.txt
python -m playwright install chromium
```

### 2) Configure
Copy the example config and edit it:
```bash
cp config.example.yaml config.yaml
```
Then edit `config.yaml`:
- Confirm/adjust `search_urls` (open them in your browser first to make sure they show the right results for Lusaka)
- Set your real `great_deals` targets
- For email alerts: set `alerts.email.*` (for Gmail use an **App Password**, not your normal password)
- Set `watcher.headless: false` for the first run so you can log in

### 3) First run (login to Facebook)
```bash
source .venv/bin/activate
python watcher.py --once --login
```
- A browser window opens. Log into Facebook, make sure Marketplace loads.
- Close the browser or let the script finish. Your session is saved in `.fb_profile/`.

### 4) Run continuously (24/7)
```bash
source .venv/bin/activate
python watcher.py
```
This polls every `interval_minutes` (default 7) with a small random jitter.

## Downloadable executable (Linux & Windows)
No Python needed. Download the file for your OS from the GitHub Releases page:
- **Windows:** `DealWatcher-windows.exe` — double-click to launch the GUI
- **Linux:** `DealWatcher-linux` — `chmod +x DealWatcher-linux && ./DealWatcher-linux`

On first launch the app creates `config.yaml` and downloads Chromium once (~150MB, requires internet). Your settings, Facebook login session, and deals database are stored in:
- Windows: `%LOCALAPPDATA%\PhoneDealWatcher\`
- Linux: `~/.local/share/phone-deal-watcher/`

To build the executable yourself (or for CI):
```bash
pip install -r requirements-build.txt
python build_executable.py
```
GitHub Actions (`.github/workflows/build.yml`) builds both OS executables on version tags (`v*`).

## Screenshots

### Dashboard
![Dashboard](screenshots/25-12-2026/dashboard.png)

### Preferences
![Preferences](screenshots/25-12-2026/preferences.png)

### Deals
![Deals](screenshots/25-12-2026/deals.png)

### Logs
![Logs](screenshots/25-12-2026/logs.png)

## Desktop GUI (Linux & Windows)
A lightweight local web GUI (opens in your browser, no Qt dependency) shares the exact same `watcher.py` core (config, scraping, filtering, alerts, SQLite).

Launch it with:
```bash
source .venv/bin/activate   # Windows: .venv\Scripts\activate
python desktop_gui.py
# or: python watcher.py --gui
```
Then open the printed URL (http://127.0.0.1:8765/).

Windows setup (PowerShell):
```powershell
python -m venv .venv
.\.venv\Scripts\Activate.ps1
pip install -r requirements.txt
python -m playwright install chromium
python desktop_gui.py
```

GUI tabs:
- **Dashboard** — Start/Stop 24/7 watcher, Scan Now, Facebook Login (one-time), Test Alert
- **Preferences** — edit search URLs, price range, max listing age, keywords, great-deal caps, timing, desktop/email alerts; click **Save Preferences** (changes apply on the next scan)
- **Deals** — browse saved matches with prices, age, location, HOT flag; open the Facebook link
- **Logs** — live log view

The GUI and CLI share a lock file (`.watcher.lock`), so only one watcher runs at a time.

## Run as a background service (systemd user service)
Create `~/.config/systemd/user/phone-deal-watcher.service` (or copy the included `phone-deal-watcher.service`):
```ini
[Unit]
Description=Phone Deal Watcher
After=network-online.target

[Service]
Type=simple
WorkingDirectory=/home/mrrwhoo/projects/phone-deal-watcher
ExecStart=/home/mrrwhoo/projects/phone-deal-watcher/.venv/bin/python watcher.py
Restart=always
RestartSec=30

[Install]
WantedBy=default.target
```
Then:
```bash
systemctl --user daemon-reload
systemctl --user enable --now phone-deal-watcher
systemctl --user status phone-deal-watcher
journalctl --user -u phone-deal-watcher -f
```
> Note: for desktop notifications from a user service, the service needs access to your desktop session (usually fine on a logged-in desktop).

## Filter by listing age (how far back)
You can control how old a listing can be:

In `config.yaml`:
```yaml
watcher:
  max_age_days: 7   # only listings from the last 7 days (1 = 24h). Use null to disable.
  skip_if_age_unknown: false
```

Or override per run:
```bash
python watcher.py --once --max-age-days 1   # last 24 hours
python watcher.py --once --max-age-days 7   # last week
python watcher.py --max-age-days 30         # last month
```

Note: age is parsed from the listing's "Listed X ago" text when Facebook shows it.

## Notes / safety
- Facebook has no public Marketplace API; this uses browser automation and may break if Facebook changes the UI. Selectors are best-effort.
- Poll conservatively (5-10 min). Do not run many parallel searches aggressively.
- Use at your own risk; automation can risk account restrictions.
- v1 **only watches and alerts** — it does not message sellers automatically.

## Files
- `app.py` - packaged executable entry point (GUI by default, `--cli` for terminal)
- `build_executable.py` - PyInstaller build script for Linux/Windows
- `requirements-build.txt` - build-only dependencies
- `watcher.py` - core watcher + CLI
- `desktop_gui.py` - cross-platform desktop GUI (PySide6)
- `config.example.yaml` - example settings (copy to `config.yaml`)
- `config.yaml` - your local settings (not committed; contains secrets)
- `deals.db` - SQLite database of seen listings (created on first run)
- `watcher.log` - logs
- `.fb_profile/` - persistent browser profile (keeps Facebook login)
