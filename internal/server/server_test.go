package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/richardwooding/tvshell/internal/actions"
	"github.com/richardwooding/tvshell/internal/apps"
	"github.com/richardwooding/tvshell/internal/layout"
	"github.com/richardwooding/tvshell/internal/wallpaper"
	"github.com/richardwooding/tvshell/internal/widgets"
)

type fakeController struct {
	mu       sync.Mutex
	remote   []actions.Action
	launched []string
	typed    []string
	edges    []string
}

func (f *fakeController) Type(text, key string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if key != "" {
		text += "+" + key
	}
	f.typed = append(f.typed, text)
	return nil
}

func (f *fakeController) Remote(a actions.Action) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.remote = append(f.remote, a)
}
func (f *fakeController) RemoteEdge(a actions.Action, pressed bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.edges = append(f.edges, fmt.Sprintf("%s:%v", a, pressed))
}
func (f *fakeController) Launch(id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.launched = append(f.launched, id)
	return nil
}
func (f *fakeController) Home() error        { return nil }
func (f *fakeController) Foreground() string { return "" }
func (f *fakeController) Screenshot() ([]byte, error) {
	return []byte("\xff\xd8fake-jpeg"), nil
}

type env struct {
	srv  *Server
	ctl  *fakeController
	reg  *widgets.Registry
	h    http.Handler
	pair *Pairing
}

func newEnv(t *testing.T) *env {
	t.Helper()
	dir := t.TempDir()
	ls, err := layout.Open(filepath.Join(dir, "layout.json"))
	if err != nil {
		t.Fatal(err)
	}
	cat, _ := apps.Load("")
	reg, _ := widgets.OpenRegistry(filepath.Join(dir, "widgets"))
	wl, _ := wallpaper.Open(filepath.Join(dir, "wallpapers"), "/media/wallpapers")
	pair, _ := NewPairing(filepath.Join(dir, "sessions.json"))
	ctl := &fakeController{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := New(Options{
		Layout: ls, Apps: cat, Widgets: reg, Signer: widgets.NewSigner(), Wallpapers: wl,
		Controller: ctl, Hub: NewHub(log), Pairing: pair, RequirePairing: true,
		Assets: fstest.MapFS{
			"shell/index.html":        {Data: []byte("<html>shell</html>")},
			"shell/assets/app-123.js": {Data: []byte("console.log(1)")},
			"admin/index.html":        {Data: []byte("<html>admin</html>")},
			"sdk/runtime.js":          {Data: []byte("export function boot(){}")},
		},
		Version: "test", Log: log, AllowPrivateProxy: true,
	})
	return &env{srv: s, ctl: ctl, reg: reg, h: s.Handler(), pair: pair}
}

// do performs a request. remote is the client address: "127.0.0.1:5000" for
// the TV itself, a LAN address for an admin browser.
func (e *env) do(method, target, remote string, body any, hdr map[string]string) *httptest.ResponseRecorder {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, target, rd)
	req.RemoteAddr = remote
	req.Host = "tvshell.local"
	if method != http.MethodGet {
		req.Header.Set("X-Tvshell-Client", "test")
	}
	for k, v := range hdr {
		if v == "" {
			req.Header.Del(k)
		} else {
			req.Header.Set(k, v)
		}
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

const (
	tv  = "127.0.0.1:40000"
	lan = "192.168.1.50:40000"
)

func TestLoopbackIsTrustedLANNeedsPairing(t *testing.T) {
	e := newEnv(t)
	if rec := e.do("GET", "/api/state", tv, nil, nil); rec.Code != 200 {
		t.Fatalf("tv state: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/state", lan, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("lan state without pairing: %d", rec.Code)
	}
}

func TestPairingFlow(t *testing.T) {
	e := newEnv(t)
	if rec := e.do("POST", "/api/pair/start", lan, nil, nil); rec.Code != http.StatusAccepted {
		t.Fatalf("start: %d", rec.Code)
	}
	if rec := e.do("POST", "/api/pair/confirm", lan, map[string]string{"pin": "nope"}, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("wrong pin: %d", rec.Code)
	}
	pin := e.pair.Start() // read the PIN the way the TV would display it
	rec := e.do("POST", "/api/pair/confirm", lan, map[string]string{"pin": pin}, nil)
	if rec.Code != 200 {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body)
	}
	var cookie *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			cookie = c
		}
	}
	if cookie == nil || !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("bad session cookie %+v", cookie)
	}
	rec = e.do("GET", "/api/state", lan, nil, map[string]string{"Cookie": sessionCookie + "=" + cookie.Value})
	if rec.Code != 200 {
		t.Fatalf("paired state: %d", rec.Code)
	}
	// PIN is single use.
	if rec := e.do("POST", "/api/pair/confirm", lan, map[string]string{"pin": pin}, nil); rec.Code != http.StatusForbidden {
		t.Fatalf("reused pin: %d", rec.Code)
	}
}

