package daemon

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/richardwooding/cec"

	"github.com/richardwooding/tvshell/internal/actions"
	"github.com/richardwooding/tvshell/internal/apps"
	"github.com/richardwooding/tvshell/internal/bluetooth"
	"github.com/richardwooding/tvshell/internal/input/cecmap"
	"github.com/richardwooding/tvshell/internal/input/gamepad"
	"github.com/richardwooding/tvshell/internal/input/uinput"
	"github.com/richardwooding/tvshell/internal/keys"
	"github.com/richardwooding/tvshell/internal/layout"
	"github.com/richardwooding/tvshell/internal/server"
	"github.com/richardwooding/tvshell/internal/update"
	"github.com/richardwooding/tvshell/internal/wallpaper"
	"github.com/richardwooding/tvshell/internal/widgets"
)

// Daemon is a running tvshelld.
type Daemon struct {
	cfg     Config
	log     *slog.Logger
	version string
	started time.Time

	router *actions.Router

	// Buttons held from the admin, released automatically if the browser
	// never sends the release (closed tab, lost Wi-Fi).
	heldMu  sync.Mutex
	held    map[actions.Action]*time.Timer
	browser *apps.Browser
	catalog *apps.Catalog
	hub     *server.Hub
	sink    keys.Sink
	cecDev  atomic.Pointer[cec.Device]
	cecAd   atomic.Pointer[cec.Adapter]

	triggers  chan actions.Trigger
	readyOnce sync.Once
	ready     atomic.Bool

	// For automatic updates: when the last input arrived (Unix ns) and
	// whether the TV said it went to standby.
	lastInput atomic.Int64
	tvStandby atomic.Bool
}

// New prepares a daemon.
func New(cfg Config, version string, log *slog.Logger) *Daemon {
	d := &Daemon{cfg: cfg, log: log, version: version, started: time.Now(), triggers: make(chan actions.Trigger, 64)}
	d.router = actions.NewRouter(actions.DefaultRouterConfig(), func(t actions.Trigger) {
		// Called with the router's lock held: hand off, never block.
		select {
		case d.triggers <- t:
		default:
			d.log.Warn("input: trigger dropped", "action", t.Action)
		}
	})
	return d
}

