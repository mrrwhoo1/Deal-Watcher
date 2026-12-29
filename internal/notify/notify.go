package notify

import (
	"bufio"
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"net/smtp"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"dealwatcher/internal/config"
	"dealwatcher/internal/filter"
)

var (
	desktopFails         atomic.Int32
	desktopDisabledUntil atomic.Int64
	notificationLinks    sync.Map // uint32 notification ID -> listing URL
	listenOnce           sync.Once
	actionInvokedRe      = regexp.MustCompile(`ActionInvoked\(uint32\s+(\d+),\s*'([^']*)'\)`)
	notificationClosedRe = regexp.MustCompile(`NotificationClosed\(uint32\s+(\d+),`)
	notifyIDRe           = regexp.MustCompile(`\(uint32\s+(\d+),`)
)

func Alert(cfg *config.Config, l *filter.Listing) bool {
	did := false
	if cfg.Alerts.Desktop && time.Now().Unix() >= desktopDisabledUntil.Load() {
		if err := Desktop(l); err != nil {
			log.Printf("desktop notification failed: %v", err)
			if desktopFails.Add(1) >= 3 {
				desktopDisabledUntil.Store(time.Now().Add(5 * time.Minute).Unix())
				desktopFails.Store(0)
				log.Printf("skipping desktop notifications for 5 minutes")
			}
		} else {
			desktopFails.Store(0)
			did = true
		}
	}
	if cfg.Alerts.Email.Enabled {
		if err := Email(cfg, l); err != nil {
			log.Printf("email alert failed: %v", err)
		} else {
			did = true
		}
	}
	return did
}

func Desktop(l *filter.Listing) error {
	title := "Deal found"
	if l.IsHot {
		title = "HOT deal"
	}
	body := l.Title + "\n" + l.PriceText
	if l.Location != "" {
		body += " - " + l.Location
	}
	if l.AgeText != "" {
		body += "\n" + l.AgeText
	}
	body += "\n" + l.URL

	switch runtime.GOOS {
	case "linux":
		listenOnce.Do(startActionListener)
		// gdbus Notify with a "default" action lets clicking the popup open the listing.
		out, err := runCmdOutput(4*time.Second, "gdbus", "call", "--session",
			"--dest", "org.freedesktop.Notifications",
			"--object-path", "/org/freedesktop/Notifications",
			"--method", "org.freedesktop.Notifications.Notify",
			"DealWatcher", "0", "phone", title, body, "['default', 'Open listing']", "{}", "15000")
		if err == nil {
			if m := notifyIDRe.FindStringSubmatch(out); m != nil {
				notificationLinks.Store(m[1], l.URL)
			}
			return nil
		}
		// notify-send supports actions with -A and waits with -w, printing the chosen action.
		started := make(chan error, 1)
		go func() {
			out, err := runCmdOutput(35*time.Second, "notify-send",
				"-a", "DealWatcher", "-u", urgency(l.IsHot), "-t", "15000",
				"-A", "default=Open listing", "-w", title, body)
			if err == nil && strings.Contains(out, "default") {
				openURL(l.URL)
			}
			started <- err
		}()
		select {
		case <-started:
			// notify-send exited quickly; try the remaining fallbacks below.
		case <-time.After(400 * time.Millisecond):
			return nil // still displayed, click handled by the goroutine
		}
		// kdialog
		if err := runCmd(4*time.Second, "kdialog", "--title", "DealWatcher", "--passivepopup", title+"\n"+body, "15"); err == nil {
			return nil
		}
		// sound fallback
		if cmd := exec.Command("paplay", "/usr/share/sounds/freedesktop/stereo/message-new-instant.oga"); cmd.Start() == nil {
			go func() { _ = cmd.Wait() }()
		}
		return fmt.Errorf("all linux notification methods failed")
	case "windows":
		return runCmd(25*time.Second, "powershell", windowsPowerShellArgs(l)...)
	default:
		return fmt.Errorf("unsupported OS for desktop notifications")
	}
}

// startActionListener watches Freedesktop ActionInvoked signals so clicking a
// notification opens the matching Facebook Marketplace listing in the default browser.
func startActionListener() {
	go func() {
		for {
			ctx, cancel := context.WithCancel(context.Background())
			cmd := exec.CommandContext(ctx, "gdbus", "monitor", "--session", "--dest", "org.freedesktop.Notifications")
			out, err := cmd.StdoutPipe()
			if err != nil {
				cancel()
				return
			}
			if err := cmd.Start(); err != nil {
				cancel()
				return
			}
			scanner := bufio.NewScanner(out)
			for scanner.Scan() {
				line := scanner.Text()
				if m := actionInvokedRe.FindStringSubmatch(line); m != nil && (m[2] == "default" || m[2] == "0") {
					if u, ok := notificationLinks.LoadAndDelete(m[1]); ok {
						openURL(u.(string))
					}
				} else if m := notificationClosedRe.FindStringSubmatch(line); m != nil {
					notificationLinks.Delete(m[1])
				}
			}
			_ = cmd.Wait()
			cancel()
			time.Sleep(5 * time.Second)
		}
	}()
}