func TestPINLockout(t *testing.T) {
	p, _ := NewPairing("")
	pin := p.Start()
	for range maxPINAttempts {
		p.Confirm("000000x", "")
	}
	if _, err := p.Confirm(pin, ""); err == nil {
		t.Fatal("PIN should be invalidated after too many attempts")
	}
}

func TestCSRFGuard(t *testing.T) {
	e := newEnv(t)
	// A page open in an app tab (e.g. some website) posts to the API.
	rec := e.do("POST", "/api/remote", tv, map[string]string{"action": "ok"},
		map[string]string{"Origin": "https://evil.example"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin post: %d", rec.Code)
	}
	rec = e.do("POST", "/api/remote", tv, map[string]string{"action": "ok"},
		map[string]string{"X-Tvshell-Client": ""})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("post without client header: %d", rec.Code)
	}
	rec = e.do("POST", "/api/remote", tv, map[string]string{"action": "ok"},
		map[string]string{"Origin": "http://tvshell.local"})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("same-origin post: %d %s", rec.Code, rec.Body)
	}
	if len(e.ctl.remote) != 1 || e.ctl.remote[0] != actions.OK {
		t.Fatalf("remote actions %v", e.ctl.remote)
	}
}

func TestDNSRebindingGuard(t *testing.T) {
	e := newEnv(t)
	req := httptest.NewRequest("GET", "/api/state", nil)
	req.RemoteAddr = tv
	req.Host = "attacker.example.com"
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	if rec.Code != http.StatusMisdirectedRequest {
		t.Fatalf("rebinding host accepted: %d", rec.Code)
	}
}

func TestRemoteRejectsUnknownAction(t *testing.T) {
	e := newEnv(t)
	if rec := e.do("POST", "/api/remote", tv, map[string]string{"action": "selfdestruct"}, nil); rec.Code != 400 {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestPutLayout(t *testing.T) {
	e := newEnv(t)
	l := layout.Default()
	l.Pages[0].Name = "Lounge"
	rec := e.do("PUT", "/api/layout", tv, l, nil)
	if rec.Code != 200 {
		t.Fatalf("put: %d %s", rec.Code, rec.Body)
	}
	// Stale revision.
	if rec := e.do("PUT", "/api/layout", tv, l, nil); rec.Code != http.StatusConflict {
		t.Fatalf("stale put: %d", rec.Code)
	}
	// Invalid.
	bad := layout.Default()
	bad.Revision = 1
	bad.Pages[0].Widgets[0].W = 100
	if rec := e.do("PUT", "/api/layout", tv, bad, nil); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("invalid put: %d", rec.Code)
	}
}

func TestSPAFallbackAndCaching(t *testing.T) {
	e := newEnv(t)
	rec := e.do("GET", "/shell/some/route", tv, nil, nil)
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "shell") {
		t.Fatalf("spa fallback: %d %s", rec.Code, rec.Body)
	}
	rec = e.do("GET", "/shell/assets/app-123.js", tv, nil, nil)
	if !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("hashed asset not cached: %q", rec.Header().Get("Cache-Control"))
	}
	if rec := e.do("GET", "/", tv, nil, nil); rec.Header().Get("Location") != "/shell/" {
		t.Fatalf("tv root redirect: %q", rec.Header().Get("Location"))
	}
	if rec := e.do("GET", "/", lan, nil, nil); rec.Header().Get("Location") != "/admin/" {
		t.Fatalf("lan root redirect: %q", rec.Header().Get("Location"))
	}
}

