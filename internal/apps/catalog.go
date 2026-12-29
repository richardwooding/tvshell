// Package apps holds the launchable app catalogue and the Chromium tab
// manager that runs the shell and the streaming services.
package apps

import (
	_ "embed"
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"slices"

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

// Visible returns apps that are not hidden.
func (c *Catalog) Visible() []App {
	return slices.DeleteFunc(slices.Clone(c.apps), func(a App) bool { return a.Hidden })
}

// Get returns an app by id.
func (c *Catalog) Get(id string) (App, bool) {
	i := slices.IndexFunc(c.apps, func(a App) bool { return a.ID == id })
	if i < 0 {
		return App{}, false
	}
	return c.apps[i], true
}
