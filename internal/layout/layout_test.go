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

func TestAutoAdvance(t *testing.T) {
	l := Default()
	if l.AutoAdvance != nil {
		t.Fatal("off by default")
	}
	l.AutoAdvance = &AutoAdvance{IdleSeconds: 120, PageSeconds: 30}
	if err := l.Validate(); err != nil {
		t.Fatal(err)
	}
	for _, a := range []AutoAdvance{
		{IdleSeconds: 29, PageSeconds: 30},
		{IdleSeconds: 3601, PageSeconds: 30},
		{IdleSeconds: 120, PageSeconds: 4},
		{IdleSeconds: 120, PageSeconds: 3601},
	} {
		l.AutoAdvance = &a
		if err := l.Validate(); err == nil {
			t.Errorf("%+v should be rejected", a)
		}
	}

	s, err := Open(filepath.Join(t.TempDir(), "layout.json"))
	if err != nil {
		t.Fatal(err)
	}
	l = s.Get()
	l.AutoAdvance = &AutoAdvance{IdleSeconds: 60, PageSeconds: 10}
	if _, err := s.Put(l); err != nil {
		t.Fatal(err)
	}
	got := s.Get()
	if got.AutoAdvance == nil || *got.AutoAdvance != (AutoAdvance{IdleSeconds: 60, PageSeconds: 10}) {
		t.Fatalf("not kept: %+v", got.AutoAdvance)
	}
	got.AutoAdvance.PageSeconds = 99
	if s.Get().AutoAdvance.PageSeconds != 10 {
		t.Fatal("Get must return a copy")
	}
}

func withRadio() *Layout {
	l := Default()
	l.Music = &Music{Volume: DefaultVolume, Stations: []Station{
		{ID: "jazz", Name: "Jazz FM", URL: "https://radio.example.com/jazz.mp3", Source: "https://radio.example.com/jazz.pls"},
	}}
	l.Pages[0].Music = "jazz"
	return l
}

func TestMusic(t *testing.T) {
	if err := withRadio().Validate(); err != nil {
		t.Fatal(err)
	}
	cases := map[string]func(l *Layout){
		"unknown station": func(l *Layout) { l.Pages[0].Music = "rock" },
		"no stations":     func(l *Layout) { l.Music = nil },
		"volume too low":  func(l *Layout) { l.Music.Volume = 0 },
		"volume too high": func(l *Layout) { l.Music.Volume = 1.5 },
		"bad station id":  func(l *Layout) { l.Music.Stations[0].ID = "a b"; l.Pages[0].Music = "a b" },
		"empty name":      func(l *Layout) { l.Music.Stations[0].Name = "" },
		"long name":       func(l *Layout) { l.Music.Stations[0].Name = strings.Repeat("x", MaxStationName+1) },
		"not http":        func(l *Layout) { l.Music.Stations[0].URL = "file:///etc/passwd" },
		"relative url":    func(l *Layout) { l.Music.Stations[0].URL = "/jazz.mp3" },
		"bad source":      func(l *Layout) { l.Music.Stations[0].Source = "javascript:alert(1)" },
		"duplicate station": func(l *Layout) {
			l.Music.Stations = append(l.Music.Stations, l.Music.Stations[0])
		},
		"too many stations": func(l *Layout) {
			for i := 0; i < MaxStations; i++ {
				l.Music.Stations = append(l.Music.Stations, Station{ID: "s" + strings.Repeat("x", i%10) + string(rune('a'+i%26)) + string(rune('a'+i/26)), Name: "S", URL: "http://x.example/s"})
			}
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			l := withRadio()
			mutate(l)
			if err := l.Validate(); err == nil {
				t.Fatal("expected validation error")
			}
		})
	}
}
