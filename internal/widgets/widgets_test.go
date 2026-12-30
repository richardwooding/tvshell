package widgets

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const goodManifest = `{
  "id": "io.github.example.clock",
  "name": "Clock",
  "version": "1.2.0",
  "entry": "dist/index.js",
  "sizes": [{"w": 6, "h": 3}],
  "permissions": {"hosts": ["api.example.com", "*.tiles.example.org"]},
  "settings": {"type": "object", "properties": {"format24h": {"type": "boolean"}}}
}`

func TestManifestValidation(t *testing.T) {
	if _, err := ParseManifest([]byte(goodManifest)); err != nil {
		t.Fatal(err)
	}
	bad := map[string]string{
		"id":                `"id": "Clock"`,
		"builtin":           `"id": "builtin.clock"`,
		"version":           `"version": "1.2"`,
		"entry":             `"entry": "../evil.js"`,
		"abs":               `"entry": "/etc/passwd.js"`,
		"ext":               `"entry": "dist/index.html"`,
		"host":              `"permissions": {"hosts": ["10.0.0.1"]}`,
		"settings":          `"settings": {"type": "string"}`,
		"settingsHosts":     `"permissions": {"settingsHosts": ["feeds"]}`,
		"settingsHostsBool": `"permissions": {"settingsHosts": ["format24h"]}`,
	}
	for name, field := range bad {
		key := strings.SplitN(field, ":", 2)[0]
		var out []string
		for _, line := range strings.Split(goodManifest, "\n") {
			if strings.HasPrefix(strings.TrimSpace(line), key+":") {
				suffix := ""
				if strings.HasSuffix(strings.TrimSpace(line), ",") {
					suffix = ","
				}
				line = "  " + field + suffix
			}
			out = append(out, line)
		}
		if _, err := ParseManifest([]byte(strings.Join(out, "\n"))); err == nil {
			t.Errorf("%s: expected error", name)
		}
	}
}

func TestAllowsHost(t *testing.T) {
	m, _ := ParseManifest([]byte(goodManifest))
	for host, want := range map[string]bool{
		"api.example.com":        true,
		"API.example.com.":       true,
		"evil.com":               false,
		"a.tiles.example.org":    true,
		"tiles.example.org":      false,
		"api.example.com.evil.x": false,
	} {
		if got := m.AllowsHost(host); got != want {
			t.Errorf("AllowsHost(%q) = %v, want %v", host, got, want)
		}
	}
}

func TestLoadSignerKeepsTokensAcrossRestarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "widget-key")
	a, err := LoadSigner(path)
	if err != nil {
		t.Fatal(err)
	}
	tok := a.Token("io.github.example.clock")
	b, err := LoadSigner(path) // the daemon restarted
	if err != nil {
		t.Fatal(err)
	}
	if id, ok := b.Verify(tok); !ok || id != "io.github.example.clock" {
		t.Fatalf("token from before the restart: %q %v", id, ok)
	}
	if fi, _ := os.Stat(path); fi.Mode().Perm()&0o077 != 0 {
		t.Fatalf("key file is readable by others: %v", fi.Mode())
	}
	if _, ok := NewSigner().Verify(tok); ok {
		t.Fatal("a different key must not verify the token")
	}
}

func TestURLHosts(t *testing.T) {
	got := URLHosts("https://Feeds.Example.com/a.xml\n  webcal://cal.example.org/x.ics http://plain.example.net/\nhttps://10.0.0.1/x https://a.example.com:8443/ junk")
	want := []string{"feeds.example.com", "cal.example.org"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("URLHosts = %v, want %v", got, want)
	}
}

