package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

var quietLog = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestVersions(t *testing.T) {
	for _, s := range []string{"0.2.7", "v0.2.7", " 1.10.0 "} {
		if _, err := ParseVersion(s); err != nil {
			t.Errorf("ParseVersion(%q): %v", s, err)
		}
	}
	for _, s := range []string{"dev", "0.2.8-dev", "0.2", "1.2.3.4", "v1.2.x", ""} {
		if !IsDev(s) {
			t.Errorf("%q should not be a release version", s)
		}
	}
	a, _ := ParseVersion("0.2.10")
	b, _ := ParseVersion("0.2.9")
	if a.Compare(b) != 1 || b.Compare(a) != -1 || a.Compare(a) != 0 {
		t.Fatal("compare: 0.2.10 must be newer than 0.2.9")
	}
	if AssetName(a, "arm64") != "tvshell_0.2.10_linux_arm64.deb" {
		t.Fatal(AssetName(a, "arm64"))
	}
}

// fakeGitHub serves releases/latest for the Updater and release downloads
// for the Applier.
type fakeGitHub struct {
	latest  string // tag
	debs    map[string][]byte
	corrupt bool // serve a package that doesn't match its checksum
	srv     *httptest.Server
}

func newFakeGitHub(t *testing.T, latest string) *fakeGitHub {
	f := &fakeGitHub{latest: latest, debs: map[string][]byte{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/repos/"+Repo+"/releases/latest":
			v, _ := ParseVersion(f.latest)
			json.NewEncoder(w).Encode(map[string]any{
				"tag_name": f.latest, "body": "Notes for " + f.latest, "html_url": "https://example/" + f.latest,
				"published_at": time.Date(2026, 12, 31, 10, 0, 0, 0, time.UTC),
				"assets":       []map[string]string{{"name": AssetName(v, "arm64")}, {"name": "checksums.txt"}},
			})
		case strings.HasPrefix(r.URL.Path, "/dl/"):
			parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/dl/"), "/") // vX/name
			v, _ := ParseVersion(parts[0])
			name := AssetName(v, "arm64")
			deb, ok := f.debs[v.String()]
			if !ok {
				http.NotFound(w, r)
				return
			}
			if parts[1] == "checksums.txt" {
				sum := sha256.Sum256(deb)
				fmt.Fprintf(w, "%s  %s\n%s  other.tar.gz\n", hex.EncodeToString(sum[:]), name, strings.Repeat("0", 64))
				return
			}
			if parts[1] != name {
				http.NotFound(w, r)
				return
			}
			if f.corrupt {
				w.Write(append([]byte("tampered "), deb...))
				return
			}
			w.Write(deb)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func newUpdater(t *testing.T, gh *fakeGitHub, current string) (*Updater, string) {
	t.Helper()
	dir := t.TempDir()
	unit := filepath.Join(dir, "tvshell-update.service")
	os.WriteFile(unit, nil, 0o644)
	u := NewUpdater(Options{
		Current: current, StateDir: filepath.Join(dir, "state"), APIBase: gh.srv.URL + "/api",
		StatusDir: filepath.Join(dir, "status"), ServiceUnit: unit, Arch: "arm64", Log: quietLog,
	})
	return u, dir
}

func TestUpdaterOffersNewerRelease(t *testing.T) {
	gh := newFakeGitHub(t, "v0.2.9")
	u, dir := newUpdater(t, gh, "0.2.8")
	if st := u.Status(); st.Available || st.Latest != nil || !st.Supported || st.Dev {
		t.Fatalf("before checking: %+v", st)
	}
	if err := u.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	st := u.Status()
	if !st.Available || st.Latest.Version != "0.2.9" || st.Latest.Notes != "Notes for v0.2.9" || st.LastCheck == nil {
		t.Fatalf("after check: %+v", st)
	}
	if err := u.Install("0.3.0"); err != ErrNotAvailable {
		t.Fatalf("install of another version: %v", err)
	}
	if err := u.Install("0.2.9"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(filepath.Join(dir, "state", RequestFile))
	if err != nil {
		t.Fatal(err)
	}
	var req Request
	if json.Unmarshal(b, &req) != nil || req.Version != "0.2.9" {
		t.Fatalf("request: %s", b)
	}
	if st := u.Status(); st.Requested != "0.2.9" {
		t.Fatalf("requested: %+v", st)
	}
}

func TestUpdaterNothingNewer(t *testing.T) {
	gh := newFakeGitHub(t, "v0.2.8")
	u, _ := newUpdater(t, gh, "0.2.8")
	u.Check(context.Background())
	if st := u.Status(); st.Available {
		t.Fatal("same version offered as an update")
	}
	if err := u.Install("0.2.8"); err == nil {
		t.Fatal("installed the running version")
	}
}

func TestUpdaterDevBuildsDontUpdate(t *testing.T) {
	gh := newFakeGitHub(t, "v0.2.9")
	u, _ := newUpdater(t, gh, "0.2.8-dev")
	u.Check(context.Background())
	st := u.Status()
	if !st.Dev || st.Available || st.Latest == nil {
		t.Fatalf("dev build: %+v", st)
	}
	if err := u.Install("0.2.9"); err == nil || !strings.Contains(err.Error(), "development build") {
		t.Fatalf("dev install: %v", err)
	}
}

func TestUpdaterUnsupportedWithoutService(t *testing.T) {
	gh := newFakeGitHub(t, "v0.2.9")
	u, dir := newUpdater(t, gh, "0.2.8")
	os.Remove(filepath.Join(dir, "tvshell-update.service"))
	u.Check(context.Background())
	if st := u.Status(); st.Supported {
		t.Fatal("supported without the service")
	}
	if err := u.Install("0.2.9"); err == nil {
		t.Fatal("installed without the service")
	}
}

func TestUpdaterAutoSettingPersists(t *testing.T) {
	gh := newFakeGitHub(t, "v0.2.9")
	u, dir := newUpdater(t, gh, "0.2.8")
	if err := u.SetAuto(true); err != nil {
		t.Fatal(err)
	}
	u2 := NewUpdater(Options{Current: "0.2.8", StateDir: filepath.Join(dir, "state"), Log: quietLog})
	if !u2.Status().Auto {
		t.Fatal("auto not kept across restarts")
	}
}

func TestUpdaterRefusesWhileInstalling(t *testing.T) {
	gh := newFakeGitHub(t, "v0.2.9")
	u, dir := newUpdater(t, gh, "0.2.8")
	u.Check(context.Background())
	os.MkdirAll(filepath.Join(dir, "status"), 0o755)
	b, _ := json.Marshal(InstallStatus{State: StateInstalling, Version: "0.2.9", At: time.Now()})
	os.WriteFile(filepath.Join(dir, "status", "status.json"), b, 0o644)
	if err := u.Install("0.2.9"); err == nil {
		t.Fatal("second install while one is running")
	}
	if st := u.Status(); st.Install == nil || st.Install.State != StateInstalling {
		t.Fatalf("install status not reported: %+v", st)
	}
}

// --- Applier ----------------------------------------------------------------

type fakeSystem struct {
	mu        sync.Mutex
	installed string
	debFields map[string]string // overrides for dpkg-deb -f
	installs  []string          // "path" or "path (downgrade)"
	aptFails  bool
}

func (s *fakeSystem) run(_ context.Context, name string, args ...string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	switch name {
	case "dpkg-query":
		return []byte(s.installed), nil
	case "dpkg-deb":
		b, err := os.ReadFile(args[1])
		if err != nil {
			return nil, err
		}
		// Fake packages hold their version as text.
		f := map[string]string{"Package": "tvshell", "Version": strings.TrimPrefix(string(b), "deb "), "Architecture": "arm64"}
		for k, v := range s.debFields {
			f[k] = v
		}
		return []byte(fmt.Sprintf("Package: %s\nVersion: %s\nArchitecture: %s\n", f["Package"], f["Version"], f["Architecture"])), nil
	case "apt-get":
		path := args[len(args)-1]
		b, _ := os.ReadFile(path)
		entry := path
		if strings.Contains(strings.Join(args, " "), "--allow-downgrades") {
			entry += " (downgrade)"
		}
		s.installs = append(s.installs, entry)
		if s.aptFails {
			return []byte("E: broken"), fmt.Errorf("exit status 100")
		}
		s.installed = strings.TrimPrefix(string(b), "deb ")
		return nil, nil
	}
	return nil, fmt.Errorf("unexpected command %s", name)
}

// newApplier wires an Applier to the fake GitHub, a fake dpkg/apt, and a
// fake tvshelld whose health follows healthy().
func newApplier(t *testing.T, gh *fakeGitHub, sys *fakeSystem, healthy func(installed string) bool) (*Applier, string) {
	t.Helper()
	dir := t.TempDir()
	tv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sys.mu.Lock()
		v := sys.installed
		sys.mu.Unlock()
		if !healthy(v) {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"version": v, "shellReadyAt": time.Now().UnixMilli()})
	}))
	t.Cleanup(tv.Close)
	a := &Applier{
		RequestPath: filepath.Join(dir, "state", RequestFile), WorkDir: filepath.Join(dir, "work"),
		DownloadBase: gh.srv.URL + "/dl", Client: gh.srv.Client(), Arch: "arm64",
		HealthURL: tv.URL, HealthTimeout: 3 * time.Second, Run: sys.run,
		Free: func(string) (uint64, error) { return 1 << 40, nil }, Log: quietLog, Now: time.Now,
	}
	return a, dir
}