func installTestWidget(t *testing.T, reg *widgets.Registry, hosts string) widgets.Manifest {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create(widgets.ManifestFile)
	w.Write([]byte(`{"id":"io.github.test.weather","name":"Weather","version":"1.0.0","entry":"index.js",
		"sizes":[{"w":4,"h":3}],"permissions":{"hosts":[` + hosts + `]}}`))
	w, _ = zw.Create("index.js")
	w.Write([]byte("export {}"))
	zw.Close()
	it, err := reg.InstallZip(buf.Bytes(), "local:test", "")
	if err != nil {
		t.Fatal(err)
	}
	return it.Manifest
}

func TestWidgetHostPage(t *testing.T) {
	e := newEnv(t)
	m := installTestWidget(t, e.reg, `"api.example.com"`)
	rec := e.do("GET", "/widget-host/"+m.ID, tv, nil, nil)
	if rec.Code != 200 {
		t.Fatalf("host page: %d", rec.Code)
	}
	body := html.UnescapeString(rec.Body.String())
	for _, want := range []string{
		"default-src 'none'",
		"connect-src http://tvshell.local/api/proxy",
		"https://api.example.com",
		`"entry":"http://tvshell.local/widgets/io.github.test.weather/files/index.js"`,
		`"token":"io.github.test.weather~`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("host page missing %q:\n%s", want, body)
		}
	}
	rec = e.do("GET", "/widgets/"+m.ID+"/files/index.js", tv, nil, nil)
	if rec.Code != 200 || rec.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("widget file: %d acao=%q", rec.Code, rec.Header().Get("Access-Control-Allow-Origin"))
	}
	if rec := e.do("GET", "/widgets/"+m.ID+"/files/../../registry.json", tv, nil, nil); rec.Code == 200 {
		t.Fatal("path traversal served a file")
	}
}

// rewrite sends every request to the test upstream, standing in for DNS.
type rewrite struct{ to string }

func (r rewrite) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.URL.Scheme = "http"
	req.URL.Host = strings.TrimPrefix(r.to, "http://")
	return http.DefaultTransport.RoundTrip(req)
}

func TestProxyAllowlist(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" {
			t.Error("cookies must not be forwarded upstream")
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "tracker=1")
		w.Write([]byte(`{"temp":21}`))
	}))
	defer upstream.Close()

	e := newEnv(t)
	e.srv.proxy.Transport = rewrite{to: upstream.URL}
	installTestWidget(t, e.reg, `"api.example.com"`)
	tok := e.srv.opts.Signer.Token("io.github.test.weather")

	get := func(url, token string) *httptest.ResponseRecorder {
		return e.do("GET", "/api/proxy?url="+url, tv, nil, map[string]string{proxyTokenHeader: token, "Cookie": "tvshell_session=secret"})
	}
	rec := get("https://api.example.com/now", tok)
	if rec.Code != 200 || rec.Body.String() != `{"temp":21}` {
		t.Fatalf("allowed fetch: %d %s", rec.Code, rec.Body)
	}
	if rec.Header().Get("Set-Cookie") != "" {
		t.Fatal("upstream cookies must not reach the widget")
	}
	if rec := get("https://evil.example/x", tok); rec.Code != http.StatusForbidden {
		t.Fatalf("disallowed host: %d", rec.Code)
	}
	if rec := get("https://api.example.com/now", "forged~token"); rec.Code != http.StatusForbidden {
		t.Fatalf("forged token: %d", rec.Code)
	}
	if rec := get("https://user:pw@api.example.com/", tok); rec.Code != http.StatusForbidden {
		t.Fatalf("credentials in url: %d", rec.Code)
	}
}

