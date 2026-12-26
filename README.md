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

Native Fyne app with a dark theme and four pages:

- **Dashboard** — status, deal/alert counters, activity feed (deal alerts clickable), Start/Stop/Check now/Login
- **Deals** — recent matched deals with price, posted age, open-link icon and clickable Marketplace rows
- **Preferences** — price range, max listing age (today / 3 / 7 / 14 / 30 days / any), include listings with no posted date, include/exclude keywords
- **Settings** — scan interval, headless browser, desktop notifications, dark/light mode, Facebook login, reset scanned deals, config/data folder shortcuts
- **About** — version, developer, and GitHub links

## CLI flags

```bash
./DealWatcher-linux.upx            # native GUI (default)
./DealWatcher-linux.upx --cli      # 24/7 watcher loop, no GUI
./DealWatcher-linux.upx --once     # one scan and exit
./DealWatcher-linux.upx --login    # visible browser for Facebook login, then one scan
./DealWatcher-linux.upx --test-alert
./DealWatcher-linux.upx --help
```

## Alerts and config

`config.yaml` lives in the app data directory and is gitignored (it may contain your Gmail App Password). Defaults use neutral placeholders (`yourgmail@gmail.com`); fill in your own SMTP settings to enable email alerts. Gmail requires an App Password, not your account password.

Desktop notifications are attempted on Linux (`notify-send`, `gdbus`, `kdialog`) and Windows (PowerShell toast); after repeated failures they temporarily pause so email alerts keep flowing. Email and notification calls are time-bounded.

Useful `watcher` settings: `interval_minutes`, `max_age_days`, `skip_if_age_unknown`, `headless`, `profile_dir`.

## Build from source

Requires Go 1.24+ and cgo.

Linux:
```bash
sudo apt-get install gcc pkg-config libgl1-mesa-dev xorg-dev libxkbcommon-dev
go build -ldflags="-s -w" -o dist-go/DealWatcher-linux ./cmd/dealwatcher
```

Windows (cross-compile from Linux):
```bash
sudo apt-get install gcc-mingw-w64-x86-64
CGO_ENABLED=1 GOOS=windows GOARCH=amd64 CC=x86_64-w64-mingw32-gcc \
  go build -ldflags="-s -w -H=windowsgui" -o dist-go/DealWatcher-windows.exe ./cmd/dealwatcher
```

Optional compression to get under 20 MB (UPX 4.2.4):
```bash
upx --best -o dist-go/DealWatcher-linux.upx dist-go/DealWatcher-linux
upx --best -o dist-go/DealWatcher-windows.upx.exe dist-go/DealWatcher-windows.exe
```

GitHub Actions (`.github/workflows/build.yml`) builds and compresses both executables on new `v*` tags or manual dispatch.
