package apps

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	cdpbrowser "github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/cdproto/webauthn"
	"github.com/chromedp/chromedp"
	"github.com/chromedp/chromedp/remote"

	"github.com/richardwooding/tvshell/internal/keys"
)

// assistJS is the TV helper loaded into apps with Assist set.
//
//go:embed assist.js
var assistJS string

// BrowserMode selects how tvshelld gets a browser.
type BrowserMode string

const (
	// ModeLaunch starts Chromium as a child process (development, or when
	// tvshelld itself runs under cage).
	ModeLaunch BrowserMode = "launch"
	// ModeConnect attaches to an already-running Chromium started with
	// --remote-debugging-port (the kiosk unit).
	ModeConnect BrowserMode = "connect"
)

// BrowserOptions configure the Browser.
type BrowserOptions struct {
	Mode     BrowserMode
	ShellURL string
	// DebugURL is the DevTools HTTP endpoint for ModeConnect.
	DebugURL string
	// ExecPath, UserDataDir, Kiosk and WindowSize apply to ModeLaunch.
	ExecPath    string
	UserDataDir string
	Kiosk       bool
	// MaxBackgroundApps is how many app tabs stay alive behind the shell.
	MaxBackgroundApps int
	Log               *slog.Logger
}

type tab struct {
	app    App
	ctx    context.Context
	cancel context.CancelFunc
	used   time.Time
}

// Browser manages the shell tab and one tab per running app.
type Browser struct {
	opts BrowserOptions
	log  *slog.Logger

	mu         sync.Mutex
	shellCtx   context.Context
	connCancel context.CancelFunc // ends the DevTools connection (connect mode)
	tabs       map[string]*tab
	foreground string // app id, "" for the shell
	onChange   func(foreground string)
}

// NewBrowser returns an unstarted Browser.
func NewBrowser(opts BrowserOptions) *Browser {
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	if opts.MaxBackgroundApps <= 0 {
		opts.MaxBackgroundApps = autoBackgroundApps()
	}
	return &Browser{opts: opts, log: opts.Log, tabs: map[string]*tab{}}
}

// OnForegroundChange registers a callback for foreground switches.
func (b *Browser) OnForegroundChange(f func(string)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.onChange = f
}

// Start launches or connects to Chromium and opens the shell. It blocks until
// the shell tab exists or ctx ends.
func (b *Browser) Start(ctx context.Context) error {
	var (
		shellCtx context.Context
		err      error
	)
	switch b.opts.Mode {
	case ModeConnect:
		shellCtx, err = b.connect(ctx)
	default:
		shellCtx, err = b.launch(ctx)
	}
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.shellCtx = shellCtx
	b.mu.Unlock()
	return nil
}

func (b *Browser) launch(ctx context.Context) (context.Context, error) {
	opts := []chromedp.ExecAllocatorOption{
		chromedp.NoFirstRun,
		chromedp.NoDefaultBrowserCheck,
		chromedp.Flag("headless", false),
		chromedp.Flag("autoplay-policy", "no-user-gesture-required"),
		chromedp.Flag("disable-features", "Translate,MediaRouter"),
		chromedp.Flag("disable-background-timer-throttling", true),
		chromedp.Flag("noerrdialogs", true),
	}
	if b.opts.ExecPath != "" {
		opts = append(opts, chromedp.ExecPath(b.opts.ExecPath))
	}
	if b.opts.UserDataDir != "" {
		opts = append(opts, chromedp.UserDataDir(b.opts.UserDataDir))
	}
	if b.opts.Kiosk {
		opts = append(opts, chromedp.Flag("kiosk", true))
	} else {
		opts = append(opts, chromedp.WindowSize(1280, 720))
	}
	alloc, _ := chromedp.NewExecAllocator(ctx, opts...)
	shellCtx, _ := chromedp.NewContext(alloc)
	if err := chromedp.Do(shellCtx, chromedp.Navigate(b.opts.ShellURL)); err != nil {
		return nil, fmt.Errorf("launch chromium: %w", err)
	}
	return shellCtx, nil
}

type devtoolsTarget struct {
	ID   string `json:"id"`
	Type string `json:"type"`
	URL  string `json:"url"`
}