// Run serves until ctx ends.
func (d *Daemon) Run(ctx context.Context, assets fs.FS) error {
	cfg := d.cfg
	if err := os.MkdirAll(cfg.StateDir, 0o755); err != nil {
		return err
	}
	state := func(p string) string { return filepath.Join(cfg.StateDir, p) }

	store, err := layout.Open(state("layout.json"))
	if err != nil {
		return err
	}
	d.catalog, err = apps.Load(state("apps.yaml"))
	if err != nil {
		return err
	}
	if err := d.catalog.UseShownFile(state("apps-shown.json")); err != nil {
		// Show every app rather than leave the TV without a home screen.
		d.log.Warn("app show/hide choices not loaded", "err", err)
	}
	reg, err := widgets.OpenRegistry(state("widgets"))
	if err != nil {
		return err
	}
	reg.Token = cfg.GitHubToken
	if cfg.GitHubAPI != "" {
		reg.APIBase = strings.TrimRight(cfg.GitHubAPI, "/")
	}
	walls, err := wallpaper.Open(state("wallpapers"), "/media/wallpapers")
	if err != nil {
		return err
	}
	pairing, err := server.NewPairing(state("sessions.json"))
	if err != nil {
		return err
	}
	d.hub = server.NewHub(d.log)

	ln, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return err
	}
	shellURL := "http://" + loopbackURLHost(ln.Addr()) + "/shell/"

	signer, err := widgets.LoadSigner(state("widget-key"))
	if err != nil {
		d.log.Warn("widget key not kept; widgets need a reload after a restart", "err", err)
		signer = widgets.NewSigner()
	}
	updater := update.NewUpdater(update.Options{
		Current: d.version, StateDir: d.cfg.StateDir, APIBase: d.cfg.GitHubAPI, Token: d.cfg.GitHubToken, Log: d.log,
	})
	if d.cfg.Updates.Check {
		go updater.Run(ctx, d.quietForUpdate)
	}
	var bt server.Bluetooth
	if m, err := bluetooth.Open(d.log); err != nil {
		d.log.Info("bluetooth unavailable", "err", err)
	} else {
		defer func() { _ = m.Close() }()
		bt = m
	}
	srv := server.New(server.Options{
		Layout: store, Apps: d.catalog, Widgets: reg, Signer: signer, Wallpapers: walls,
		Controller: d, Hub: d.hub, Pairing: pairing, Assets: assets, Bluetooth: bt, Updates: updater,
		RequirePairing: cfg.Admin.RequirePairing, Hostnames: cfg.Admin.Hostnames, ScreenView: cfg.Admin.ScreenView,
		Version: d.version, Log: d.log, OnReady: d.onShellReady,
	})
	httpSrv := &http.Server{Handler: srv.Handler(), ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 4)

	// Browser and key sink: set up before anything can call into them.
	d.browser = apps.NewBrowser(apps.BrowserOptions{
		Mode: cfg.Browser.Mode, ShellURL: shellURL, DebugURL: cfg.Browser.DebugURL,
		ExecPath: cfg.Browser.ExecPath, UserDataDir: state("chromium"), Kiosk: cfg.Browser.Kiosk,
		MaxBackgroundApps: cfg.Browser.MaxBackgroundApps, Log: d.log,
	})
	d.browser.OnForegroundChange(func(fg string) { d.hub.Broadcast("foreground", fg) })
	d.sink = d.browser
	if cfg.Input.KeySink == "uinput" {
		kb, err := uinput.Open()
		if err != nil {
			d.log.Warn("uinput unavailable; falling back to DevTools key injection", "err", err)
		} else {
			defer func() { _ = kb.Close() }()
			d.sink = kb
		}
	}

	go func() { errc <- httpSrv.Serve(ln) }()
	d.log.Info("http listening", "addr", ln.Addr().String(), "shell", shellURL)
	go d.dispatch(ctx)

	// Input sources.
	if cfg.CEC.Enabled {
		go d.runCEC(ctx)
	}
	if cfg.Input.Gamepads {
		sc := &gamepad.Scanner{IgnoreNames: []string{uinput.DeviceName}, Log: d.log}
		go sc.Run(ctx, d.router.Handle)
	}

	// Browser last: the shell needs the HTTP server up.
	go func() {
		if err := d.browser.Start(ctx); err != nil && ctx.Err() == nil {
			errc <- fmt.Errorf("browser: %w", err)
			return
		}
		d.log.Info("browser ready", "mode", cfg.Browser.Mode)
		go d.prewarmLastApp()
		go d.checkShellShows(ctx, 45*time.Second)
		d.browser.Supervise(ctx, 2*time.Second)
	}()

	select {
	case <-ctx.Done():
	case err := <-errc:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	return httpSrv.Shutdown(shutdownCtx)
}

// loopbackURLHost turns the listen address into a host:port the local
// browser can use.
func loopbackURLHost(a net.Addr) string {
	_, port, _ := net.SplitHostPort(a.String())
	if port == "80" {
		return "localhost"
	}
	return "localhost:" + port
}

// For tests: the CEC device nodes and their physical addresses.
var (
	cecDevices   = func() []string { p, _ := filepath.Glob("/dev/cec*"); return p }
	readPhysAddr = cec.ReadPhysAddr
)

// cecAuto reports whether the CEC device is picked by which HDMI port the
// TV is on, rather than named in the config.
func (d *Daemon) cecAuto() bool {
	return d.cfg.CEC.Device == "" || d.cfg.CEC.Device == "auto"
}

// cecPath is the CEC device to use: the configured one, or (auto) the first
// whose HDMI port has a TV on it. A Raspberry Pi 4 has two ports, cec0 and
// cec1; the one without a TV has the invalid physical address f.f.f.f.
// With no TV found, the first device, so the TV can still appear on it.
func (d *Daemon) cecPath() string {
	if !d.cecAuto() {
		return d.cfg.CEC.Device
	}
	if p, ok := cecTVPort(); ok {
		return p
	}
	if paths := cecDevices(); len(paths) > 0 {
		slices.Sort(paths)
		return paths[0]
	}
	return "/dev/cec0"
}

