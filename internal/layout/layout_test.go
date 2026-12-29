package layout

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDefaultIsValid(t *testing.T) {
	if err := Default().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestValidateRejects(t *testing.T) {
	cases := map[string]func(l *Layout){
		"overlap": func(l *Layout) {
			l.Pages[0].Widgets = append(l.Pages[0].Widgets, Instance{ID: "x", Widget: "builtin:clock", X: 2, Y: 2, W: 2, H: 2})
		},
		"out of bounds": func(l *Layout) { l.Pages[0].Widgets[0].X = 20 },
		"duplicate id": func(l *Layout) {
			l.Pages[0].Widgets[1].ID = l.Pages[0].Widgets[0].ID
		},
		"bad wallpaper": func(l *Layout) { l.Wallpaper = Wallpaper{Kind: "video"} },
		"no pages":      func(l *Layout) { l.Pages = nil },
		"bad grid":      func(l *Layout) { l.Grid.Columns = 1000 },
		"bad page id":   func(l *Layout) { l.Pages[0].ID = "../etc" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			l := Default()
			mutate(l)
			if err := l.Validate(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}

func TestStoreCreatesDefaultAndSaves(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sub", "layout.json")
	s, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(p); err != nil {
		t.Fatal("default layout not written")
	}
	l := s.Get()
	l.Pages[0].Name = "Living room"
	saved, err := s.Put(l)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Revision != 1 {
		t.Fatalf("revision = %d, want 1", saved.Revision)
	}
	// Stale write.
	if _, err := s.Put(l); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	// Reopen from disk.
	s2, err := Open(p)
	if err != nil {
		t.Fatal(err)
	}
	if got := s2.Get().Pages[0].Name; got != "Living room" {
		t.Fatalf("reloaded name = %q", got)
	}
}

func TestGetReturnsCopy(t *testing.T) {
	s, _ := Open(filepath.Join(t.TempDir(), "l.json"))
	s.Get().Pages[0].Name = "mutated"
	if s.Get().Pages[0].Name == "mutated" {
		t.Fatal("Get must return a copy")
	}
}

func TestDecodeVersionChecks(t *testing.T) {
	if _, err := Decode([]byte(`{"version": 99}`)); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("got %v", err)
	}
	if _, err := Decode([]byte(`{"version": 0}`)); err == nil {
		t.Fatal("expected error")
	}
}
