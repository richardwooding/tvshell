// Package server is tvshelld's HTTP surface: the TV shell UI, the LAN admin
// editor, the JSON API, the WebSocket event stream, widget hosting and the
// widget fetch proxy.
package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/richardwooding/tvshell/internal/actions"
	"github.com/richardwooding/tvshell/internal/apps"
	"github.com/richardwooding/tvshell/internal/layout"
	"github.com/richardwooding/tvshell/internal/wallpaper"
	"github.com/richardwooding/tvshell/internal/widgets"
)

// Controller is the daemon side the API drives.
type Controller interface {
	Remote(a actions.Action)
	// RemoteEdge presses (pressed) or releases a remote button, so a
	// browser can hold it: long press and auto-repeat work as on the remote.
	RemoteEdge(a actions.Action, pressed bool)
	// Type enters text into the focused field of whatever is on screen,
	// then presses key (one of TypingKeys) if it is not empty.
	Type(text, key string) error
	Launch(id string) error
	Home() error
	Foreground() string
	// Screenshot returns a JPEG of what's on the TV (the tab in front).
	Screenshot() ([]byte, error)
}

// Options configure the server.
type Options struct {
	Layout     *layout.Store
	Apps       *apps.Catalog
	Widgets    *widgets.Registry
	Signer     *widgets.Signer
	Wallpapers *wallpaper.Library
	Controller Controller
	Hub        *Hub
	Pairing    *Pairing
	// Assets holds the built web apps in shell/, admin/ and sdk/.
	Assets fs.FS
	// RequirePairing protects the API from LAN clients that have not paired.
	RequirePairing bool
	// Hostnames are extra Host header values to accept besides localhost,
	// IP literals and *.local names.
	Hostnames []string
	Version   string
	Log       *slog.Logger
	// OnReady is called when the shell reports it has rendered.
	OnReady func()
	// AllowPrivateProxy lets the widget proxy reach private addresses (tests).
	AllowPrivateProxy bool
	// Bluetooth pairs controllers from the admin; nil when there's none.
	Bluetooth Bluetooth
	// Updates checks for and installs tvshell updates; nil disables them.
	Updates Updates
	// ScreenView lets paired browsers see what's on the TV (GET /api/screen).
	ScreenView bool
}

// Server serves HTTP.
type Server struct {
	opts    Options
	log     *slog.Logger
	proxy   *Proxy
	started time.Time
	mux     *http.ServeMux
	// readyAt is when the shell last reported it had rendered (Unix ms).
	readyAt atomic.Int64
}

const sessionCookie = "tvshell_session"

// New builds the server.
func New(opts Options) *Server {
	if opts.Log == nil {
		opts.Log = slog.Default()
	}
	s := &Server{
		opts:    opts,
		log:     opts.Log,
		proxy:   &Proxy{Registry: opts.Widgets, Signer: opts.Signer, Layout: opts.Layout, AllowPrivate: opts.AllowPrivateProxy},
		started: time.Now(),
		mux:     http.NewServeMux(),
	}
	s.routes()
	return s
}

// Handler returns the root handler.
func (s *Server) Handler() http.Handler { return s.guard(s.mux) }

