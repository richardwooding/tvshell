// Package daemon wires tvshelld together: input sources, the action router,
// the browser, and the HTTP server.
package daemon

import (
	"errors"
	"fmt"
	"os"

	"gopkg.in/yaml.v3"

	"github.com/richardwooding/tvshell/internal/apps"
)

// Config is tvshelld's configuration (/etc/tvshell/config.yaml).
type Config struct {
	Listen   string `yaml:"listen"`
	StateDir string `yaml:"stateDir"`
	Browser  struct {
		Mode              apps.BrowserMode `yaml:"mode"`
		DebugURL          string           `yaml:"debugURL"`
		ExecPath          string           `yaml:"execPath"`
		Kiosk             bool             `yaml:"kiosk"`
		MaxBackgroundApps int              `yaml:"maxBackgroundApps"`
	} `yaml:"browser"`
	CEC struct {
		Enabled bool `yaml:"enabled"`
		// Device is the CEC device node, or "auto" (the default): the one
		// on the HDMI port the TV is connected to.
		Device  string `yaml:"device"`
		OSDName string `yaml:"osdName"`
		// WakeTV turns the TV on and selects our input at startup.
		WakeTV bool `yaml:"wakeTV"`
	} `yaml:"cec"`
	Input struct {
		Gamepads bool `yaml:"gamepads"`
		// KeySink is "cdp" (inject into the focused tab over DevTools) or
		// "uinput" (a system-wide virtual keyboard).
		KeySink string `yaml:"keySink"`
	} `yaml:"input"`
	Admin struct {
		RequirePairing bool     `yaml:"requirePairing"`
		Hostnames      []string `yaml:"hostnames"`
		// ScreenView lets paired browsers see what's on the TV, as a
		// screenshot or a slow live view on the Remote tab. It costs the
		// Pi a capture only while someone is looking.
		ScreenView bool `yaml:"screenView"`
	} `yaml:"admin"`
	Updates struct {
		// Check looks for new tvshell releases on GitHub twice a day and
		// offers them in the admin. Installing always needs the admin (or
		// automatic installs, switched on there).
		Check bool `yaml:"check"`
	} `yaml:"updates"`
	// GitHubToken raises GitHub API limits for widget installs (optional).
	GitHubToken string `yaml:"githubToken"`
	// GitHubAPI overrides the GitHub API root (GitHub Enterprise, tests).
	GitHubAPI string `yaml:"githubAPI"`
}

// Defaults returns the appliance defaults.
func Defaults() Config {
	var c Config
	c.Listen = ":80"
	c.StateDir = "/var/lib/tvshell"
	c.Browser.Mode = apps.ModeConnect
	c.Browser.DebugURL = "http://127.0.0.1:9222"
	c.Browser.Kiosk = true
	c.Browser.MaxBackgroundApps = 0 // automatic, from the memory size
	c.CEC.Enabled = true
	c.CEC.Device = "auto"
	c.CEC.OSDName = "tvshell"
	c.CEC.WakeTV = true
	c.Input.Gamepads = true
	c.Input.KeySink = "cdp"
	c.Admin.RequirePairing = true
	c.Admin.ScreenView = true
	c.Updates.Check = true
	return c
}

// DevDefaults returns settings for running on a laptop.
func DevDefaults() Config {
	c := Defaults()
	c.Listen = "127.0.0.1:8080"
	c.StateDir = ".tvshell-dev"
	c.Browser.Mode = apps.ModeLaunch
	c.Browser.Kiosk = false
	c.CEC.Enabled = false
	c.Input.Gamepads = false
	c.Admin.RequirePairing = false
	return c
}

// LoadFile overlays a YAML file onto c. A missing file is not an error.
func (c *Config) LoadFile(path string) error {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := yaml.Unmarshal(b, c); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	return c.Validate()
}

// Validate checks enumerated fields.
func (c *Config) Validate() error {
	switch c.Browser.Mode {
	case apps.ModeConnect, apps.ModeLaunch:
	default:
		return fmt.Errorf("browser.mode must be connect or launch, not %q", c.Browser.Mode)
	}
	switch c.Input.KeySink {
	case "cdp", "uinput":
	default:
		return fmt.Errorf("input.keySink must be cdp or uinput, not %q", c.Input.KeySink)
	}
	return nil
}