func TestProxySettingsHosts(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<rss/>"))
	}))
	defer upstream.Close()
	e := newEnv(t)
	e.srv.proxy.Transport = rewrite{to: upstream.URL}
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create(widgets.ManifestFile)
	w.Write([]byte(`{"id":"io.github.test.feed","name":"Feed","version":"1.0.0","entry":"index.js",
		"sizes":[{"w":4,"h":3}],"permissions":{"settingsHosts":["feeds"]},
		"settings":{"type":"object","properties":{"feeds":{"type":"string","format":"textarea"}}}}`))
	w, _ = zw.Create("index.js")
	w.Write([]byte("export {}"))
	zw.Close()
	if _, err := e.reg.InstallZip(buf.Bytes(), "local:test", ""); err != nil {
		t.Fatal(err)
	}
	tok := e.srv.opts.Signer.Token("io.github.test.feed")
	get := func(u string) int {
		return e.do("GET", "/api/proxy?url="+u, tv, nil, map[string]string{proxyTokenHeader: tok}).Code
	}
	if c := get("https://news.example.com/rss"); c != http.StatusForbidden {
		t.Fatalf("before the feed is configured: %d", c)
	}
	l := e.srv.opts.Layout.Get()
	l.Pages[0].Widgets = append(l.Pages[0].Widgets, layout.Instance{
		ID: "feed1", Widget: "io.github.test.feed", X: 20, Y: 0, W: 4, H: 3,
		Settings: map[string]any{"feeds": "https://news.example.com/rss\nhttps://blog.example.org/atom.xml"},
	})
	if _, err := e.srv.opts.Layout.Put(l); err != nil {
		t.Fatal(err)
	}
	for u, want := range map[string]int{
		"https://news.example.com/rss":   200,
		"https://blog.example.org/other": 200,
		"https://evil.example/x":         http.StatusForbidden,
	} {
		if c := get(u); c != want {
			t.Errorf("%s: %d, want %d", u, c, want)
		}
	}
}

func TestProxyRefusesPrivateAddresses(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("private upstream must not be reached")
	}))
	defer upstream.Close()
	reg, _ := widgets.OpenRegistry(t.TempDir())
	installTestWidget(t, reg, `"localhost.test"`)
	signer := widgets.NewSigner()
	p := &Proxy{Registry: reg, Signer: signer} // AllowPrivate false: production guard
	// Dial the upstream's loopback address directly through the guarded dialer.
	req := httptest.NewRequest("GET", "/api/proxy?url=https://localhost.test/", nil)
	req.Header.Set(proxyTokenHeader, signer.Token("io.github.test.weather"))
	_ = p.httpClient() // build the guarded client
	c := p.client.Transport.(*http.Transport)
	_, err := c.DialContext(req.Context(), "tcp", strings.TrimPrefix(upstream.URL, "http://"))
	if err == nil || !strings.Contains(err.Error(), "non-public") {
		t.Fatalf("dial to loopback: %v", err)
	}
}

func TestPublicIP(t *testing.T) {
	for ip, want := range map[string]bool{
		"8.8.8.8": true, "10.0.0.1": false, "192.168.1.1": false, "127.0.0.1": false,
		"169.254.169.254": false, "::1": false, "fd00::1": false, "2606:4700::1111": true,
	} {
		if got := publicIP(net.ParseIP(ip)); got != want {
			t.Errorf("publicIP(%s) = %v, want %v", ip, got, want)
		}
	}
}