func (s *Server) routes() {
	m := s.mux
	// UI
	m.HandleFunc("GET /{$}", s.root)
	m.Handle("GET /shell/", s.spa("shell"))
	m.Handle("GET /admin/", s.spa("admin"))
	m.Handle("GET /sdk/", cors(http.StripPrefix("/sdk/", s.static("sdk"))))
	m.HandleFunc("GET /media/wallpapers/{name}", s.wallpaperFile)

	// Widgets
	m.HandleFunc("GET /widgets/{id}/files/{path...}", s.widgetFile)
	m.HandleFunc("GET /widget-host/{id}", s.widgetHost)
	m.Handle("/api/proxy", s.proxy)

	// Events
	m.HandleFunc("GET /ws", s.authed(func(w http.ResponseWriter, r *http.Request) {
		s.opts.Hub.serve(w, r, isLoopback(r), s.sessionToken(r))
	}))

	// Pairing (open to LAN clients)
	m.HandleFunc("POST /api/pair/start", s.pairStart)
	m.HandleFunc("POST /api/pair/confirm", s.pairConfirm)
	m.HandleFunc("GET /api/pair/status", s.pairStatus)
	m.HandleFunc("POST /api/pair/signout", s.signOut)
	m.HandleFunc("GET /api/devices", s.authed(s.listDevices))
	m.HandleFunc("DELETE /api/devices/{id}", s.authed(s.forgetDevice))
	m.HandleFunc("DELETE /api/devices", s.authed(s.forgetAllDevices))
	m.HandleFunc("GET /api/update", s.authed(s.updateStatus))
	m.HandleFunc("POST /api/update/check", s.authed(s.updateCheck))
	m.HandleFunc("POST /api/update/install", s.authed(s.updateInstall))
	m.HandleFunc("PUT /api/update/settings", s.authed(s.updateSettings))
	m.HandleFunc("GET /api/bluetooth", s.authed(s.btStatus))
	m.HandleFunc("POST /api/bluetooth/scan", s.authed(s.btScan))
	m.HandleFunc("POST /api/bluetooth/devices/{addr}/pair", s.authed(s.btPair))
	m.HandleFunc("DELETE /api/bluetooth/devices/{addr}", s.authed(s.btForget))

	// API
	m.HandleFunc("GET /api/info", s.authed(s.info))
	m.HandleFunc("GET /api/screen", s.authed(s.screen))
	m.HandleFunc("GET /api/state", s.authed(s.state))
	m.HandleFunc("GET /api/layout", s.authed(s.getLayout))
	m.HandleFunc("PUT /api/layout", s.authed(s.putLayout))
	m.HandleFunc("GET /api/apps", s.authed(s.listApps))
	m.HandleFunc("POST /api/apps/{id}/launch", s.authed(s.launchApp))
	m.HandleFunc("PUT /api/apps/{id}", s.authed(s.setApp))
	m.HandleFunc("POST /api/home", s.authed(s.home))
	m.HandleFunc("POST /api/remote", s.authed(s.remote))
	m.HandleFunc("POST /api/remote/text", s.authed(s.remoteText))
	m.HandleFunc("GET /api/widgets", s.authed(s.listWidgets))
	m.HandleFunc("POST /api/widgets", s.authed(s.installWidget))
	m.HandleFunc("DELETE /api/widgets/{id}", s.authed(s.removeWidget))
	m.HandleFunc("GET /api/widgets/{id}/latest", s.authed(s.latestWidget))
	m.HandleFunc("GET /api/wallpapers", s.authed(s.listWallpapers))
	m.HandleFunc("POST /api/wallpapers", s.authed(s.uploadWallpaper))
	m.HandleFunc("DELETE /api/wallpapers/{name}", s.authed(s.deleteWallpaper))
	m.HandleFunc("POST /api/music/resolve", s.authed(s.resolveMusic))
	m.HandleFunc("POST /api/ready", s.authed(s.ready))
}

// --- security --------------------------------------------------------------

func isLoopback(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return false
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// hostAllowed defends against DNS rebinding: the Host header must name this
// device, not some attacker domain that happens to resolve to it.
func (s *Server) hostAllowed(hostport string) bool {
	host := hostport
	if h, _, err := net.SplitHostPort(hostport); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if host == "localhost" || net.ParseIP(strings.Trim(host, "[]")) != nil || strings.HasSuffix(host, ".local") {
		return true
	}
	if hn, err := os.Hostname(); err == nil && strings.EqualFold(host, hn) {
		return true
	}
	for _, h := range s.opts.Hostnames {
		if strings.EqualFold(host, h) {
			return true
		}
	}
	return false
}

// guard applies checks common to every request.
func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.hostAllowed(r.Host) {
			http.Error(w, "unknown host", http.StatusMisdirectedRequest)
			return
		}
		// State-changing API calls must come from our own pages: same origin
		// (or no Origin at all, e.g. curl) and our custom header, which a
		// cross-origin page cannot send without a CORS preflight we never
		// approve. This stops sites open in app tabs from driving the API.
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/proxy" &&
			r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
			if o := r.Header.Get("Origin"); o != "" && !sameOrigin(o, r.Host) {
				http.Error(w, "cross-origin request refused", http.StatusForbidden)
				return
			}
			if r.Header.Get("X-Tvshell-Client") == "" {
				http.Error(w, "missing X-Tvshell-Client header", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func sameOrigin(origin, host string) bool {
	o, err := urlHost(origin)
	return err == nil && strings.EqualFold(o, host)
}

func urlHost(origin string) (string, error) {
	_, rest, ok := strings.Cut(origin, "://")
	if !ok {
		return "", errors.New("bad origin")
	}
	return rest, nil
}

func (s *Server) paired(r *http.Request) bool {
	if !s.opts.RequirePairing || isLoopback(r) {
		return true
	}
	c, err := r.Cookie(sessionCookie)
	if err != nil || !s.opts.Pairing.Valid(c.Value) {
		return false
	}
	s.opts.Pairing.NameIfUnknown(c.Value, browserName(r.UserAgent()))
	return true
}

func (s *Server) authed(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.paired(r) {
			writeErr(w, http.StatusUnauthorized, errors.New("pair this browser with the TV first"))
			return
		}
		h(w, r)
	}
}

func cors(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		h.ServeHTTP(w, r)
	})
}

