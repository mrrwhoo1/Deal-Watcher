package browser

import (
	"archive/zip"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/chromedp/chromedp"
)

// DetectOrEnsure finds an installed Chrome/Chromium/Edge/Brave, or falls back
// to a previously downloaded Chromium. If none is present it notifies onMissing
// (so the GUI can tell the user before the one-time download starts) and then
// downloads a portable Chromium.
func DetectOrEnsure(dataDir string, onMissing ...func()) (string, error) {
	return ensureBrowser(dataDir, downloadChromium, onMissing...)
}

func ensureBrowser(dataDir string, download func(string) error, onMissing ...func()) (string, error) {
	if p := detect(); p != "" {
		return p, nil
	}
	// try previously downloaded chromium
	if p := downloadedChromium(dataDir); p != "" {
		return p, nil
	}
	for _, fn := range onMissing {
		if fn != nil {
			fn()
		}
	}
	log.Printf("No supported browser (Chrome, Chromium, Edge, Brave) found. Downloading Chromium (one-time)...")
	if err := download(dataDir); err != nil {
		return "", fmt.Errorf("no browser found and chromium download failed: %w", err)
	}
	p := downloadedChromium(dataDir)
	if p == "" {
		return "", fmt.Errorf("chromium downloaded but executable not found")
	}
	return p, nil
}