func TestParseRef(t *testing.T) {
	cases := map[string]Ref{
		"alice/weather":                           {Owner: "alice", Repo: "weather"},
		"github.com/alice/weather@v1.0.0":         {Owner: "alice", Repo: "weather", Tag: "v1.0.0"},
		"https://github.com/alice/weather@latest": {Owner: "alice", Repo: "weather"},
	}
	for in, want := range cases {
		got, err := ParseRef(in)
		if err != nil || got != want {
			t.Errorf("ParseRef(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"alice", "a/b/c", "alice/we ather", "alice/weather@v1/../x"} {
		if _, err := ParseRef(in); err == nil {
			t.Errorf("ParseRef(%q): expected error", in)
		}
	}
}

func makeZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	zw.Close()
	return buf.Bytes()
}

func fakeGitHub(t *testing.T, bundle []byte, sum string) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/repos/alice/clock/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v1.2.0","assets":[
			{"name":"widget.zip","browser_download_url":"%[1]s/dl/widget.zip"},
			{"name":"widget.zip.sha256","browser_download_url":"%[1]s/dl/widget.zip.sha256"}]}`, srv.URL)
	})
	mux.HandleFunc("/dl/widget.zip", func(w http.ResponseWriter, r *http.Request) { w.Write(bundle) })
	mux.HandleFunc("/dl/widget.zip.sha256", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  widget.zip\n", sum)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestInstallFromGitHub(t *testing.T) {
	bundle := makeZip(t, map[string]string{
		ManifestFile:    goodManifest,
		"dist/index.js": "export default {}",
	})
	sum := sha256.Sum256(bundle)
	srv := fakeGitHub(t, bundle, hex.EncodeToString(sum[:]))

	dir := t.TempDir()
	reg, err := OpenRegistry(dir)
	if err != nil {
		t.Fatal(err)
	}
	reg.APIBase = srv.URL
	it, err := reg.Install(context.Background(), Ref{Owner: "alice", Repo: "clock"})
	if err != nil {
		t.Fatal(err)
	}
	if it.Manifest.ID != "io.github.example.clock" || it.Source != "github.com/alice/clock@v1.2.0" {
		t.Fatalf("installed %+v", it)
	}
	d, _ := reg.Dir(it.Manifest.ID)
	if _, err := os.Stat(filepath.Join(d, "dist", "index.js")); err != nil {
		t.Fatal("entry not unpacked")
	}
	// Survives reopen.
	reg2, _ := OpenRegistry(dir)
	if _, ok := reg2.Get(it.Manifest.ID); !ok {
		t.Fatal("registry not persisted")
	}
	reg2.APIBase = srv.URL
	tag, err := reg2.LatestTag(context.Background(), it.Manifest.ID)
	if err != nil || tag != "v1.2.0" {
		t.Fatalf("LatestTag = %q, %v", tag, err)
	}
	if err := reg2.Remove(it.Manifest.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(d); !os.IsNotExist(err) {
		t.Fatal("files not removed")
	}
}

func TestInstallRejectsBadChecksum(t *testing.T) {
	bundle := makeZip(t, map[string]string{ManifestFile: goodManifest, "dist/index.js": ""})
	srv := fakeGitHub(t, bundle, strings.Repeat("0", 64))
	reg, _ := OpenRegistry(t.TempDir())
	reg.APIBase = srv.URL
	if _, err := reg.Install(context.Background(), Ref{Owner: "alice", Repo: "clock"}); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("expected checksum error, got %v", err)
	}
}

func TestInstallZipRejectsTraversal(t *testing.T) {
	reg, _ := OpenRegistry(t.TempDir())
	bundle := makeZip(t, map[string]string{ManifestFile: goodManifest, "dist/index.js": "", "../escape.txt": "x"})
	if _, err := reg.InstallZip(bundle, "local:test", ""); err == nil {
		t.Fatal("expected traversal to be rejected")
	}
}

func TestInstallZipRequiresEntry(t *testing.T) {
	reg, _ := OpenRegistry(t.TempDir())
	bundle := makeZip(t, map[string]string{ManifestFile: goodManifest})
	if _, err := reg.InstallZip(bundle, "local:test", ""); err == nil {
		t.Fatal("expected missing entry error")
	}
}

func TestSigner(t *testing.T) {
	s := NewSigner()
	tok := s.Token("io.github.a.b")
	if id, ok := s.Verify(tok); !ok || id != "io.github.a.b" {
		t.Fatalf("Verify(%q) = %q, %v", tok, id, ok)
	}
	forged := "io.github.evil.x~" + strings.SplitN(tok, "~", 2)[1]
	if _, ok := s.Verify(forged); ok {
		t.Fatal("forged token accepted")
	}
	if _, ok := NewSigner().Verify(tok); ok {
		t.Fatal("token from another key accepted")
	}
}
