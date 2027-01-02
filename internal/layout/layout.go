// Package layout defines the home-screen layout document that the admin
// editor writes and the TV shell renders, and its on-disk store.
package layout

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"unicode/utf8"
)

// SchemaVersion is the current layout document version.
const SchemaVersion = 1

// Grid is the logical grid laid over the 16:9 screen.
type Grid struct {
	Columns int `json:"columns"`
	Rows    int `json:"rows"`
}

// Wallpaper describes the background.
type Wallpaper struct {
	// Kind is one of color, image, slideshow, video, shader.
	Kind string `json:"kind"`
	// Color is used for kind=color and as the fallback behind everything.
	Color string `json:"color,omitempty"`
	// Sources are media URLs (image, slideshow, video).
	Sources []string `json:"sources,omitempty"`
	// IntervalSeconds is the slideshow interval.
	IntervalSeconds int `json:"intervalSeconds,omitempty"`
	// Shader is GLSL ES fragment source with a Shadertoy-style
	// mainImage(out vec4, in vec2) entry point (kind=shader).
	Shader string `json:"shader,omitempty"`
	// Dim darkens the wallpaper (0..0.9) to keep widgets readable.
	Dim float64 `json:"dim,omitempty"`
}

// Theme holds global styling.
type Theme struct {
	Accent string `json:"accent,omitempty"`
	Font   string `json:"font,omitempty"`
}

// Instance is a widget placed on a page.
type Instance struct {
	ID string `json:"id"`
	// Widget is "builtin:<name>" or an installed widget id.
	Widget   string         `json:"widget"`
	X        int            `json:"x"`
	Y        int            `json:"y"`
	W        int            `json:"w"`
	H        int            `json:"h"`
	Settings map[string]any `json:"settings,omitempty"`
}

// Page is one screen of widgets.
type Page struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Widgets   []Instance `json:"widgets"`
	Wallpaper *Wallpaper `json:"wallpaper,omitempty"` // overrides the global wallpaper
	// Music is the id of the station that plays while this page shows, or
	// empty for none.
	Music string `json:"music,omitempty"`
}

// Station is an internet radio station.
type Station struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// URL is the stream the TV plays.
	URL string `json:"url"`
	// Source is the link as it was pasted (a playlist, say), for display.
	Source string `json:"source,omitempty"`
}

// Music is background music: the stations pages can play.
type Music struct {
	Stations []Station `json:"stations"`
	// Volume is relative to the TV's own volume, 0.05..1.
	Volume float64 `json:"volume"`
}

// Limits for Music.
const (
	MaxStations    = 50
	MaxStationName = 80
	MaxStationURL  = 2048
	MinVolume      = 0.05
	// DefaultVolume is what a new music section starts at.
	DefaultVolume = 0.6
)

// AutoAdvance turns the home-screen pages by themselves once nobody has
// pressed a key for a while, like a photo frame. Nil means off.
type AutoAdvance struct {
	// IdleSeconds without a keypress before pages start turning.
	IdleSeconds int `json:"idleSeconds"`
	// PageSeconds each page is shown for while turning.
	PageSeconds int `json:"pageSeconds"`
}

// Limits for AutoAdvance.
const (
	MinIdleSeconds = 30
	MinPageSeconds = 5
	MaxAutoSeconds = 3600
)

// Layout is the whole document.
type Layout struct {
	Version     int          `json:"version"`
	Revision    int64        `json:"revision"`
	Grid        Grid         `json:"grid"`
	Theme       Theme        `json:"theme"`
	Wallpaper   Wallpaper    `json:"wallpaper"`
	Pages       []Page       `json:"pages"`
	AutoAdvance *AutoAdvance `json:"autoAdvance,omitempty"`
	Music       *Music       `json:"music,omitempty"`
}

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

var wallpaperKinds = map[string]bool{"color": true, "image": true, "slideshow": true, "video": true, "shader": true}

