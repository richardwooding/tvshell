package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// pairBrowser pairs a LAN browser with the given User-Agent and returns its
// Cookie header value.
func (e *env) pairBrowser(t *testing.T, ua string) string {
	t.Helper()
	pin := e.pair.Start()
	rec := e.do("POST", "/api/pair/confirm", lan, map[string]string{"pin": pin}, map[string]string{"User-Agent": ua})
	if rec.Code != 200 {
		t.Fatalf("confirm: %d %s", rec.Code, rec.Body)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie {
			return sessionCookie + "=" + c.Value
		}
	}
	t.Fatal("no session cookie")
	return ""
}

func (e *env) devices(t *testing.T, cookie string) []Device {
	t.Helper()
	rec := e.do("GET", "/api/devices", lan, nil, map[string]string{"Cookie": cookie})
	if rec.Code != 200 {
		t.Fatalf("devices: %d %s", rec.Code, rec.Body)
	}
	var d []Device
	if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func clearsCookie(rec interface{ Result() *http.Response }) bool {
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookie && c.MaxAge < 0 {
			return true
		}
	}
	return false
}

const (
	iphoneUA = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1"
	macUA    = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"
)

func TestDevicesListAndForgetOne(t *testing.T) {
	e := newEnv(t)
	phone := e.pairBrowser(t, iphoneUA)
	laptop := e.pairBrowser(t, macUA)

	d := e.devices(t, laptop)
	if len(d) != 2 {
		t.Fatalf("want 2 devices, got %+v", d)
	}
	var phoneID string
	for _, x := range d {
		switch x.Name {
		case "iPhone · Safari":
			phoneID = x.ID
			if x.Current {
				t.Error("phone marked as the current browser")
			}
		case "Mac · Chrome":
			if !x.Current {
				t.Error("laptop should be the current browser")
			}
		default:
			t.Errorf("unexpected name %q", x.Name)
		}
	}
	// IDs never reveal the token.
	if phoneID == "" || len(phoneID) != 12 || strings.Contains(phone, phoneID) {
		t.Fatalf("bad id %q", phoneID)
	}

	if rec := e.do("DELETE", "/api/devices/"+phoneID, lan, nil, map[string]string{"Cookie": laptop}); rec.Code != http.StatusNoContent {
		t.Fatalf("forget: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("GET", "/api/state", lan, nil, map[string]string{"Cookie": phone}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("forgotten phone still works: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/state", lan, nil, map[string]string{"Cookie": laptop}); rec.Code != 200 {
		t.Fatalf("laptop lost access: %d", rec.Code)
	}
	if rec := e.do("DELETE", "/api/devices/"+phoneID, lan, nil, map[string]string{"Cookie": laptop}); rec.Code != http.StatusNotFound {
		t.Fatalf("forget twice: %d", rec.Code)
	}
}

func TestDevicesNeedPairing(t *testing.T) {
	e := newEnv(t)
	e.pairBrowser(t, iphoneUA)
	if rec := e.do("GET", "/api/devices", lan, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unpaired list: %d", rec.Code)
	}
	if rec := e.do("DELETE", "/api/devices", lan, nil, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unpaired forget all: %d", rec.Code)
	}
	// The TV itself (loopback) may manage devices.
	if rec := e.do("GET", "/api/devices", tv, nil, nil); rec.Code != 200 {
		t.Fatalf("tv list: %d", rec.Code)
	}
}

func TestForgetAllDevices(t *testing.T) {
	e := newEnv(t)
	phone := e.pairBrowser(t, iphoneUA)
	laptop := e.pairBrowser(t, macUA)
	rec := e.do("DELETE", "/api/devices", lan, nil, map[string]string{"Cookie": laptop})
	if rec.Code != http.StatusNoContent || !clearsCookie(rec) {
		t.Fatalf("forget all: %d, clears cookie %v", rec.Code, clearsCookie(rec))
	}
	for _, c := range []string{phone, laptop} {
		if rec := e.do("GET", "/api/state", lan, nil, map[string]string{"Cookie": c}); rec.Code != http.StatusUnauthorized {
			t.Fatalf("still paired after forget all: %d", rec.Code)
		}
	}
}

func TestSignOut(t *testing.T) {
	e := newEnv(t)
	phone := e.pairBrowser(t, iphoneUA)
	laptop := e.pairBrowser(t, macUA)

	var st struct{ Paired, SignedIn bool }
	json.Unmarshal(e.do("GET", "/api/pair/status", lan, nil, map[string]string{"Cookie": phone}).Body.Bytes(), &st)
	if !st.Paired || !st.SignedIn {
		t.Fatalf("status before sign out: %+v", st)
	}
	rec := e.do("POST", "/api/pair/signout", lan, nil, map[string]string{"Cookie": phone})
	if rec.Code != http.StatusNoContent || !clearsCookie(rec) {
		t.Fatalf("sign out: %d, clears cookie %v", rec.Code, clearsCookie(rec))
	}
	if rec := e.do("GET", "/api/state", lan, nil, map[string]string{"Cookie": phone}); rec.Code != http.StatusUnauthorized {
		t.Fatalf("signed-out phone still works: %d", rec.Code)
	}
	if rec := e.do("GET", "/api/state", lan, nil, map[string]string{"Cookie": laptop}); rec.Code != 200 {
		t.Fatalf("sign out affected another browser: %d", rec.Code)
	}
	// The TV has no session to sign out of.
	json.Unmarshal(e.do("GET", "/api/pair/status", tv, nil, nil).Body.Bytes(), &st)
	if !st.Paired || st.SignedIn {
		t.Fatalf("tv status: %+v", st)
	}
	// Cross-site pages can't sign a browser out (CSRF header required).
	if rec := e.do("POST", "/api/pair/signout", lan, nil, map[string]string{"Cookie": laptop, "X-Tvshell-Client": ""}); rec.Code != http.StatusForbidden {
		t.Fatalf("sign out without client header: %d", rec.Code)
	}
}

func TestSessionsFileFromOlderVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	if err := os.WriteFile(path, []byte(`{"abc123":"2026-01-02T03:04:05Z"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := NewPairing(path)
	if err != nil {
		t.Fatal(err)
	}
	if !p.Valid("abc123") {
		t.Fatal("old session lost")
	}
	d := p.Devices("")
	if len(d) != 1 || d[0].Name != "Browser" || !d[0].Created.Equal(time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)) {
		t.Fatalf("migrated device: %+v", d)
	}
	// Named the next time that browser is seen.
	p.NameIfUnknown("abc123", "iPhone · Safari")
	if d := p.Devices(""); d[0].Name != "iPhone · Safari" {
		t.Fatalf("not named on next use: %+v", d)
	}
	p.NameIfUnknown("abc123", "Mac · Chrome") // never renamed once known
	if d := p.Devices(""); d[0].Name != "iPhone · Safari" {
		t.Fatalf("renamed: %+v", d)
	}
	// Pairing another browser writes the file in the new format; both
	// sessions survive a reload.
	tok, err := p.Confirm(p.Start(), "Mac · Chrome")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), `"created"`) {
		t.Fatalf("not rewritten in the new format: %s", b)
	}
	p2, err := NewPairing(path)
	if err != nil || !p2.Valid("abc123") || !p2.Valid(tok) {
		t.Fatalf("reload: %v", err)
	}
}

func TestLastSeenIsThrottled(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sessions.json")
	p, _ := NewPairing(path)
	clock := time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC)
	p.now = func() time.Time { return clock }
	tok, err := p.Confirm(p.Start(), "Mac · Chrome")
	if err != nil {
		t.Fatal(err)
	}
	stat := func() time.Time { fi, _ := os.Stat(path); return fi.ModTime() }
	written := stat()
	time.Sleep(20 * time.Millisecond)
	clock = clock.Add(2 * time.Minute) // seen again, but under lastSeenEvery
	p.Valid(tok)
	if !stat().Equal(written) {
		t.Fatal("sessions written on every request")
	}
	if got := p.Devices(tok)[0].LastSeen; !got.Equal(clock) {
		t.Fatalf("last seen in memory = %v, want %v", got, clock)
	}
	clock = clock.Add(lastSeenEvery)
	p.Valid(tok)
	if stat().Equal(written) {
		t.Fatal("last seen never written")
	}
}

func TestBrowserName(t *testing.T) {
	for ua, want := range map[string]string{
		iphoneUA: "iPhone · Safari",
		macUA:    "Mac · Chrome",
		"Mozilla/5.0 (Linux; Android 15; Pixel 9) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0 Mobile Safari/537.36":              "Android · Chrome",
		"Mozilla/5.0 (Linux; Android 14; SM-X910) AppleWebKit/537.36 (KHTML, like Gecko) SamsungBrowser/27.0 Chrome/125.0 Safari/537.36": "Android tablet · Samsung Internet",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0 Safari/537.36 Edg/143.0":          "Windows PC · Edge",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 14.7; rv:134.0) Gecko/20100101 Firefox/134.0":                                            "Mac · Firefox",
		"Mozilla/5.0 (iPad; CPU OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/131.0 Mobile/15E148 Safari/604.1":  "iPad · Chrome",
		"curl/8.7.1": "Browser",
		"":           "Browser",
	} {
		if got := browserName(ua); got != want {
			t.Errorf("browserName(%q) = %q, want %q", ua, got, want)
		}
	}
}
