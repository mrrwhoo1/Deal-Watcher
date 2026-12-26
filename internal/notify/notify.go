package notify

import (
	"context"
	"crypto/tls"
	"fmt"
	"log"
	"net"
	"net/smtp"
	"os/exec"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"dealwatcher/internal/config"
	"dealwatcher/internal/filter"
)

var (
	desktopFails         atomic.Int32
	desktopDisabledUntil atomic.Int64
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
	title := "Phone deal found"
	if l.IsHot {
		title = "HOT phone deal"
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
		// try notify-send first
		if err := runCmd(3*time.Second, "notify-send", "-a", "PhoneDealWatcher", "-u", urgency(l.IsHot), "-t", "15000", title, body); err == nil {
			return nil
		}
		// fallback gdbus
		if err := runCmd(3*time.Second, "gdbus", "call", "--session",
			"--dest", "org.freedesktop.Notifications",
			"--object-path", "/org/freedesktop/Notifications",
			"--method", "org.freedesktop.Notifications.Notify",
			"PhoneDealWatcher", "0", "phone", title, body, "[]", "{}", "15000"); err == nil {
			return nil
		}
		// kdialog
		if err := runCmd(4*time.Second, "kdialog", "--title", "PhoneDealWatcher", "--passivepopup", title+"\n"+body, "15"); err == nil {
			return nil
		}
		// sound fallback
		_ = exec.Command("paplay", "/usr/share/sounds/freedesktop/stereo/message-new-instant.oga").Start()
		return fmt.Errorf("all linux notification methods failed")
	case "windows":
		ps := fmt.Sprintf(`Add-Type -AssemblyName System.Windows.Forms; $n=New-Object System.Windows.Forms.NotifyIcon; $n.Icon=[System.Drawing.SystemIcons]::Information; $n.BalloonTipTitle='%s'; $n.BalloonTipText='%s'; $n.Visible=$true; $n.ShowBalloonTip(10000); Start-Sleep -Seconds 5; $n.Dispose()`,
			psQuote(title), psQuote(body))
		return runCmd(20*time.Second, "powershell", "-NoProfile", "-NonInteractive", "-Command", ps)
	default:
		return fmt.Errorf("unsupported OS for desktop notifications")
	}
}

func runCmd(timeout time.Duration, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Run()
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
	subject := "Deal"
	if l.IsHot {
		subject = "HOT DEAL"
	}
	subject = fmt.Sprintf("[%s] %s - %s", subject, l.Title, l.PriceText)
	msg := strings.Join([]string{
		fmt.Sprintf("Subject: %s", subject),
		fmt.Sprintf("From: %s", from),
		fmt.Sprintf("To: %s", to),
		"MIME-Version: 1.0",
		"Content-Type: text/plain; charset=UTF-8",
		"",
		fmt.Sprintf("Title: %s", l.Title),
		fmt.Sprintf("Price: %s", l.PriceText),
		fmt.Sprintf("Location: %s", empty(l.Location, "n/a")),
		fmt.Sprintf("Age: %s", empty(l.AgeText, "unknown")),
		fmt.Sprintf("Matched: %s", empty(l.MatchedModel, "n/a")),
		fmt.Sprintf("Why: %s", l.Reason),
		fmt.Sprintf("Link: %s", l.URL),
		fmt.Sprintf("Search: %s", l.SearchURL),
	}, "\r\n")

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