func request(t *testing.T, a *Applier, version string) {
	t.Helper()
	b, _ := json.Marshal(Request{Version: version})
	if err := writeFileAtomic(a.RequestPath, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func lastStatus(t *testing.T, a *Applier) InstallStatus {
	t.Helper()
	var s InstallStatus
	b, err := os.ReadFile(filepath.Join(a.WorkDir, "status.json"))
	if err != nil || json.Unmarshal(b, &s) != nil {
		t.Fatalf("status: %v %s", err, b)
	}
	return s
}

func pkg(v string) []byte { return []byte("deb " + v) }

func TestApplyInstallsVerifiedUpdate(t *testing.T) {
	gh := newFakeGitHub(t, "v0.2.9")
	gh.debs["0.2.8"], gh.debs["0.2.9"] = pkg("0.2.8"), pkg("0.2.9")
	sys := &fakeSystem{installed: "0.2.8"}
	a, _ := newApplier(t, gh, sys, func(string) bool { return true })
	request(t, a, "0.2.9")
	if err := a.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s := lastStatus(t, a); s.State != StateDone || s.Version != "0.2.9" || s.From != "0.2.8" {
		t.Fatalf("status %+v", s)
	}
	if sys.installed != "0.2.9" || len(sys.installs) != 1 {
		t.Fatalf("installs %v", sys.installs)
	}
	if _, err := os.Stat(a.RequestPath); !os.IsNotExist(err) {
		t.Fatal("request not removed")
	}
	if left, _ := filepath.Glob(filepath.Join(a.WorkDir, "*.deb*")); len(left) != 0 {
		t.Fatalf("downloads left behind: %v", left)
	}
}

func TestApplyRollsBackWhenHomeScreenDoesntReturn(t *testing.T) {
	gh := newFakeGitHub(t, "v0.2.9")
	gh.debs["0.2.8"], gh.debs["0.2.9"] = pkg("0.2.8"), pkg("0.2.9")
	sys := &fakeSystem{installed: "0.2.8"}
	a, _ := newApplier(t, gh, sys, func(v string) bool { return v != "0.2.9" }) // 0.2.9 is broken
	request(t, a, "0.2.9")
	if err := a.Apply(context.Background()); err == nil {
		t.Fatal("broken update reported success")
	}
	s := lastStatus(t, a)
	if s.State != StateRolledBack || !strings.Contains(s.Message, "0.2.8 was put back") {
		t.Fatalf("status %+v", s)
	}
	if sys.installed != "0.2.8" || len(sys.installs) != 2 || !strings.HasSuffix(sys.installs[1], "(downgrade)") {
		t.Fatalf("installs %v, installed %s", sys.installs, sys.installed)
	}
}

func TestApplyRejectsBadPackages(t *testing.T) {
	cases := map[string]func(gh *fakeGitHub, sys *fakeSystem){
		"checksum mismatch": func(gh *fakeGitHub, _ *fakeSystem) { gh.corrupt = true },
		"not tvshell":       func(_ *fakeGitHub, sys *fakeSystem) { sys.debFields = map[string]string{"Package": "evil"} },
		"wrong arch":        func(_ *fakeGitHub, sys *fakeSystem) { sys.debFields = map[string]string{"Architecture": "amd64"} },
		"wrong version":     func(_ *fakeGitHub, sys *fakeSystem) { sys.debFields = map[string]string{"Version": "9.9.9"} },
		"no such release":   func(gh *fakeGitHub, _ *fakeSystem) { delete(gh.debs, "0.2.9") },
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			gh := newFakeGitHub(t, "v0.2.9")
			gh.debs["0.2.8"], gh.debs["0.2.9"] = pkg("0.2.8"), pkg("0.2.9")
			sys := &fakeSystem{installed: "0.2.8"}
			setup(gh, sys)
			a, _ := newApplier(t, gh, sys, func(string) bool { return true })
			request(t, a, "0.2.9")
			if err := a.Apply(context.Background()); err == nil {
				t.Fatal("bad package installed")
			}
			if len(sys.installs) != 0 {
				t.Fatalf("apt-get ran: %v", sys.installs)
			}
			if s := lastStatus(t, a); s.State != StateFailed {
				t.Fatalf("status %+v", s)
			}
		})
	}
}

