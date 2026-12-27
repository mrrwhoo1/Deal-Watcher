# Phone Deal Watcher

Native Linux/Windows desktop app that watches Facebook Marketplace in **Lusaka, Zambia** for phone deals and alerts you 24/7.

Targets Google Pixel 5–7 Pro, iPhone XR–12, Samsung S20–S22, Infinix, and Itel in **ZMW 500–3500**, excluding iCloud/activation lock, FRP, for-parts, bad-ESN, and similar listings.

## Downloads

Download the UPX-compressed executables from GitHub Releases or build locally into `dist-go/`:

| File | Size limit | Notes |
|---|---|---|
| `DealWatcher-linux.upx` | < 20 MB | Linux x86_64 (glibc 2.35+, Ubuntu 22.04 compatible) |
| `DealWatcher-windows.upx.exe` | < 20 MB | Windows x86_64 |

Uncompressed builds (`DealWatcher-linux`, `DealWatcher-windows.exe`) are also produced locally if you prefer avoiding UPX.

## First-time setup

1. Run the executable. On first launch it creates a neutral `config.yaml` in the app data directory:
   - Linux: `~/.local/share/phone-deal-watcher/`
   - Windows: `%LOCALAPPDATA%\PhoneDealWatcher\`
2. Log in to Facebook once so Marketplace search works:
   - In the GUI, open **Settings → Facebook login** (or **Facebook Login** button), sign in in the visible browser window, then close that browser window.
   - Or from terminal: `./DealWatcher-linux.upx --login`
3. Click **Start watcher** in the GUI (or run `--cli` for 24/7 headless mode).

The app uses your installed Chrome/Chromium/Edge/Brave via CDP. If no system browser is found, it downloads Chromium once into the app data directory.

## GUI

Native Fyne app with light/dark/system themes and six pages:

- **Dashboard** — status, deal/alert counters, activity feed (deal alerts clickable), Start/Stop/Check now/Login
- **Deals** — recent matched deals with price, posted age, open-link icon and clickable Marketplace rows
- **Preferences** — price range, max listing age (today / 3 / 7 / 14 / 30 days / any), include listings with no posted date, include/exclude keywords
- **Settings** — scan interval, headless browser, desktop notifications, theme mode/color, font family (Noto Sans, Modern Sans, Compact, Classic Serif, Monospace), font size (Small to Extra Large), location, Facebook login, reset scanned deals, config/data folder shortcuts
- **About** — version, developer, GitHub links, and "Check for updates"

## Updates

On startup (and via **About → Check for updates**) the app queries the official GitHub Releases API for a newer version. Results are cached for 6 hours in the app data directory, and the **Download** button always opens the official `mrrwhoo1/Deal-Watcher` releases page. No personal data is sent; check failures never block the watcher.

## CLI flags

```bash
./DealWatcher-linux.upx            # native GUI (default)
./DealWatcher-linux.upx --cli      # 24/7 watcher loop, no GUI
./DealWatcher-linux.upx --once     # one scan and exit
./DealWatcher-linux.upx --login    # visible browser for Facebook login, then one scan
./DealWatcher-linux.upx --test-alert
./DealWatcher-linux.upx --version
./DealWatcher-linux.upx --help
```

## Alerts and config

`config.yaml` lives in the app data directory and is gitignored (it may contain your Gmail App Password). Defaults use neutral placeholders (`yourgmail@gmail.com`); fill in your own SMTP settings to enable email alerts. Gmail requires an App Password, not your account password.

Desktop notifications are attempted on Linux (`notify-send`, `gdbus`, `kdialog`) and Windows (PowerShell toast); after repeated failures they temporarily pause so email alerts keep flowing. Email and notification calls are time-bounded.

Useful `watcher` settings: `interval_minutes`, `max_age_days`, `skip_if_age_unknown`, `headless`, `profile_dir`.

## Build from source

Requires Go 1.24+ and cgo. One command from the repo root:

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
  `curl -L -s https://github.com/upx/upx/releases/download/v4.2.4/upx-4.2.4-amd64_linux.tar.xz | tar -xJ`
  then `sudo cp upx-4.2.4-amd64_linux/upx /usr/local/bin/`

To install the rebuilt Linux executable for launching from your file manager:
```bash
cp dist-go/DealWatcher-linux.upx ~/.local/bin/dealwatcher && chmod +x ~/.local/bin/dealwatcher
```

GitHub Actions (`.github/workflows/build.yml`) builds and compresses both executables on new `v*` tags or manual dispatch.
