// Command tvshelld is the tvshell daemon: it runs the TV home screen,
// routes remote/gamepad/keyboard input, and serves the admin editor.
package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/richardwooding/tvshell/internal/daemon"
	"github.com/richardwooding/tvshell/internal/splash"
	"github.com/richardwooding/tvshell/internal/update"
	"github.com/richardwooding/tvshell/internal/webui"
)

var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "apply-update" {
		os.Exit(applyUpdate(os.Args[2:]))
	}
	var (
		configPath = flag.String("config", "/etc/tvshell/config.yaml", "config file")
		dev        = flag.Bool("dev", false, "development mode: launch a desktop Chromium, no CEC, no pairing")
		listen     = flag.String("listen", "", "override listen address")
		stateDir   = flag.String("state", "", "override state directory")
		verbose    = flag.Bool("v", false, "debug logging")
		showVer    = flag.Bool("version", false, "print version and exit")
		showSplash = flag.String("splash", "", "show the start-up screen in the current Wayland compositor until the daemon at this URL reports the home screen ready (used by the kiosk)")
	)
	flag.Parse()
	if *showVer {
		fmt.Println(version)
		return
	}
	if *showSplash != "" {
		if err := splash.Run(context.Background(), strings.TrimRight(*showSplash, "/")+"/api/info", time.Minute); err != nil {
			fmt.Fprintln(os.Stderr, "splash:", err)
			os.Exit(1)
		}
		return
	}

	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))

	cfg := daemon.Defaults()
	if *dev {
		cfg = daemon.DevDefaults()
	}
	if !*dev || *configPath != "/etc/tvshell/config.yaml" {
		if err := cfg.LoadFile(*configPath); err != nil {
			log.Error("config", "err", err)
			os.Exit(2)
		}
	}
	if *listen != "" {
		cfg.Listen = *listen
	}
	if *stateDir != "" {
		cfg.StateDir = *stateDir
	}
	if err := cfg.Validate(); err != nil {
		log.Error("config", "err", err)
		os.Exit(2)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Info("tvshelld starting", "version", version, "dev", *dev)
	if err := daemon.New(cfg, version, log).Run(ctx, webui.FS()); err != nil {
		log.Error("tvshelld failed", "err", err)
		os.Exit(1)
	}
}

// applyUpdate is run as root by tvshell-update.service when tvshelld asks
// for an update: it installs the requested version (see package update).
func applyUpdate(args []string) int {
	fs := flag.NewFlagSet("apply-update", flag.ExitOnError)
	configPath := fs.String("config", "/etc/tvshell/config.yaml", "config file")
	arch := fs.String("arch", "", "Debian architecture (default: dpkg --print-architecture)")
	// For testing an install and a rollback on a device; only root runs this.
	downloadBase := fs.String("download-base", "", "download releases from here instead of GitHub (testing)")
	healthTimeout := fs.Duration("health-timeout", 0, "how long the new version gets to bring the home screen back (testing)")
	_ = fs.Parse(args)
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	cfg := daemon.Defaults()
	if err := cfg.LoadFile(*configPath); err != nil {
		log.Error("config", "err", err)
		return 2
	}
	a := update.NewApplier(cfg.StateDir, "http://"+loopback(cfg.Listen)+"/api/info", log)
	a.Arch = *arch
	if *downloadBase != "" {
		a.DownloadBase = strings.TrimRight(*downloadBase, "/")
	}
	if *healthTimeout > 0 {
		a.HealthTimeout = *healthTimeout
	}
	if a.Arch == "" {
		out, err := a.Run(context.Background(), "dpkg", "--print-architecture")
		if err != nil {
			log.Error("dpkg --print-architecture", "err", err)
			return 1
		}
		a.Arch = strings.TrimSpace(string(out))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := a.Apply(ctx); err != nil {
		log.Error("update not applied", "err", err)
		return 1
	}
	return 0
}

// loopback turns a listen address (":80", "0.0.0.0:80") into one to dial.
func loopback(listen string) string {
	host, port, ok := strings.Cut(listen, ":")
	if !ok {
		return "127.0.0.1:80"
	}
	if host == "" || host == "0.0.0.0" || host == "::" || host == "[::]" {
		host = "127.0.0.1"
	}
	return host + ":" + port
}