// --- helpers ---------------------------------------------------------------

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, err error) {
	writeJSON(w, status, map[string]string{"error": err.Error()})
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20))
	return dec.Decode(v)
}

// --- UI --------------------------------------------------------------------

func (s *Server) root(w http.ResponseWriter, r *http.Request) {
	if isLoopback(r) {
		http.Redirect(w, r, "/shell/", http.StatusFound)
		return
	}
	http.Redirect(w, r, "/admin/", http.StatusFound)
}

func (s *Server) static(dir string) http.Handler {
	sub, err := fs.Sub(s.opts.Assets, dir)
	if err != nil {
		return http.NotFoundHandler()
	}
	return http.FileServerFS(sub)
}

// spa serves a single-page app, falling back to its index.html.
func (s *Server) spa(dir string) http.Handler {
	sub, err := fs.Sub(s.opts.Assets, dir)
	if err != nil {
		return http.NotFoundHandler()
	}
	files := http.FileServerFS(sub)
	return http.StripPrefix("/"+dir+"/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if p != "" {
			if st, err := fs.Stat(sub, p); err == nil && !st.IsDir() {
				if strings.HasPrefix(p, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				}
				files.ServeHTTP(w, r)
				return
			}
		}
		b, err := fs.ReadFile(sub, "index.html")
		if err != nil {
			http.Error(w, "the "+dir+" UI has not been built (run make web)", http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_, _ = w.Write(b)
	}))
}

func (s *Server) wallpaperFile(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	clean, _, err := wallpaper.CleanName(name)
	if err != nil || clean != name {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "public, max-age=3600")
	http.ServeFile(w, r, filepath.Join(s.opts.Wallpapers.Dir, clean))
}

// --- pairing ---------------------------------------------------------------

func (s *Server) pairStart(w http.ResponseWriter, r *http.Request) {
	pin := s.opts.Pairing.Start()
	s.opts.Hub.ToShell("pair", map[string]any{"pin": pin, "expiresIn": 120})
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "PIN shown on the TV"})
}