func detect() string {
	candidates := []string{}
	switch runtime.GOOS {
	case "windows":
		pf := os.Getenv("ProgramFiles")
		pfx86 := os.Getenv("ProgramFiles(x86)")
		local := os.Getenv("LOCALAPPDATA")
		candidates = append(candidates,
			filepath.Join(pf, "Google/Chrome/Application/chrome.exe"),
			filepath.Join(pfx86, "Google/Chrome/Application/chrome.exe"),
			filepath.Join(local, "Google/Chrome/Application/chrome.exe"),
			filepath.Join(pf, "Microsoft/Edge/Application/msedge.exe"),
			filepath.Join(pfx86, "Microsoft/Edge/Application/msedge.exe"),
			filepath.Join(pf, "BraveSoftware/Brave-Browser/Application/brave.exe"),
			filepath.Join(local, "BraveSoftware/Brave-Browser/Application/brave.exe"),
		)
		// PATH lookups
		for _, name := range []string{"chrome.exe", "msedge.exe", "brave.exe", "chromium.exe"} {
			if p, err := exec.LookPath(name); err == nil {
				candidates = append(candidates, p)
			}
		}
	default:
		for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium-browser", "chromium", "brave-browser", "microsoft-edge", "microsoft-edge-stable"} {
			if p, err := exec.LookPath(name); err == nil {
				candidates = append(candidates, p)
			}
		}
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func downloadedChromium(dataDir string) string {
	root := filepath.Join(dataDir, "chromium")
	if runtime.GOOS == "windows" {
		p := filepath.Join(root, "chrome-win", "chrome.exe")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	} else {
		p := filepath.Join(root, "chrome-linux", "chrome")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

// downloadChromium downloads a stable Chromium snapshot for the current platform.
// Uses Playwright-known mirror URLs by revision as a pragmatic fallback-free source.
func downloadChromium(dataDir string) error {
	rev := "1169" // playwright chromium revision (stable enough); used only as fallback browser download
	platform := "linux"
	if runtime.GOOS == "windows" {
		platform = "win64"
	}
	url := fmt.Sprintf("https://playwright.azureedge.net/builds/chromium/%s/chromium-%s.zip", rev, platform)
	// fallback mirror
	alt := fmt.Sprintf("https://storage.googleapis.com/chromium-browser-snapshots/%s/%s/chrome-%s.zip", snapshotPlatform(platform), snapshotRevision(platform), snapshotArchive(platform))
	_ = alt
	if err := downloadAndUnzip(url, filepath.Join(dataDir, "chromium")); err != nil {
		log.Printf("primary chromium download failed (%v), trying alternate...", err)
		return downloadAndUnzip(alt, filepath.Join(dataDir, "chromium"))
	}
	// Playwright zip extracts to chrome-linux/chrome-win naming; normalize not needed.
	// Make executable on linux
	if runtime.GOOS != "windows" {
		p := filepath.Join(dataDir, "chromium", "chrome-linux", "chrome")
		_ = os.Chmod(p, 0o755)
	}
	return nil
}

func snapshotPlatform(p string) string {
	if p == "win64" {
		return "Win_x64"
	}
	return "Linux_x64"
}
func snapshotRevision(p string) string {
	// Known stable-ish snapshot; fallback only.
	if p == "win64" {
		return "1200000"
	}
	return "1200000"
}
func snapshotArchive(p string) string {
	if p == "win64" {
		return "win"
	}
	return "linux"
}

func downloadAndUnzip(url, dest string) error {
	if err := os.MkdirAll(dest, 0o755); err != nil {
		return err
	}
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("download status %s", resp.Status)
	}
	tmp := filepath.Join(dest, "chromium.zip")
	f, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(f, resp.Body); err != nil {
		f.Close()
		return err
	}
	f.Close()
	defer os.Remove(tmp)
	zr, err := zip.OpenReader(tmp)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, zf := range zr.File {
		name := filepath.Clean(zf.Name)
		// skip leading folder differences by extracting as-is under dest
		outPath := filepath.Join(dest, name)
		if !strings.HasPrefix(outPath, filepath.Clean(dest)+string(os.PathSeparator)) && outPath != filepath.Clean(dest) {
			continue
		}
		if zf.FileInfo().IsDir() {
			if err := os.MkdirAll(outPath, 0o755); err != nil {
				return err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			return err
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		out, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, zf.Mode())
		if err != nil {
			rc.Close()
			return err
		}
		_, err = io.Copy(out, rc)
		out.Close()
		rc.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func NewContext(browserPath, profileDir string, headless bool) (context.Context, context.CancelFunc, error) {
	if err := os.MkdirAll(profileDir, 0o755); err != nil {
		return nil, nil, err
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:],
		chromedp.ExecPath(browserPath),
		chromedp.UserDataDir(profileDir),
		chromedp.Flag("headless", headless),
		chromedp.Flag("disable-blink-features", "AutomationControlled"),
		chromedp.Flag("no-first-run", true),
		chromedp.Flag("no-default-browser-check", true),
		chromedp.WindowSize(1366, 900),
	)
	allocCtx, allocCancel := chromedp.NewExecAllocator(context.Background(), opts...)
	ctx, ctxCancel := chromedp.NewContext(allocCtx)
	// Warm up on the root context. A derived timeout context here would be
	// cancelled on return, which shuts down the browser's CDP connection.
	if err := chromedp.Run(ctx, chromedp.Navigate("about:blank")); err != nil {
		ctxCancel()
		allocCancel()
		return nil, nil, err
	}
	cancel := func() {
		ctxCancel()
		allocCancel()
	}
	return ctx, cancel, nil
}

// Login opens a visible browser window with the persistent profile so the user
// can sign in to Facebook. It returns when the user closes the browser window
// or when the timeout expires.
func Login(browserPath, profileDir string, timeout time.Duration) error {
	ctx, cancel, err := NewContext(browserPath, profileDir, false)
	if err != nil {
		return err
	}
	defer cancel()
	if err := chromedp.Run(ctx, chromedp.Navigate("https://www.facebook.com/marketplace/")); err != nil {
		return err
	}
	log.Printf("Login mode: log in to Facebook in the browser window, then close it (waiting up to %s)...", timeout.Round(time.Minute))
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		<-ticker.C
		var title string
		if err := chromedp.Run(ctx, chromedp.Title(&title)); err != nil {
			log.Printf("Browser window closed; login session saved")
			return nil
		}
	}
	log.Printf("Login wait timed out; saving profile anyway")
	return nil
}