func TestApplyRejectsBadRequests(t *testing.T) {
	gh := newFakeGitHub(t, "v0.2.9")
	gh.debs["0.2.8"], gh.debs["0.2.9"] = pkg("0.2.8"), pkg("0.2.9")
	for name, write := range map[string]func(a *Applier){
		"not a version": func(a *Applier) { request(t, a, "../../etc/passwd") },
		"older":         func(a *Applier) { request(t, a, "0.2.7") },
		"same":          func(a *Applier) { request(t, a, "0.2.8") },
		"symlink": func(a *Applier) {
			os.MkdirAll(filepath.Dir(a.RequestPath), 0o755)
			target := filepath.Join(filepath.Dir(a.RequestPath), "real.json")
			b, _ := json.Marshal(Request{Version: "0.2.9"})
			os.WriteFile(target, b, 0o644)
			os.Symlink(target, a.RequestPath)
		},
	} {
		t.Run(name, func(t *testing.T) {
			sys := &fakeSystem{installed: "0.2.8"}
			a, _ := newApplier(t, gh, sys, func(string) bool { return true })
			write(a)
			if err := a.Apply(context.Background()); err == nil {
				t.Fatal("bad request accepted")
			}
			if len(sys.installs) != 0 {
				t.Fatalf("apt-get ran: %v", sys.installs)
			}
			if _, err := os.Lstat(a.RequestPath); !os.IsNotExist(err) {
				t.Fatal("bad request left in place (would re-trigger)")
			}
		})
	}
}

func TestApplyNoRequestIsANoOp(t *testing.T) {
	gh := newFakeGitHub(t, "v0.2.9")
	sys := &fakeSystem{installed: "0.2.8"}
	a, _ := newApplier(t, gh, sys, func(string) bool { return true })
	if err := a.Apply(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(a.WorkDir, "status.json")); !os.IsNotExist(err) {
		t.Fatal("status written with no request")
	}
}

func TestApplyAptFailureIsReported(t *testing.T) {
	gh := newFakeGitHub(t, "v0.2.9")
	gh.debs["0.2.8"], gh.debs["0.2.9"] = pkg("0.2.8"), pkg("0.2.9")
	sys := &fakeSystem{installed: "0.2.8", aptFails: true}
	a, _ := newApplier(t, gh, sys, func(string) bool { return true })
	request(t, a, "0.2.9")
	if err := a.Apply(context.Background()); err == nil {
		t.Fatal("apt failure reported as success")
	}
	if s := lastStatus(t, a); s.State != StateFailed || !strings.Contains(s.Message, "E: broken") {
		t.Fatalf("status %+v", s)
	}
}