// Validate checks structural rules: ids, bounds and overlaps.
func (l *Layout) Validate() error {
	if l.Version != SchemaVersion {
		return fmt.Errorf("layout: unsupported version %d", l.Version)
	}
	if l.Grid.Columns < 4 || l.Grid.Columns > 96 || l.Grid.Rows < 3 || l.Grid.Rows > 54 {
		return fmt.Errorf("layout: grid %dx%d out of range", l.Grid.Columns, l.Grid.Rows)
	}
	if err := l.Wallpaper.validate(); err != nil {
		return err
	}
	if len(l.Pages) == 0 {
		return errors.New("layout: at least one page is required")
	}
	if a := l.AutoAdvance; a != nil {
		if a.IdleSeconds < MinIdleSeconds || a.IdleSeconds > MaxAutoSeconds {
			return fmt.Errorf("layout: autoAdvance.idleSeconds must be %d-%d", MinIdleSeconds, MaxAutoSeconds)
		}
		if a.PageSeconds < MinPageSeconds || a.PageSeconds > MaxAutoSeconds {
			return fmt.Errorf("layout: autoAdvance.pageSeconds must be %d-%d", MinPageSeconds, MaxAutoSeconds)
		}
	}
	stations, err := l.Music.validate()
	if err != nil {
		return err
	}
	pageIDs := map[string]bool{}
	for _, p := range l.Pages {
		if p.Music != "" && !stations[p.Music] {
			return fmt.Errorf("page %s: music station %q doesn't exist", p.ID, p.Music)
		}
		if !idRe.MatchString(p.ID) {
			return fmt.Errorf("layout: bad page id %q", p.ID)
		}
		if pageIDs[p.ID] {
			return fmt.Errorf("layout: duplicate page id %q", p.ID)
		}
		pageIDs[p.ID] = true
		if p.Wallpaper != nil {
			if err := p.Wallpaper.validate(); err != nil {
				return fmt.Errorf("page %s: %w", p.ID, err)
			}
		}
		occupied := make([]string, l.Grid.Columns*l.Grid.Rows)
		ids := map[string]bool{}
		for _, w := range p.Widgets {
			if !idRe.MatchString(w.ID) {
				return fmt.Errorf("page %s: bad widget instance id %q", p.ID, w.ID)
			}
			if ids[w.ID] {
				return fmt.Errorf("page %s: duplicate widget instance id %q", p.ID, w.ID)
			}
			ids[w.ID] = true
			if w.Widget == "" {
				return fmt.Errorf("page %s: instance %s has no widget", p.ID, w.ID)
			}
			if w.W < 1 || w.H < 1 || w.X < 0 || w.Y < 0 || w.X+w.W > l.Grid.Columns || w.Y+w.H > l.Grid.Rows {
				return fmt.Errorf("page %s: instance %s is outside the grid", p.ID, w.ID)
			}
			for y := w.Y; y < w.Y+w.H; y++ {
				for x := w.X; x < w.X+w.W; x++ {
					cell := y*l.Grid.Columns + x
					if occupied[cell] != "" {
						return fmt.Errorf("page %s: instances %s and %s overlap", p.ID, occupied[cell], w.ID)
					}
					occupied[cell] = w.ID
				}
			}
		}
	}
	return nil
}

// validate checks the stations and returns their ids.
func (m *Music) validate() (map[string]bool, error) {
	ids := map[string]bool{}
	if m == nil {
		return ids, nil
	}
	if m.Volume < MinVolume || m.Volume > 1 {
		return nil, fmt.Errorf("music: volume must be between %g and 1", MinVolume)
	}
	if len(m.Stations) > MaxStations {
		return nil, fmt.Errorf("music: at most %d stations", MaxStations)
	}
	for _, st := range m.Stations {
		if !idRe.MatchString(st.ID) {
			return nil, fmt.Errorf("music: bad station id %q", st.ID)
		}
		if ids[st.ID] {
			return nil, fmt.Errorf("music: duplicate station id %q", st.ID)
		}
		ids[st.ID] = true
		if n := utf8.RuneCountInString(st.Name); n < 1 || n > MaxStationName {
			return nil, fmt.Errorf("music: station %s needs a name of 1-%d characters", st.ID, MaxStationName)
		}
		if err := checkStreamURL(st.URL); err != nil {
			return nil, fmt.Errorf("music: station %s: %w", st.ID, err)
		}
		if st.Source != "" {
			if err := checkStreamURL(st.Source); err != nil {
				return nil, fmt.Errorf("music: station %s source: %w", st.ID, err)
			}
		}
	}
	return ids, nil
}

// checkStreamURL accepts absolute http and https links.
func checkStreamURL(s string) error {
	if len(s) > MaxStationURL {
		return fmt.Errorf("link longer than %d characters", MaxStationURL)
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%q is not an http or https link", s)
	}
	return nil
}

