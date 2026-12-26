package main

import (
	"flag"
	"fmt"
	"os"

	"dealwatcher/internal/app"
	"dealwatcher/internal/gui"
	"dealwatcher/internal/update"
)

func main() {
	version := flag.Bool("version", false, "Print version and exit")
	runOnce := flag.Bool("once", false, "Run one scan and exit")
	testAlert := flag.Bool("test-alert", false, "Send a test alert and exit")
	loginFlag := flag.Bool("login", false, "Open a visible browser for Facebook login, then scan once")
	headless := flag.Bool("headless", false, "Run in CLI mode without GUI")
	cli := flag.Bool("cli", false, "Run in CLI loop mode without GUI")
	flag.Parse()

	if *version {
		fmt.Println("Deal Watcher", update.CurrentVersion)
		return
	}

	cfg, cfgPath, err := app.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "Failed to load config:", err)
		os.Exit(1)
	}
	logFile, err := app.SetupLogging(cfg)
	if err == nil && logFile != nil {
		defer logFile.Close()
	}

	if *testAlert {
		app.TestAlert(cfg)
		return
	}

	st, err := app.OpenStore(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, "Failed to open DB:", err)
		os.Exit(1)
	}
	defer st.Close()

	switch {
	case *loginFlag:
		if err := app.Login(cfg); err != nil {
			fmt.Fprintln(os.Stderr, "Login failed:", err)
			os.Exit(1)
		}
		if err := app.RunOnce(cfg, st); err != nil {
			fmt.Fprintln(os.Stderr, "Run failed:", err)
			os.Exit(1)
		}
	case *runOnce:
		if err := app.RunOnce(cfg, st); err != nil {
			fmt.Fprintln(os.Stderr, "Run failed:", err)
			os.Exit(1)
		}
	case *headless || *cli:
		if err := app.RunLoop(cfg, st); err != nil {
			fmt.Fprintln(os.Stderr, "Watcher failed:", err)
			os.Exit(1)
		}
	default:
		gui.Run(cfg, cfgPath, st)
	}
}