// cecTVPort is the first CEC device whose HDMI port has a TV on it.
func cecTVPort() (string, bool) {
	paths := cecDevices()
	slices.Sort(paths)
	for _, p := range paths {
		if pa, err := readPhysAddr(p); err == nil && pa != cec.InvalidPhysAddr {
			return p, true
		}
	}
	return "", false
}

// watchCECPort ends an auto-picked CEC session (cancel) once its port has
// no TV and another port has one, so the TV's remote follows the cable.
func (d *Daemon) watchCECPort(ctx context.Context, path string, ad *cec.Adapter, cancel context.CancelFunc) {
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if ad.State().Phys != cec.InvalidPhysAddr {
				continue
			}
			// Only for a TV found elsewhere: with the TV off at the wall no
			// port has one, and it will come back on this one.
			if next, ok := cecTVPort(); ok && next != path {
				d.log.Info("cec: the TV is on another HDMI port now", "from", path, "to", next)
				cancel()
				return
			}
		}
	}
}

func (d *Daemon) runCEC(ctx context.Context) {
	for ctx.Err() == nil {
		path := d.cecPath()
		ad, err := cec.Open(path, d.cfg.CEC.OSDName)
		if err != nil {
			d.log.Warn("cec unavailable", "device", path, "err", err)
			if errors.Is(err, cec.ErrUnsupported) || errors.Is(err, os.ErrNotExist) {
				return
			}
			sleep(ctx, 5*time.Second)
			continue
		}
		events := make(chan cec.Event, 32)
		dev := cec.NewDevice(ad, cec.Options{OSDName: d.cfg.CEC.OSDName, WakeTV: d.cfg.CEC.WakeTV}, events, d.log)
		d.cecDev.Store(dev)
		d.cecAd.Store(ad)
		devCtx, cancel := context.WithCancel(ctx)
		d.log.Info("cec: using", "device", path, "phys", ad.State().Phys, "auto", d.cecAuto())
		if d.cecAuto() {
			go d.watchCECPort(devCtx, path, ad, cancel)
		}
		go func() {
			for {
				select {
				case <-devCtx.Done():
					return
				case ev := <-events:
					d.onCEC(ev)
				}
			}
		}()
		err = dev.Run(devCtx)
		d.cecDev.Store(nil)
		d.cecAd.Store(nil)
		cancel()
		_ = ad.Close()
		if err != nil {
			d.log.Warn("cec stopped; reopening", "err", err)
			sleep(ctx, 2*time.Second)
		}
	}
}

func sleep(ctx context.Context, dur time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(dur):
	}
}

func (d *Daemon) onCEC(ev cec.Event) {
	if ev.Kind != cec.EventKey {
		d.log.Info("tv", "event", ev.Kind)
	}
	switch ev.Kind {
	case cec.EventKey:
		a, ok := cecmap.Action(ev.Key)
		if !ok {
			d.log.Debug("cec: unmapped key", "key", ev.Key)
			return
		}
		d.tvStandby.Store(false) // a remote press means the TV is on
		d.router.Handle(actions.Edge{Action: a, Pressed: ev.Pressed, Source: actions.SourceCEC})
	case cec.EventStandby:
		d.tvStandby.Store(true)
		d.router.ReleaseAll()
		if d.browser != nil && d.browser.Foreground() != "" {
			_ = d.browser.ShowShell()
		}
		d.hub.Broadcast("tv", map[string]any{"standby": true})
	case cec.EventActiveSource:
		d.tvStandby.Store(false)
		d.hub.Broadcast("tv", map[string]any{"active": true})
	case cec.EventInactiveSource:
		d.hub.Broadcast("tv", map[string]any{"active": false})
	case cec.EventConnected, cec.EventDisconnected:
		d.hub.Broadcast("tv", map[string]any{"connected": ev.Kind == cec.EventConnected})
	}
}

// dispatch executes triggers in order, off the router's lock.
func (d *Daemon) dispatch(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case t := <-d.triggers:
			d.lastInput.Store(time.Now().UnixNano())
			d.execute(t)
		}
	}
}

var tvVolumeKeys = map[actions.Action]cec.Key{
	actions.VolumeUp:   cec.KeyVolumeUp,
	actions.VolumeDown: cec.KeyVolumeDown,
	actions.Mute:       cec.KeyMute,
}