func (w Wallpaper) validate() error {
	if !wallpaperKinds[w.Kind] {
		return fmt.Errorf("wallpaper: unknown kind %q", w.Kind)
	}
	if w.Dim < 0 || w.Dim > 0.9 {
		return errors.New("wallpaper: dim must be between 0 and 0.9")
	}
	switch w.Kind {
	case "image", "video", "slideshow":
		if len(w.Sources) == 0 {
			return fmt.Errorf("wallpaper: kind %s needs at least one source", w.Kind)
		}
	case "shader":
		if w.Shader == "" {
			return errors.New("wallpaper: kind shader needs shader source")
		}
	}
	return nil
}

// Default returns the first-boot layout: a clock and the app row.
func Default() *Layout {
	return &Layout{
		Version: SchemaVersion,
		Grid:    Grid{Columns: 24, Rows: 14},
		Theme:   Theme{Accent: "#4f8cff"},
		Wallpaper: Wallpaper{
			Kind:   "shader",
			Color:  "#0b1020",
			Dim:    0.2,
			Shader: DefaultShader,
		},
		Pages: []Page{{
			ID:   "home",
			Name: "Home",
			Widgets: []Instance{
				{ID: "clock", Widget: "builtin:clock", X: 1, Y: 1, W: 8, H: 4},
				{ID: "apps", Widget: "builtin:apps", X: 1, Y: 9, W: 22, H: 4},
			},
		}},
	}
}

// DefaultShader is a slow, low-cost aurora gradient.
const DefaultShader = `void mainImage(out vec4 fragColor, in vec2 fragCoord) {
  vec2 uv = fragCoord / iResolution.xy;
  float t = iTime * 0.05;
  float a = sin(uv.x * 3.0 + t * 2.0) * 0.5 + 0.5;
  float b = sin(uv.y * 2.0 - t * 3.0 + a * 2.0) * 0.5 + 0.5;
  vec3 col = mix(vec3(0.03, 0.05, 0.12), vec3(0.10, 0.22, 0.45), a * uv.y);
  col = mix(col, vec3(0.30, 0.10, 0.40), b * 0.35 * (1.0 - uv.y));
  fragColor = vec4(col, 1.0);
}`

// migrations upgrade raw documents from version N to N+1.
var migrations = map[int]func(map[string]any) error{}

// Decode parses a document, migrating older versions.
func Decode(b []byte) (*Layout, error) {
	var raw map[string]any
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, err
	}
	v, _ := raw["version"].(float64)
	ver := int(v)
	if ver < 1 || ver > SchemaVersion {
		return nil, fmt.Errorf("layout: unsupported version %d", ver)
	}
	for ver < SchemaVersion {
		m, ok := migrations[ver]
		if !ok {
			return nil, fmt.Errorf("layout: no migration from version %d", ver)
		}
		if err := m(raw); err != nil {
			return nil, fmt.Errorf("layout: migrate from %d: %w", ver, err)
		}
		ver++
		raw["version"] = ver
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var l Layout
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, err
	}
	return &l, l.Validate()
}

// ErrConflict is returned when a save is based on a stale revision.
var ErrConflict = errors.New("layout: revision conflict")

// Store persists the layout as JSON.
type Store struct {
	path string

	mu  sync.RWMutex
	cur *Layout
}

// Open loads the layout from path, creating the default if missing.
func Open(path string) (*Store, error) {
	s := &Store{path: path}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		s.cur = Default()
		return s, s.write(s.cur)
	case err != nil:
		return nil, err
	}
	l, err := Decode(b)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	s.cur = l
	return s, nil
}

// Get returns a copy of the current layout.
func (s *Store) Get() *Layout {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return clone(s.cur)
}

// Put validates and saves l. l.Revision must equal the current revision;
// the stored revision is incremented.
func (s *Store) Put(l *Layout) (*Layout, error) {
	if err := l.Validate(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if l.Revision != s.cur.Revision {
		return nil, ErrConflict
	}
	next := clone(l)
	next.Revision = s.cur.Revision + 1
	if err := s.write(next); err != nil {
		return nil, err
	}
	s.cur = next
	return clone(next), nil
}

func (s *Store) write(l *Layout) error {
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func clone(l *Layout) *Layout {
	b, _ := json.Marshal(l)
	var out Layout
	_ = json.Unmarshal(b, &out)
	return &out
}
