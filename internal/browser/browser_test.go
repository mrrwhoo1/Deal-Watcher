package browser

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestEnsureBrowserNotifiesBeforeDownload(t *testing.T) {
	t.Setenv("PATH", "")
	if runtime.GOOS == "windows" {
		t.Setenv("ProgramFiles", t.TempDir())
		t.Setenv("ProgramFiles(x86)", t.TempDir())
		t.Setenv("LOCALAPPDATA", t.TempDir())
	}
	dataDir := t.TempDir()
	notified, downloaded := 0, 0
	fakeDownload := func(dir string) error {
		downloaded++
		rel := "chrome-linux/chrome"
		if runtime.GOOS == "windows" {
			rel = "chrome-win/chrome.exe"
		}
		p := filepath.Join(dir, "chromium", rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		return os.WriteFile(p, nil, 0o755)
	}
	got, err := ensureBrowser(dataDir, fakeDownload, func() { notified++ }, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got == "" {
		t.Fatal("expected downloaded browser path")
	}
	if notified != 1 || downloaded != 1 {
		t.Fatalf("notified=%d downloaded=%d, want 1 and 1", notified, downloaded)
	}

	// Second call uses the downloaded Chromium without notifying again.
	got2, err := ensureBrowser(dataDir, fakeDownload, func() { notified++ })
	if err != nil {
		t.Fatal(err)
	}
	if got2 != got || notified != 1 || downloaded != 1 {
		t.Fatalf("second call changed state: path=%q notified=%d downloaded=%d", got2, notified, downloaded)
	}
}