// tvKey presses and releases a remote key on the TV over CEC (one step:
// held keys repeat through the router). False if CEC isn't connected or the
// TV didn't take it.
func (d *Daemon) tvKey(k cec.Key) bool {
	ad := d.cecAd.Load()
	if ad == nil {
		return false
	}
	from := ad.State().Logical
	if from == cec.AddrUnregistered {
		return false
	}
	if err := ad.Transmit(cec.New(from, cec.AddrTV, cec.OpUserControlPressed, byte(k))); err != nil {
		d.log.Warn("cec: tv key failed", "key", k, "err", err)
		return false
	}
	_ = ad.Transmit(cec.New(from, cec.AddrTV, cec.OpUserControlReleased))
	return true
}

func (d *Daemon) execute(t actions.Trigger) {
	switch t.Action {
	case actions.Home:
		d.log.Info("home", "source", t.Source, "long_press", t.Long)
		if err := d.Home(); err != nil {
			d.log.Warn("home failed", "err", err)
		}
		return
	case actions.VolumeUp, actions.VolumeDown, actions.Mute:
		// The TV owns the volume: its own remote changes it directly. From a
		// keyboard, gamepad or the admin, ask the TV over CEC. Without CEC,
		// fall through to the key in the page.
		if t.Source != actions.SourceCEC && d.tvKey(tvVolumeKeys[t.Action]) {
			return
		}
	case actions.Power:
		if dev := d.cecDev.Load(); dev != nil {
			if dev.Active() {
				dev.StandbyTV()
			} else {
				dev.OneTouchPlay()
			}
		}
		return
	}
	var overrides map[actions.Action]string
	if d.browser != nil {
		if app, ok := d.browser.ForegroundApp(); ok {
			overrides = app.Keys
			// Apps whose Back is browser history: on the app's first page,
			// Back leaves the app for the home screen instead of going to
			// the blank page the tab started on.
			if t.Action == actions.Back && overrides[actions.Back] == "BrowserBack" && d.browser.AtAppStart() {
				d.log.Info("home", "source", t.Source, "reason", "back on the app's first page")
				if err := d.Home(); err != nil {
					d.log.Warn("home failed", "err", err)
				}
				return
			}
		}
	}
	k, ok := keys.Resolve(t.Action, overrides)
	if !ok || d.sink == nil {
		return
	}
	if k.Key == "BrowserBack" && d.browser != nil {
		if err := d.browser.GoBack(); err != nil {
			d.log.Warn("back failed", "err", err)
		}
		return
	}
	if err := d.sink.Tap(k); err != nil {
		d.log.Warn("key injection failed", "key", k.Key, "err", err)
	}
}

// checkShellShows loads the shell again if it hasn't reported ready within
// wait of the browser being ready. Chromium has been seen to start on a blank
// page, ignoring the shell's URL, on the very first start of a new profile
// (a freshly flashed card): the TV then shows a grey screen.
func (d *Daemon) checkShellShows(ctx context.Context, wait time.Duration) {
	select {
	case <-ctx.Done():
		return
	case <-time.After(wait):
	}
	if d.ready.Load() {
		return
	}
	d.log.Warn("shell not ready; loading it again", "after", wait.String())
	if err := d.browser.ReloadShell(); err != nil {
		d.log.Warn("reloading the shell failed", "err", err)
	}
}

func (d *Daemon) onShellReady() {
	d.ready.Store(true)
	d.readyOnce.Do(func() {
		attrs := []any{"since_daemon_start", time.Since(d.started).Round(time.Millisecond).String()}
		if up, ok := kernelUptime(); ok {
			attrs = append(attrs, "since_kernel_start", up.Round(time.Millisecond).String())
		}
		d.log.Info("shell ready", attrs...)
	})
}

// kernelUptime reads /proc/uptime (Linux), i.e. time since the kernel started.
func kernelUptime() (time.Duration, bool) {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0, false
	}
	f := strings.Fields(string(b))
	if len(f) == 0 {
		return 0, false
	}
	secs, err := strconv.ParseFloat(f[0], 64)
	if err != nil {
		return 0, false
	}
	return time.Duration(secs * float64(time.Second)), true
}

// --- server.Controller ---