func TestRemoteText(t *testing.T) {
	e := newEnv(t)
	send := func(remote string, body any) int {
		return e.do("POST", "/api/remote/text", remote, body, nil).Code
	}
	if c := send(tv, map[string]any{"text": "me@example.com"}); c != http.StatusNoContent {
		t.Fatalf("type: %d", c)
	}
	if c := send(tv, map[string]any{"text": "pässwörd 🔑", "key": "Enter"}); c != http.StatusNoContent {
		t.Fatalf("type with enter: %d", c)
	}
	if c := send(tv, map[string]any{"text": strings.Repeat("x", maxTypedText+1)}); c != http.StatusBadRequest {
		t.Fatalf("too long: %d", c)
	}
	if c := send(tv, map[string]any{"key": "Tab"}); c != http.StatusNoContent {
		t.Fatalf("key only: %d", c)
	}
	if c := send(tv, map[string]any{"key": "F12"}); c != http.StatusBadRequest {
		t.Fatalf("key outside the allowlist: %d", c)
	}
	if c := send(tv, map[string]any{"text": "a\nb"}); c != http.StatusBadRequest {
		t.Fatalf("control characters: %d", c)
	}
	// An unpaired browser on the LAN must not be able to type into the TV.
	if c := send(lan, map[string]any{"text": "x"}); c != http.StatusUnauthorized {
		t.Fatalf("unpaired LAN client: %d", c)
	}
	want := []string{"me@example.com", "pässwörd 🔑+Enter", "+Tab"}
	if fmt.Sprint(e.ctl.typed) != fmt.Sprint(want) {
		t.Fatalf("typed %q, want %q", e.ctl.typed, want)
	}
}

func TestScreen(t *testing.T) {
	e := newEnv(t)
	if rec := e.do("GET", "/api/screen", tv, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("screen view off: %d", rec.Code)
	}
	e.srv.opts.ScreenView = true
	rec := e.do("GET", "/api/screen", tv, nil, nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/jpeg" || !strings.HasPrefix(rec.Body.String(), "\xff\xd8") {
		t.Fatalf("screen: %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if rec.Header().Get("Cross-Origin-Resource-Policy") != "same-origin" || rec.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("the screen must not be readable by other origins")
	}
	if rec := e.do("GET", "/api/screen", "192.168.1.50:5000", nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unpaired LAN browser: %d", rec.Code)
	}
}

func TestRemoteHold(t *testing.T) {
	e := newEnv(t)
	for _, st := range []string{"down", "up"} {
		if rec := e.do("POST", "/api/remote", tv, map[string]any{"action": "right", "state": st}, nil); rec.Code != http.StatusNoContent {
			t.Fatalf("%s: %d %s", st, rec.Code, rec.Body)
		}
	}
	if rec := e.do("POST", "/api/remote", tv, map[string]any{"action": "right", "state": "sideways"}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad state: %d", rec.Code)
	}
	if got := strings.Join(e.ctl.edges, ","); got != "right:true,right:false" {
		t.Fatalf("edges: %s", got)
	}
}

func TestShowHideApps(t *testing.T) {
	e := newEnv(t)
	if rec := e.do("PUT", "/api/apps/netflix", tv, map[string]any{"hidden": true}, nil); rec.Code != 200 {
		t.Fatalf("hide: %d %s", rec.Code, rec.Body)
	}
	var vis, all []apps.App
	json.Unmarshal(e.do("GET", "/api/apps", tv, nil, nil).Body.Bytes(), &vis)
	json.Unmarshal(e.do("GET", "/api/apps?all=1", tv, nil, nil).Body.Bytes(), &all)
	if len(vis) != 3 || len(all) != 4 {
		t.Fatalf("visible %d, all %d", len(vis), len(all))
	}
	for _, a := range vis {
		if a.ID == "netflix" {
			t.Fatal("netflix still visible")
		}
	}
	if rec := e.do("PUT", "/api/apps/nope", tv, map[string]any{"hidden": true}, nil); rec.Code != 404 {
		t.Fatalf("unknown app: %d", rec.Code)
	}
	if rec := e.do("PUT", "/api/apps/netflix", tv, map[string]any{}, nil); rec.Code != 400 {
		t.Fatalf("missing hidden: %d", rec.Code)
	}
	if rec := e.do("PUT", "/api/apps/netflix", lan, map[string]any{"hidden": false}, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unpaired LAN: %d", rec.Code)
	}
}
