package notify

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"dealwatcher/internal/filter"
)

func TestEmailIncludesDescription(t *testing.T) {
	l := &filter.Listing{
		Title: "iPhone 11", PriceText: "ZMW2,200", Location: "Lusaka",
		AgeText: "2 hours ago", MatchedModel: "iphone 11",
		Description: "No face iPhone 11 64gb battery health 76%",
		Reason:      "matched 'iphone 11'",
		URL:         "https://www.facebook.com/marketplace/item/123/",
	}
	msg := emailMessage("a@gmail.com", "b@gmail.com", l)
	if !strings.Contains(msg, "Description: No face iPhone 11 64gb battery health 76%") {
		t.Fatalf("email missing post description:\n%s", msg)
	}
	if !strings.Contains(msg, "Link: https://www.facebook.com/marketplace/item/123/") {
		t.Fatal("email missing listing link")
	}
}

func TestSignalParsing(t *testing.T) {
	line := ":1.42 -> /org/freedesktop/Notifications: org.freedesktop.Notifications.ActionInvoked(uint32 42, 'default')"
	m := actionInvokedRe.FindStringSubmatch(line)
	if m == nil || m[1] != "42" || m[2] != "default" {
		t.Fatalf("ActionInvoked parse failed: %v", m)
	}
	closed := "signal time=1 :1.42 -> /org/freedesktop/Notifications: org.freedesktop.Notifications.NotificationClosed(uint32 42, 1)"
	if cm := notificationClosedRe.FindStringSubmatch(closed); cm == nil || cm[1] != "42" {
		t.Fatalf("NotificationClosed parse failed: %v", cm)
	}
	if id := notifyIDRe.FindStringSubmatch("(uint32 42,)"); id == nil || id[1] != "42" {
		t.Fatalf("Notify ID parse failed: %v", id)
	}
}

func TestWindowsPowerShellArgsHidden(t *testing.T) {
	args := windowsPowerShellArgs(&filter.Listing{
		Title: "iPhone 12", PriceText: "ZMW 2,400",
		URL: "https://www.facebook.com/marketplace/item/123/",
	})
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-WindowStyle Hidden") {
		t.Fatalf("expected hidden window style in args: %s", joined)
	}
	if !strings.Contains(joined, "-NoProfile -NonInteractive") {
		t.Fatalf("expected non-interactive PowerShell args: %s", joined)
	}
	if !strings.Contains(joined, "Start-Process 'https://www.facebook.com/marketplace/item/123/'") {
		t.Fatalf("expected click-to-open URL in PowerShell script: %s", joined)
	}
}

func TestDesktopActionOpensListing(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("linux desktop notification test")
	}
	dir := t.TempDir()
	opened := filepath.Join(dir, "opened.txt")
	gdbus := filepath.Join(dir, "gdbus")
	xdgOpen := filepath.Join(dir, "xdg-open")
	script := `#!/bin/sh
case "$*" in
  *monitor*)
    sleep 0.2
    echo ":1.42 -> /org/freedesktop/Notifications: org.freedesktop.Notifications.ActionInvoked(uint32 42, 'default')"
    sleep 2
    ;;
  *call*)
    echo "(uint32 42,)"
    ;;
esac
`
	if err := os.WriteFile(gdbus, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(xdgOpen, []byte("#!/bin/sh\nprintf '%s' \"$1\" > '"+opened+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	l := &filter.Listing{URL: "https://www.facebook.com/marketplace/item/123/"}
	if err := Desktop(l); err != nil {
		t.Fatalf("Desktop failed: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		b, err := os.ReadFile(opened)
		if err == nil && strings.TrimSpace(string(b)) == l.URL {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("clicking notification did not open the listing URL")
}
