// Package apps holds the launchable app catalogue and the Chromium tab
// manager that runs the shell and the streaming services.
package apps

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sync"

	"gopkg.in/yaml.v3"

	"github.com/richardwooding/tvshell/internal/actions"
)

// App is one launchable web app.
type App struct {
	ID        string `yaml:"id" json:"id"`
	Name      string `yaml:"name" json:"name"`
	URL       string `yaml:"url" json:"url"`
	UserAgent string `yaml:"userAgent,omitempty" json:"userAgent,omitempty"`
	// Color is the tile background colour (CSS colour).
	Color string `yaml:"color,omitempty" json:"color,omitempty"`
	// Icon is an optional URL or path to a tile image.
	Icon string `yaml:"icon,omitempty" json:"icon,omitempty"`
	// Keys overrides the action->key mapping inside this app. A value of ""
	// swallows the action.
	Keys   map[actions.Action]string `yaml:"keys,omitempty" json:"keys,omitempty"`
	Hidden bool                      `yaml:"hidden,omitempty" json:"hidden,omitempty"`
	// Assist loads tvshell's TV helper into the app: hidden pointer, no
	// hover pop-ups from a parked pointer, a large focus ring. For sites
	// built for a mouse.
	Assist bool `yaml:"assist,omitempty" json:"assist,omitempty"`
}

type catalogFile struct {
	Apps []App `yaml:"apps"`
}

//go:embed default_apps.yaml
var defaultCatalog []byte

var idPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,40}$`)

// Validate checks an app entry.
func (a App) Validate() error {
	if !idPattern.MatchString(a.ID) {
		return fmt.Errorf("app id %q: must match %s", a.ID, idPattern)
	}
	if a.Name == "" {
		return fmt.Errorf("app %s: name is required", a.ID)
	}
	u, err := url.Parse(a.URL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("app %s: url must be an absolute http(s) URL", a.ID)
	}
	for act := range a.Keys {
		if !actions.Valid(act) {
			return fmt.Errorf("app %s: unknown action %q in keys", a.ID, act)
		}
	}
	return nil
}

// Catalog is an ordered set of apps.
type Catalog struct {
	apps []App

	mu sync.RWMutex
	// shown overrides each app's Hidden, as set from the admin: true shows
	// the app, false hides it. Kept apart from apps.yaml so the admin never
	// rewrites a file people edit by hand.
	shown     map[string]bool
	shownPath string
}

// Parse reads a catalogue document.
func Parse(b []byte) ([]App, error) {
	var f catalogFile
	if err := yaml.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	for _, a := range f.Apps {
		if err := a.Validate(); err != nil {
			return nil, err
		}
	}
	return f.Apps, nil
}

// Load builds the catalogue from the built-in defaults merged with the user
// file at path (if it exists). User entries override defaults by id and new
// ids are appended.
func Load(path string) (*Catalog, error) {
	base, err := Parse(defaultCatalog)
	if err != nil {
		return nil, fmt.Errorf("built-in catalogue: %w", err)
	}
	if path != "" {
		b, err := os.ReadFile(path)
		switch {
		case errors.Is(err, os.ErrNotExist):
		case err != nil:
			return nil, err
		default:
			user, err := Parse(b)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", path, err)
			}
			base = Merge(base, user)
		}
	}
	return &Catalog{apps: base}, nil
}

// Merge overlays user entries onto base.
func Merge(base, user []App) []App {
	out := slices.Clone(base)
	for _, u := range user {
		i := slices.IndexFunc(out, func(a App) bool { return a.ID == u.ID })
		if i >= 0 {
			out[i] = u
		} else {
			out = append(out, u)
		}
	}
	return out
}

// UseShownFile loads the admin's show/hide choices from path (a missing
// file means none) and saves later changes there.
func (c *Catalog) UseShownFile(path string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.shownPath = path
	c.shown = map[string]bool{}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var shown map[string]bool
	if err := json.Unmarshal(b, &shown); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if shown != nil {
		c.shown = shown
	}
	return nil
}

// effective applies the admin's choice to an app. c.mu must be held.
func (c *Catalog) effective(a App) App {
	if show, ok := c.shown[a.ID]; ok {
		a.Hidden = !show
	}
	return a
}

// All returns every app, hidden ones included.
func (c *Catalog) All() []App {
	c.mu.RLock()
	defer c.mu.RUnlock()
	out := make([]App, len(c.apps))
	for i, a := range c.apps {
		out[i] = c.effective(a)
	}
	return out
}

// Visible returns apps that are not hidden.
func (c *Catalog) Visible() []App {
	return slices.DeleteFunc(c.All(), func(a App) bool { return a.Hidden })
}

// Get returns an app by id.
func (c *Catalog) Get(id string) (App, bool) {
	i := slices.IndexFunc(c.apps, func(a App) bool { return a.ID == id })
	if i < 0 {
		return App{}, false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.effective(c.apps[i]), true
}

// ErrUnknownApp is returned for an app id not in the catalogue.
var ErrUnknownApp = errors.New("no such app")

// SetHidden shows or hides an app on the home screen and saves the choice.
func (c *Catalog) SetHidden(id string, hidden bool) error {
	if !slices.ContainsFunc(c.apps, func(a App) bool { return a.ID == id }) {
		return fmt.Errorf("%w: %q", ErrUnknownApp, id)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	next := make(map[string]bool, len(c.shown)+1)
	for k, v := range c.shown {
		next[k] = v
	}
	next[id] = !hidden
	if c.shownPath != "" {
		b, err := json.MarshalIndent(next, "", "  ")
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(c.shownPath), 0o755); err != nil {
			return err
		}
		tmp := c.shownPath + ".tmp"
		if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
			return err
		}
		if err := os.Rename(tmp, c.shownPath); err != nil {
			return err
		}
	}
	c.shown = next
	return nil
}