// Remote injects a tap from the virtual remote.
func (d *Daemon) Remote(a actions.Action) {
	d.router.Handle(actions.Edge{Action: a, Pressed: true, Source: actions.SourceRemote})
	d.router.Handle(actions.Edge{Action: a, Pressed: false, Source: actions.SourceRemote})
}

// maxHold bounds how long a button held from the admin stays down.
const maxHold = 10 * time.Second

// RemoteEdge presses or releases a button held from the admin.
func (d *Daemon) RemoteEdge(a actions.Action, pressed bool) {
	d.heldMu.Lock()
	t, wasHeld := d.held[a]
	if wasHeld {
		t.Stop()
		delete(d.held, a)
	}
	if pressed {
		if d.held == nil {
			d.held = map[actions.Action]*time.Timer{}
		}
		d.held[a] = time.AfterFunc(maxHold, func() { d.RemoteEdge(a, false) })
	}
	d.heldMu.Unlock()
	if !pressed && !wasHeld {
		return // already released (or timed out)
	}
	d.router.Handle(actions.Edge{Action: a, Pressed: pressed, Source: actions.SourceRemote})
}

// Type enters text into the focused field on screen (the shell or the app
// in front), then presses key (Enter, Tab or Backspace) if given. The text
// is not logged: it is often a password.
func (d *Daemon) Type(text, key string) error {
	if d.browser == nil {
		return errors.New("browser not ready")
	}
	if text != "" {
		if err := d.browser.InsertText(text); err != nil {
			return err
		}
	}
	if key != "" {
		k, ok := keys.Named[key]
		if !ok {
			return fmt.Errorf("unknown key %q", key)
		}
		return d.browser.Tap(k)
	}
	return nil
}

// Launch starts or resumes an app.
func (d *Daemon) Launch(id string) error {
	app, ok := d.catalog.Get(id)
	if !ok {
		return fmt.Errorf("unknown app %q", id)
	}
	if d.browser == nil {
		return errors.New("browser not ready")
	}
	if err := d.browser.Launch(app); err != nil {
		return err
	}
	if err := os.WriteFile(d.lastAppPath(), []byte(id+"\n"), 0o644); err != nil {
		d.log.Debug("remember last app", "err", err)
	}
	return nil
}

func (d *Daemon) lastAppPath() string { return filepath.Join(d.cfg.StateDir, "last-app") }

// prewarmLastApp loads the app used last in a hidden tab at startup, so the
// first launch of the day opens straight onto a loaded page.
func (d *Daemon) prewarmLastApp() {
	b, err := os.ReadFile(d.lastAppPath())
	if err != nil {
		return
	}
	app, ok := d.catalog.Get(strings.TrimSpace(string(b)))
	if !ok || app.Hidden {
		return
	}
	// Let the shell finish starting first: it is what's on screen.
	time.Sleep(3 * time.Second)
	if err := d.browser.Prewarm(app); err != nil {
		d.log.Warn("prewarm failed", "app", app.ID, "err", err)
	}
}

// Home returns to the shell.
func (d *Daemon) Home() error {
	if d.browser == nil {
		return errors.New("browser not ready")
	}
	err := d.browser.ShowShell()
	d.hub.ToShell("home", nil)
	return err
}

// Foreground returns the foreground app id ("" = shell).
// Screenshot returns a JPEG of what's on the TV.
func (d *Daemon) Screenshot() ([]byte, error) {
	if d.browser == nil {
		return nil, errors.New("browser not ready")
	}
	return d.browser.Screenshot()
}

func (d *Daemon) Foreground() string {
	if d.browser == nil {
		return ""
	}
	return d.browser.Foreground()
}

// quietForUpdate says whether now is a good moment for an automatic update:
// between 3 and 5 at night, nothing open, and the TV off (or nobody has
// touched a remote for half an hour, for TVs that don't report standby).
func (d *Daemon) quietForUpdate() bool {
	now := time.Now()
	if h := now.Hour(); h < 3 || h >= 5 {
		return false
	}
	if d.Foreground() != "" {
		return false
	}
	idle := now.Sub(time.Unix(0, d.lastInput.Load())) > 30*time.Minute
	return d.tvStandby.Load() || idle
}
