package apps

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultCatalogValid(t *testing.T) {
	c, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"youtube", "netflix", "disneyplus", "primevideo"} {
		if _, ok := c.Get(id); !ok {
			t.Errorf("missing built-in app %s", id)
		}
	}
}

func TestUserOverrides(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "apps.yaml")
	os.WriteFile(p, []byte(`apps:
  - id: netflix
    name: Netflix
    url: https://www.netflix.com/browse
    hidden: true
  - id: plex
    name: Plex
    url: https://app.plex.tv/desktop
`), 0o644)
	c, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	vis := c.Visible()
	for _, a := range vis {
		if a.ID == "netflix" {
			t.Fatal("netflix should be hidden")
		}
	}
	if vis[len(vis)-1].ID != "plex" {
		t.Fatalf("plex should be appended, got %v", vis)
	}
}

func TestValidation(t *testing.T) {
	bad := []string{
		"apps:\n  - {id: 'Bad ID', name: x, url: https://x.y}\n",
		"apps:\n  - {id: ok, name: x, url: 'file:///etc/passwd'}\n",
		"apps:\n  - {id: ok, name: x, url: https://x.y, keys: {warp: Enter}}\n",
		"apps:\n  - {id: ok, url: https://x.y}\n",
	}
	for _, b := range bad {
		if _, err := Parse([]byte(b)); err == nil {
			t.Errorf("expected error for %q", b)
		}
	}
}

func ids(as []App) []string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = a.ID
	}
	return out
}

func TestShowHideFromAdmin(t *testing.T) {
	dir := t.TempDir()
	yml := filepath.Join(dir, "apps.yaml")
	// apps.yaml hides Netflix by hand; the admin can still show it.
	os.WriteFile(yml, []byte("apps:\n  - {id: netflix, name: Netflix, url: 'https://www.netflix.com/browse', hidden: true}\n"), 0o644)
	shown := filepath.Join(dir, "apps-shown.json")
	c, err := Load(yml)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.UseShownFile(shown); err != nil {
		t.Fatal(err)
	}
	if err := c.SetHidden("disneyplus", true); err != nil {
		t.Fatal(err)
	}
	if err := c.SetHidden("netflix", false); err != nil {
		t.Fatal(err)
	}
	want := "[youtube netflix primevideo]"
	if got := fmt.Sprint(ids(c.Visible())); got != want {
		t.Fatalf("visible %s, want %s", got, want)
	}
	if a, _ := c.Get("disneyplus"); !a.Hidden {
		t.Fatal("Get should report disneyplus hidden")
	}
	if len(c.All()) != 4 {
		t.Fatalf("All should keep hidden apps: %v", ids(c.All()))
	}
	// Kept across restarts; apps.yaml untouched.
	c2, _ := Load(yml)
	if err := c2.UseShownFile(shown); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprint(ids(c2.Visible())); got != want {
		t.Fatalf("after reload visible %s, want %s", got, want)
	}
	if b, _ := os.ReadFile(yml); !strings.Contains(string(b), "hidden: true") {
		t.Fatal("apps.yaml was rewritten")
	}
	if err := c.SetHidden("nope", true); !errors.Is(err, ErrUnknownApp) {
		t.Fatalf("unknown app: %v", err)
	}
}

func TestShownFileDamaged(t *testing.T) {
	p := filepath.Join(t.TempDir(), "apps-shown.json")
	os.WriteFile(p, []byte("{not json"), 0o644)
	c, _ := Load("")
	if err := c.UseShownFile(p); err == nil {
		t.Fatal("expected an error")
	}
	if len(c.Visible()) != 4 {
		t.Fatal("a damaged file must leave every app showing")
	}
}