func (b *Browser) connect(ctx context.Context) (context.Context, error) {
	base := strings.TrimRight(b.opts.DebugURL, "/")
	var targets []devtoolsTarget
	for {
		var err error
		targets, err = listTargets(ctx, base)
		if err == nil {
			break
		}
		b.log.Info("waiting for chromium devtools", "url", base, "err", err)
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(500 * time.Millisecond):
		}
	}
	alloc, cancel := remote.NewAllocator(ctx, base)
	b.mu.Lock()
	old := b.connCancel
	b.connCancel = cancel
	b.mu.Unlock()
	if old != nil {
		old()
	}
	shellPrefix := strings.SplitN(b.opts.ShellURL, "#", 2)[0]
	for _, t := range targets {
		if t.Type == "page" && strings.HasPrefix(t.URL, shellPrefix) {
			shellCtx, _ := chromedp.NewContext(alloc, chromedp.WithTargetID(target.ID(t.ID)))
			if err := chromedp.Do(shellCtx); err != nil {
				return nil, fmt.Errorf("attach shell tab: %w", err)
			}
			b.closeStrays(shellCtx, targets, t.ID)
			// Whatever was in front may have just been closed: show the shell.
			if err := activate(shellCtx); err != nil {
				b.log.Warn("could not bring the shell to the front", "err", err)
			}
			return shellCtx, nil
		}
	}
	// The kiosk did not open the shell (or it was navigated away). Chromium
	// can also start on a blank page and ignore the URL it was given: seen on
	// the very first start of a new profile (a freshly flashed card). Load the
	// shell in a blank page if there is one, the one on screen, and only
	// otherwise in a new tab.
	for _, t := range targets {
		if t.Type == "page" && (t.URL == "" || t.URL == "about:blank") {
			b.log.Info("loading the shell in a blank page", "url", t.URL)
			shellCtx, _ := chromedp.NewContext(alloc, chromedp.WithTargetID(target.ID(t.ID)))
			if err := chromedp.Do(shellCtx, chromedp.Navigate(b.opts.ShellURL)); err != nil {
				return nil, fmt.Errorf("open shell in blank page: %w", err)
			}
			b.closeStrays(shellCtx, targets, t.ID)
			if err := activate(shellCtx); err != nil {
				b.log.Warn("could not bring the shell to the front", "err", err)
			}
			return shellCtx, nil
		}
	}
	b.log.Info("opening the shell in a new tab")
	shellCtx, _ := chromedp.NewContext(alloc, chromedp.WithNewWindow(false))
	if err := chromedp.Do(shellCtx, chromedp.Navigate(b.opts.ShellURL)); err != nil {
		return nil, fmt.Errorf("open shell tab: %w", err)
	}
	if err := activate(shellCtx); err != nil {
		b.log.Warn("could not bring the shell to the front", "err", err)
	}
	return shellCtx, nil
}

// closeStrays closes app tabs left over from an earlier tvshelld (after a
// daemon restart), including blank ones: tvshelld no longer knows them,
// so they would only use memory, or show as a white screen if Chromium
// brought one to the front.
func (b *Browser) closeStrays(ctx context.Context, targets []devtoolsTarget, shellID string) {
	for _, t := range targets {
		if t.Type != "page" || t.ID == shellID {
			continue
		}
		if !isWeb(t.URL) && t.URL != "about:blank" {
			continue
		}
		if _, err := chromedp.CallBrowser(ctx, target.CloseTarget, target.CloseTargetParams{TargetID: target.ID(t.ID)}); err == nil {
			b.log.Info("closed leftover tab", "url", t.URL)
		}
	}
}

func listTargets(ctx context.Context, base string) ([]devtoolsTarget, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/json/list", nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("devtools: %s", resp.Status)
	}
	var ts []devtoolsTarget
	return ts, json.NewDecoder(resp.Body).Decode(&ts)
}

// Foreground returns the id of the app in front, or "" for the shell.
func (b *Browser) Foreground() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.foreground
}

// ForegroundApp returns the app in front, if any.
func (b *Browser) ForegroundApp() (App, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if t, ok := b.tabs[b.foreground]; ok {
		return t.app, true
	}
	return App{}, false
}

// backgroundGuardJS stops media from starting while the app is behind the
// shell. Chromium here never marks a tab it switched away from as hidden
// (every tab stays "visible"), so sites like YouTube happily start a video,
// with sound, while the home screen is in front.
const backgroundGuardJS = `(() => {
  if (window.__tvshellGuard) return;
  window.__tvshellGuard = true;
  const stop = (e) => {
    if (window.__tvshellBackground && e.target instanceof HTMLMediaElement) e.target.pause();
  };
  document.addEventListener("play", stop, true);
  document.addEventListener("playing", stop, true);
  // Browser shortcuts a keyboard can hit by accident (Logitech volume keys
  // send F12 without Fn): DevTools, view source, print, save, open. In the
  // kiosk they only bring up dialogs that the remote can't close.
  window.addEventListener("keydown", (e) => {
    const k = e.key.toLowerCase(), mod = e.ctrlKey || e.metaKey;
    if (e.key === "F12" || (mod && e.shiftKey && "ijck".includes(k)) || (mod && !e.shiftKey && "upso".includes(k))) {
      e.preventDefault();
    }
  }, true);
})()`

