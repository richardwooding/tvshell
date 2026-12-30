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
	"github.com/richardwooding/tvshell/internal/webui"
)

var version = "dev"

func main() {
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