func (s *Server) pairConfirm(w http.ResponseWriter, r *http.Request) {
	var body struct {
		PIN string `json:"pin"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	tok, err := s.opts.Pairing.Confirm(strings.TrimSpace(body.PIN), browserName(r.UserAgent()))
	if err != nil {
		writeErr(w, http.StatusForbidden, err)
		return
	}
	s.opts.Hub.ToShell("pair-done", nil)
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: tok, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: 10 * 365 * 24 * 3600,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"paired": true})
}

func (s *Server) pairStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{
		"paired": s.paired(r), "required": s.opts.RequirePairing,
		// Whether this browser holds a session it could sign out of (not the
		// TV itself, or a LAN browser when pairing is off).
		"signedIn": s.opts.Pairing.Valid(s.sessionToken(r)),
	})
}

// sessionToken returns the browser's session cookie value, if any.
func (s *Server) sessionToken(r *http.Request) string {
	c, err := r.Cookie(sessionCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: "", Path: "/", HttpOnly: true,
		SameSite: http.SameSiteStrictMode, MaxAge: -1,
	})
}

// signOut forgets the asking browser. Open to unpaired browsers: it only
// ever removes the caller's own session.
func (s *Server) signOut(w http.ResponseWriter, r *http.Request) {
	tok := s.sessionToken(r)
	if tok != "" {
		if err := s.opts.Pairing.RevokeToken(tok); err != nil {
			writeErr(w, http.StatusInternalServerError, err)
			return
		}
		s.opts.Hub.Disconnect(func(t string) bool { return t == tok })
	}
	clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listDevices(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.opts.Pairing.Devices(s.sessionToken(r)))
}

func (s *Server) forgetDevice(w http.ResponseWriter, r *http.Request) {
	tok, err := s.opts.Pairing.Revoke(r.PathValue("id"))
	if errors.Is(err, ErrNoDevice) {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.opts.Hub.Disconnect(func(t string) bool { return t == tok })
	if tok == s.sessionToken(r) {
		clearSessionCookie(w)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) forgetAllDevices(w http.ResponseWriter, r *http.Request) {
	if err := s.opts.Pairing.RevokeAll(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.opts.Hub.Disconnect(func(string) bool { return true })
	clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

// --- API -------------------------------------------------------------------

func (s *Server) info(w http.ResponseWriter, r *http.Request) {
	hn, _ := os.Hostname()
	writeJSON(w, http.StatusOK, map[string]any{
		"version":    s.opts.Version,
		"hostname":   hn,
		"uptime":     time.Since(s.started).Round(time.Second).String(),
		"foreground": s.opts.Controller.Foreground(),
		"clients":    s.opts.Hub.Clients(),
		// When the shell last rendered after loading (Unix ms; 0 = not
		// yet). The start-up splash waits for a time after its own start.
		"shellReadyAt": s.readyAt.Load(),
		"screenView":   s.opts.ScreenView,
	})
}

// screen returns a JPEG of what's on the TV, for checking it from another
// room. It costs a capture per request and nothing otherwise.
func (s *Server) screen(w http.ResponseWriter, r *http.Request) {
	if !s.opts.ScreenView {
		writeErr(w, http.StatusNotFound, errors.New("screen view is turned off (admin.screenView in config.yaml)"))
		return
	}
	img, err := s.opts.Controller.Screenshot()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "image/jpeg")
	h.Set("Cache-Control", "no-store")
	// Only our own pages may load it: not sites in app tabs, not other origins.
	h.Set("Cross-Origin-Resource-Policy", "same-origin")
	_, _ = w.Write(img)
}

type widgetInfo struct {
	widgets.Manifest
	Source string `json:"source"`
	Host   string `json:"host"` // URL of the host page
}

func (s *Server) widgetInfos() []widgetInfo {
	var out []widgetInfo
	for _, it := range s.opts.Widgets.List() {
		out = append(out, widgetInfo{Manifest: it.Manifest, Source: it.Source, Host: "/widget-host/" + it.Manifest.ID})
	}
	return out
}

func (s *Server) state(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"layout":     s.opts.Layout.Get(),
		"apps":       s.opts.Apps.Visible(),
		"widgets":    s.widgetInfos(),
		"foreground": s.opts.Controller.Foreground(),
		"version":    s.opts.Version,
	})
}

func (s *Server) getLayout(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.opts.Layout.Get())
}

func (s *Server) putLayout(w http.ResponseWriter, r *http.Request) {
	var l layout.Layout
	if err := readJSON(r, &l); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	saved, err := s.opts.Layout.Put(&l)
	switch {
	case errors.Is(err, layout.ErrConflict):
		writeErr(w, http.StatusConflict, errors.New("the layout was changed elsewhere; reload and try again"))
		return
	case err != nil:
		writeErr(w, http.StatusUnprocessableEntity, err)
		return
	}
	s.opts.Hub.Broadcast("layout", saved)
	writeJSON(w, http.StatusOK, saved)
}

// listApps lists the apps on the home screen; ?all=1 includes hidden ones.
func (s *Server) listApps(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("all") == "1" {
		writeJSON(w, http.StatusOK, s.opts.Apps.All())
		return
	}
	writeJSON(w, http.StatusOK, s.opts.Apps.Visible())
}

// setApp shows or hides an app on the home screen, built-in ones too.
func (s *Server) setApp(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Hidden *bool `json:"hidden"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if body.Hidden == nil {
		writeErr(w, http.StatusBadRequest, errors.New("hidden is required"))
		return
	}
	if err := s.opts.Apps.SetHidden(r.PathValue("id"), *body.Hidden); err != nil {
		if errors.Is(err, apps.ErrUnknownApp) {
			writeErr(w, http.StatusNotFound, err)
			return
		}
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	s.log.Info("app shown or hidden", "app", r.PathValue("id"), "hidden", *body.Hidden)
	s.opts.Hub.Broadcast("apps", s.opts.Apps.Visible())
	writeJSON(w, http.StatusOK, s.opts.Apps.All())
}

func (s *Server) launchApp(w http.ResponseWriter, r *http.Request) {
	if err := s.opts.Controller.Launch(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"foreground": s.opts.Controller.Foreground()})
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	if err := s.opts.Controller.Home(); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) remote(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Action actions.Action `json:"action"`
		// State is "down" or "up" to hold a button; empty taps it.
		State string `json:"state"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !actions.Valid(body.Action) {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("unknown action %q", body.Action))
		return
	}
	switch body.State {
	case "":
		s.opts.Controller.Remote(body.Action)
	case "down", "up":
		s.opts.Controller.RemoteEdge(body.Action, body.State == "down")
	default:
		writeErr(w, http.StatusBadRequest, fmt.Errorf("state must be down or up, not %q", body.State))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// TypingKeys are the keys the phone keyboard can press after its text:
// submit, next field, and correct a mistake.
var TypingKeys = []string{"Enter", "Tab", "Backspace"}

// maxTypedText bounds what the phone keyboard can send in one go.
const maxTypedText = 1000

// remoteText types text from a paired phone or laptop into the TV, e.g. an
// email address or password on a streaming service's sign-in page. The text
// is never logged.
func (s *Server) remoteText(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Text string `json:"text"`
		Key  string `json:"key"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if !utf8.ValidString(body.Text) || utf8.RuneCountInString(body.Text) > maxTypedText {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("text must be valid UTF-8, at most %d characters", maxTypedText))
		return
	}
	if strings.ContainsFunc(body.Text, func(r rune) bool { return unicode.IsControl(r) }) {
		writeErr(w, http.StatusBadRequest, errors.New("text must not contain control characters"))
		return
	}
	if body.Key != "" && !slices.Contains(TypingKeys, body.Key) {
		writeErr(w, http.StatusBadRequest, fmt.Errorf("key must be one of %v", TypingKeys))
		return
	}
	if body.Text == "" && body.Key == "" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if err := s.opts.Controller.Type(body.Text, body.Key); err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listWidgets(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.widgetInfos())
}

