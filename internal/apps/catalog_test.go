package apps

import (
	"os"
	"path/filepath"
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