func openURL(raw string) {
	if raw == "" {
		return
	}
	var name string
	var args []string
	switch runtime.GOOS {
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", raw}
	case "darwin":
		name, args = "open", []string{raw}
	default:
		name, args = "xdg-open", []string{raw}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = exec.CommandContext(ctx, name, args...).Run()
}

// windowsPowerShellArgs builds a hidden PowerShell balloon-toast command.
// -WindowStyle Hidden plus CREATE_NO_WINDOW (in newHiddenCmd) prevents a
// console window from flashing when an alert is sent.
func windowsPowerShellArgs(l *filter.Listing) []string {
	title := "Deal found"
	if l.IsHot {
		title = "HOT deal"
	}
	body := l.Title + "\n" + l.PriceText
	if l.Location != "" {
		body += " - " + l.Location
	}
	if l.AgeText != "" {
		body += "\n" + l.AgeText
	}
	body += "\n" + l.URL
	ps := fmt.Sprintf(`Add-Type -AssemblyName System.Windows.Forms; $n=New-Object System.Windows.Forms.NotifyIcon; $n.Icon=[System.Drawing.SystemIcons]::Information; $n.BalloonTipTitle='%s'; $n.BalloonTipText='%s'; $n.add_BalloonTipClicked({ Start-Process '%s' }); $n.Visible=$true; $n.ShowBalloonTip(10000); Start-Sleep -Seconds 10; $n.Dispose()`,
		psQuote(title), psQuote(body), psQuote(l.URL))
	return []string{"-NoProfile", "-NonInteractive", "-WindowStyle", "Hidden", "-Command", ps}
}

func runCmd(timeout time.Duration, name string, args ...string) error {
	_, err := runCmdOutput(timeout, name, args...)
	return err
}

func runCmdOutput(timeout time.Duration, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	out, err := newHiddenCmd(ctx, name, args...).Output()
	return string(out), err
}

func urgency(hot bool) string {
	if hot {
		return "critical"
	}
	return "normal"
}

func psQuote(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "'", "''"), "\n", " ")
}

func emailMessage(from, to string, l *filter.Listing) string {
	subject := "Deal"
	if l.IsHot {
		subject = "HOT DEAL"
	}
	subject = fmt.Sprintf("[%s] %s - %s", subject, l.Title, l.PriceText)
	lines := []string{
		fmt.Sprintf("Title: %s", l.Title),
		fmt.Sprintf("Price: %s", l.PriceText),
		fmt.Sprintf("Location: %s", empty(l.Location, "n/a")),
		fmt.Sprintf("Age: %s", empty(l.AgeText, "unknown")),
	}
	if d := strings.TrimSpace(l.Description); d != "" {
		lines = append(lines, fmt.Sprintf("Description: %s", d))
	}
	lines = append(lines,
		fmt.Sprintf("Matched: %s", empty(l.MatchedModel, "n/a")),
		fmt.Sprintf("Why: %s", l.Reason),
		fmt.Sprintf("Link: %s", l.URL),
		fmt.Sprintf("Search: %s", l.SearchURL),
	)
	return strings.Join(append([]string{
		fmt.Sprintf("Subject: %s", subject),
		fmt.Sprintf("From: %s", from),
		fmt.Sprintf("To: %s", to),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
	}, lines...), "\r\n")
}

func Email(cfg *config.Config, l *filter.Listing) error {
	e := cfg.Alerts.Email
	if e.SMTPHost == "" || e.SMTPUser == "" || e.SMTPPassword == "" {
		return fmt.Errorf("email enabled but SMTP settings are incomplete")
	}
	from := e.FromAddr
	if from == "" {
		from = e.SMTPUser
	}
	to := e.ToAddr
	if to == "" {
		to = e.SMTPUser
	}
	msg := emailMessage(from, to, l)

	addr := net.JoinHostPort(e.SMTPHost, fmt.Sprint(e.SMTPPort))
	auth := smtp.PlainAuth("", e.SMTPUser, e.SMTPPassword, e.SMTPHost)

	var conn net.Conn
	var err error
	if e.SMTPPort == 465 {
		conn, err = tls.DialWithDialer(&net.Dialer{Timeout: 10 * time.Second}, "tcp", addr,
			&tls.Config{ServerName: e.SMTPHost, MinVersion: tls.VersionTLS12})
	} else {
		conn, err = net.DialTimeout("tcp", addr, 10*time.Second)
	}
	if err != nil {
		return err
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		return err
	}

	client, err := smtp.NewClient(conn, e.SMTPHost)
	if err != nil {
		return err
	}
	defer client.Close()
	if e.SMTPPort != 465 {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(&tls.Config{ServerName: e.SMTPHost, MinVersion: tls.VersionTLS12}); err != nil {
				return err
			}
		}
	}
	if err := client.Auth(auth); err != nil {
		return err
	}
	if err := client.Mail(from); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(msg)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func empty(v, fallback string) string {
	if strings.TrimSpace(v) == "" {
		return fallback
	}
	return v
}