// setBackground marks a tab as behind the shell (pausing its media and
// keeping it paused) or in front again.
func setBackground(ctx context.Context, background bool) {
	js := "window.__tvshellBackground = false"
	if background {
		js = "window.__tvshellBackground = true; document.querySelectorAll('video,audio').forEach(m => m.pause())"
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	_, _ = chromedp.Run(ctx, chromedp.Evaluate[any](js))
}

func activate(ctx context.Context) error {
	c := chromedp.FromContext(ctx)
	if c == nil || c.Target == nil {
		return errors.New("tab not started")
	}
	_, err := chromedp.CallBrowser(ctx, target.ActivateTarget, target.ActivateTargetParams{TargetID: c.Target.TargetID})
	return err
}

func (b *Browser) setForeground(id string) {
	b.mu.Lock()
	changed := b.foreground != id
	b.foreground = id
	cb := b.onChange
	b.mu.Unlock()
	if changed && cb != nil {
		cb(id)
	}
}

// ShowShell brings the shell to the front and pauses media in the app that
// was showing.
func (b *Browser) ShowShell() error {
	b.mu.Lock()
	shell := b.shellCtx
	prev := b.tabs[b.foreground]
	b.mu.Unlock()
	if shell == nil {
		return errors.New("browser not started")
	}
	if prev != nil {
		go setBackground(prev.ctx, true)
	}
	if err := activate(shell); err != nil {
		return err
	}
	b.setForeground("")
	return nil
}

// ReloadShell loads the shell again in its tab and brings it to the front.
func (b *Browser) ReloadShell() error {
	b.mu.Lock()
	shell := b.shellCtx
	b.mu.Unlock()
	if shell == nil {
		return errors.New("browser not started")
	}
	if err := chromedp.Do(shell, chromedp.Navigate(b.opts.ShellURL)); err != nil {
		return err
	}
	return b.ShowShell()
}

// Launch brings an app to the front, opening its tab if needed.
func (b *Browser) Launch(app App) error {
	b.mu.Lock()
	shell := b.shellCtx
	t, ok := b.tabs[app.ID]
	prev := b.tabs[b.foreground]
	b.mu.Unlock()
	if shell == nil {
		return errors.New("browser not started")
	}
	if prev != nil && prev != t {
		go setBackground(prev.ctx, true)
	}
	if ok {
		setBackground(t.ctx, false)
		if err := activate(t.ctx); err == nil {
			b.touch(app.ID)
			b.setForeground(app.ID)
			// A tab that ended up on a blank or error page (e.g. Back went
			// past the app's first page) loads the app again.
			if !isWeb(currentURL(t.ctx)) {
				go b.navigate(t.ctx, app)
			}
			if app.Assist {
				go parkPointer(t.ctx)
			}
			return nil
		}
		b.closeTab(app.ID) // tab died; reopen it
	}

	ctx, cancel, err := b.openTab(shell, app, false)
	if err != nil {
		return err
	}
	if err := activate(ctx); err != nil {
		cancel()
		return err
	}
	b.mu.Lock()
	b.tabs[app.ID] = &tab{app: app, ctx: ctx, cancel: cancel, used: time.Now()}
	b.mu.Unlock()
	b.setForeground(app.ID)
	b.evict(app.ID)

	// Navigation can take a while on a Pi; don't block the caller on it.
	go func() {
		b.navigate(ctx, app)
		if app.Assist {
			parkPointer(ctx)
		}
	}()
	return nil
}

// parkPointer moves the (invisible) mouse pointer to the bottom-right
// corner of a tab, where the TV helper ignores it, so it can't sit on a
// title and open hover previews.
func parkPointer(tabCtx context.Context) {
	ctx, cancel := context.WithTimeout(tabCtx, 3*time.Second)
	defer cancel()
	m, err := chromedp.Call(ctx, page.GetLayoutMetrics, cdp.Empty{})
	if err != nil || m.CSSLayoutViewport == nil {
		return
	}
	x := float64(m.CSSLayoutViewport.ClientWidth) - 1
	y := float64(m.CSSLayoutViewport.ClientHeight) - 1
	_, _ = chromedp.Call(ctx, input.DispatchMouseEvent, input.DispatchMouseEventParams{
		Type: input.DispatchMouseEventTypeMouseMoved, X: x, Y: y,
	})
}

// openTab creates a tab for app, in the background if asked, and prepares
// it: black default background (no white flash while the app loads), the
// app's user agent, and the TV helper for assisted apps.
func (b *Browser) openTab(shell context.Context, app App, background bool) (context.Context, context.CancelFunc, error) {
	res, err := chromedp.CallBrowser(shell, target.CreateTarget, target.CreateTargetParams{URL: "about:blank", Background: &background})
	if err != nil {
		return nil, nil, fmt.Errorf("open tab for %s: %w", app.ID, err)
	}
	ctx, cancel := chromedp.NewContext(shell, chromedp.WithTargetID(res.TargetID))
	if err := chromedp.Do(ctx); err != nil {
		cancel()
		return nil, nil, fmt.Errorf("attach tab for %s: %w", app.ID, err)
	}
	if _, err := chromedp.Call(ctx, emulation.SetDefaultBackgroundColorOverride, emulation.SetDefaultBackgroundColorOverrideParams{
		Color: &cdp.RGBA{R: 0, G: 0, B: 0, A: 1},
	}); err != nil {
		b.log.Debug("background colour", "app", app.ID, "err", err)
	}
	noPasskeys(ctx, b.log, app.ID)
	if app.UserAgent != "" {
		if _, err := chromedp.Call(ctx, emulation.SetUserAgentOverride, emulation.SetUserAgentOverrideParams{UserAgent: app.UserAgent}); err != nil {
			cancel()
			return nil, nil, fmt.Errorf("user agent for %s: %w", app.ID, err)
		}
	}
	run := true
	if _, err := chromedp.Call(ctx, page.AddScriptToEvaluateOnNewDocument, page.AddScriptToEvaluateOnNewDocumentParams{
		Source: backgroundGuardJS, RunImmediately: &run,
	}); err != nil {
		b.log.Warn("background media guard not loaded", "app", app.ID, "err", err)
	}
	if app.Assist {
		if _, err := chromedp.Call(ctx, page.AddScriptToEvaluateOnNewDocument, page.AddScriptToEvaluateOnNewDocumentParams{
			Source: assistJS, WorldName: "tvshell", RunImmediately: &run,
		}); err != nil {
			b.log.Warn("tv helper not loaded", "app", app.ID, "err", err)
		}
	}
	return ctx, cancel, nil
}

// Prewarm opens app in a background tab and loads it, so that launching it
// later is instant. It does nothing if the app is already open or there is
// no room: prewarmed tabs never evict apps that are in use.
func (b *Browser) Prewarm(app App) error {
	b.mu.Lock()
	shell := b.shellCtx
	_, open := b.tabs[app.ID]
	full := len(b.tabs) >= b.opts.MaxBackgroundApps
	b.mu.Unlock()
	if shell == nil {
		return errors.New("browser not started")
	}
	if open || full {
		return nil
	}
	ctx, cancel, err := b.openTab(shell, app, true)
	if err != nil {
		return err
	}
	b.mu.Lock()
	if _, raced := b.tabs[app.ID]; raced {
		b.mu.Unlock()
		cancel()
		return nil
	}
	// Older than anything used: the first to go if room is needed.
	b.tabs[app.ID] = &tab{app: app, ctx: ctx, cancel: cancel, used: time.Unix(0, 0)}
	b.mu.Unlock()
	b.log.Info("prewarming app", "app", app.ID)
	b.navigate(ctx, app)
	b.mu.Lock()
	front := b.foreground == app.ID
	b.mu.Unlock()
	if !front {
		setBackground(ctx, true)
	}
	return nil
}

func (b *Browser) navigate(ctx context.Context, app App) {
	res, err := chromedp.Call(ctx, page.Navigate, page.NavigateParams{URL: app.URL})
	if err == nil && res.ErrorText != "" {
		err = errors.New(res.ErrorText)
	}
	if err != nil && ctx.Err() == nil {
		b.log.Warn("app navigation failed", "app", app.ID, "err", err)
	}
}

// AtAppStart reports whether the app in front is on its first page: going
// back in the browser would leave the app (every tab starts on about:blank,
// which shows as a white screen).
func (b *Browser) AtAppStart() bool {
	ctx, cancel, err := b.foregroundCtx()
	if err != nil {
		return false
	}
	defer cancel()
	h, err := chromedp.Call(ctx, page.GetNavigationHistory, cdp.Empty{})
	if err != nil || int(h.CurrentIndex) >= len(h.Entries) {
		return false
	}
	i := int(h.CurrentIndex)
	return i == 0 || !isWeb(h.Entries[i-1].URL)
}

// GoBack goes back one page in the app in front's history, like the
// browser's back button. Injecting the BrowserBack key does the same on
// Linux but not on every platform.
func (b *Browser) GoBack() error {
	ctx, cancel, err := b.foregroundCtx()
	if err != nil {
		return err
	}
	defer cancel()
	h, err := chromedp.Call(ctx, page.GetNavigationHistory, cdp.Empty{})
	if err != nil {
		return err
	}
	i := int(h.CurrentIndex)
	if i <= 0 || i >= len(h.Entries) {
		return nil
	}
	_, err = chromedp.Call(ctx, page.NavigateToHistoryEntry, page.NavigateToHistoryEntryParams{EntryID: h.Entries[i-1].ID})
	return err
}

// currentURL is the URL of a tab's current history entry, or "".
func currentURL(tabCtx context.Context) string {
	ctx, cancel := context.WithTimeout(tabCtx, 2*time.Second)
	defer cancel()
	h, err := chromedp.Call(ctx, page.GetNavigationHistory, cdp.Empty{})
	if err != nil || int(h.CurrentIndex) >= len(h.Entries) || h.CurrentIndex < 0 {
		return ""
	}
	return h.Entries[h.CurrentIndex].URL
}

func isWeb(u string) bool {
	return strings.HasPrefix(u, "https://") || strings.HasPrefix(u, "http://")
}

func (b *Browser) touch(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if t, ok := b.tabs[id]; ok {
		t.used = time.Now()
	}
}

// evict closes the least recently used app tabs beyond the background limit.
func (b *Browser) evict(keep string) {
	b.mu.Lock()
	var victims []string
	for len(b.tabs) > b.opts.MaxBackgroundApps {
		oldest := ""
		for id, t := range b.tabs {
			if id == keep {
				continue
			}
			if oldest == "" || t.used.Before(b.tabs[oldest].used) {
				oldest = id
			}
		}
		if oldest == "" {
			break
		}
		victims = append(victims, oldest)
		t := b.tabs[oldest]
		delete(b.tabs, oldest)
		t.cancel()
	}
	b.mu.Unlock()
	for _, v := range victims {
		b.log.Info("closed background app", "app", v)
	}
}

func (b *Browser) closeTab(id string) {
	b.mu.Lock()
	t, ok := b.tabs[id]
	delete(b.tabs, id)
	b.mu.Unlock()
	if ok {
		t.cancel()
	}
}

// Close closes an app's tab and returns to the shell if it was in front.
func (b *Browser) Close(id string) error {
	front := b.Foreground() == id
	b.closeTab(id)
	if front {
		return b.ShowShell()
	}
	return nil
}

// Supervise keeps tvshelld attached to the kiosk's Chromium (connect mode).
// If Chromium restarts, after a crash or a restart of the kiosk unit, the
// old DevTools connection is dead: reattach to the new instance, forget the
// app tabs (they are gone) and treat the shell as in front. It returns when
// ctx ends.
func (b *Browser) Supervise(ctx context.Context, interval time.Duration) {
	if b.opts.Mode != ModeConnect {
		return
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if b.alive() {
			continue
		}
		b.log.Warn("lost connection to chromium; reconnecting")
		shellCtx, err := b.connect(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			b.log.Warn("reconnect failed", "err", err)
			continue
		}
		b.mu.Lock()
		tabs := b.tabs
		b.tabs = map[string]*tab{}
		b.shellCtx = shellCtx
		b.mu.Unlock()
		for _, tb := range tabs {
			tb.cancel()
		}
		b.setForeground("")
		b.log.Info("browser reconnected")
	}
}

// alive reports whether the DevTools connection still answers.
func (b *Browser) alive() bool {
	b.mu.Lock()
	shell := b.shellCtx
	b.mu.Unlock()
	if shell == nil {
		return true // not started yet; Start is still waiting
	}
	if shell.Err() != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(shell, 2*time.Second)
	defer cancel()
	_, err := chromedp.CallBrowser(ctx, cdpbrowser.GetVersion, cdp.Empty{})
	return err == nil
}

// InsertText types text into the focused element of the foreground tab, as
// an on-screen keyboard or IME would.
func (b *Browser) InsertText(text string) error {
	ctx, cancel, err := b.foregroundCtx()
	if err != nil {
		return err
	}
	defer cancel()
	_, err = chromedp.Call(ctx, input.InsertText, input.InsertTextParams{Text: text})
	return err
}

// foregroundCtx returns a short-lived context for the tab in front.
func (b *Browser) foregroundCtx() (context.Context, context.CancelFunc, error) {
	b.mu.Lock()
	ctx := b.shellCtx
	if t, ok := b.tabs[b.foreground]; ok {
		ctx = t.ctx
	}
	b.mu.Unlock()
	if ctx == nil {
		return nil, nil, errors.New("browser not started")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	return ctx, cancel, nil
}

// Screenshot captures the tab in front (the shell or an app) as a JPEG.
// Protected video (Widevine) comes out black.
func (b *Browser) Screenshot() ([]byte, error) {
	b.mu.Lock()
	ctx := b.shellCtx
	if t, ok := b.tabs[b.foreground]; ok {
		ctx = t.ctx
	}
	b.mu.Unlock()
	if ctx == nil {
		return nil, errors.New("browser not started")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	q := int64(70)
	res, err := chromedp.Call(ctx, page.CaptureScreenshot, page.CaptureScreenshotParams{
		Format: page.CaptureScreenshotFormatJpeg, Quality: &q,
	})
	if err != nil {
		return nil, err
	}
	return res.Data, nil
}

// Tap sends a key press and release to the foreground tab.
func (b *Browser) Tap(k keys.Key) error {
	ctx, cancel, err := b.foregroundCtx()
	if err != nil {
		return err
	}
	defer cancel()
	ev := input.DispatchKeyEventParams{
		Key: k.Key, Code: k.Code,
		WindowsVirtualKeyCode: k.VK, NativeVirtualKeyCode: k.VK,
	}
	down := ev
	if k.Text != "" {
		down.Type = input.DispatchKeyEventTypeKeyDown
		down.Text, down.UnmodifiedText = k.Text, k.Text
	} else {
		down.Type = input.DispatchKeyEventTypeRawKeyDown
	}
	up := ev
	up.Type = input.DispatchKeyEventTypeKeyUp
	for _, p := range []input.DispatchKeyEventParams{down, up} {
		if _, err := chromedp.Call(ctx, input.DispatchKeyEvent, p); err != nil {
			return err
		}
	}
	return nil
}

// autoBackgroundApps keeps two app tabs alive on boards with 3 GB or more
// (a streaming site's tab takes 300-450 MB), one otherwise.
func autoBackgroundApps() int {
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return 1
	}
	var kb int64
	for _, line := range strings.Split(string(b), "\n") {
		if f := strings.Fields(line); len(f) >= 2 && f[0] == "MemTotal:" {
			kb, _ = strconv.ParseInt(f[1], 10, 64)
		}
	}
	if kb >= 3<<20 {
		return 2
	}
	return 1
}

// noPasskeys keeps sites from opening Chromium's passkey window, which the
// remote cannot reach (it is browser UI, not page) and which cannot work
// here anyway: there is no platform authenticator, and phone passkeys need
// Bluetooth pairing. Passkey requests go to an empty virtual authenticator
// with the window disabled. User presence is never confirmed, so nothing
// can ever be registered on it; requests just wait, unseen, and sites offer
// password or one-time-code sign-in instead.
func noPasskeys(ctx context.Context, log *slog.Logger, appID string) {
	ui := false
	if _, err := chromedp.Call(ctx, webauthn.Enable, webauthn.EnableParams{EnableUI: &ui}); err != nil {
		log.Debug("passkey blocker", "app", appID, "err", err)
		return
	}
	if _, err := chromedp.Call(ctx, webauthn.AddVirtualAuthenticator, webauthn.AddVirtualAuthenticatorParams{
		Options: &webauthn.VirtualAuthenticatorOptions{
			Protocol:                    webauthn.AuthenticatorProtocolCtap2,
			Transport:                   webauthn.AuthenticatorTransportInternal,
			HasResidentKey:              true,
			HasUserVerification:         true,
			AutomaticPresenceSimulation: false,
			IsUserVerified:              false,
		},
	}); err != nil {
		log.Debug("passkey blocker", "app", appID, "err", err)
	}
}