func (s *Server) installWidget(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Ref string `json:"ref"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ref, err := widgets.ParseRef(body.Ref)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	it, err := s.opts.Widgets.Install(r.Context(), ref)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	s.log.Info("widget installed", "id", it.Manifest.ID, "version", it.Manifest.Version, "source", it.Source)
	s.opts.Hub.Broadcast("widgets", s.widgetInfos())
	writeJSON(w, http.StatusCreated, it)
}

func (s *Server) removeWidget(w http.ResponseWriter, r *http.Request) {
	if err := s.opts.Widgets.Remove(r.PathValue("id")); err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	s.opts.Hub.Broadcast("widgets", s.widgetInfos())
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) latestWidget(w http.ResponseWriter, r *http.Request) {
	tag, err := s.opts.Widgets.LatestTag(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"latest": tag})
}

func (s *Server) listWallpapers(w http.ResponseWriter, r *http.Request) {
	items, err := s.opts.Wallpapers.List()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	if items == nil {
		items = []wallpaper.Item{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) uploadWallpaper(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, wallpaper.MaxBytes+1<<20)
	f, hdr, err := r.FormFile("file")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	defer f.Close()
	it, err := s.opts.Wallpapers.Save(hdr.Filename, f)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, it)
}

func (s *Server) deleteWallpaper(w http.ResponseWriter, r *http.Request) {
	if err := s.opts.Wallpapers.Delete(r.PathValue("name")); err != nil {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) ready(w http.ResponseWriter, r *http.Request) {
	s.readyAt.Store(time.Now().UnixMilli())
	if s.opts.OnReady != nil {
		s.opts.OnReady()
	}
	w.WriteHeader(http.StatusNoContent)
}

func init() {
	// Make sure module scripts are served with a JavaScript type everywhere.
	_ = mime.AddExtensionType(".mjs", "text/javascript")
	_ = mime.AddExtensionType(".js", "text/javascript")
}
