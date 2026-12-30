// Package widgets installs, stores and describes third-party widgets that are
// published as GitHub release assets.
package widgets

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// ManifestFile is the manifest's name inside a widget bundle.
const ManifestFile = "tvshell-widget.json"

// Size is an allowed grid span.
type Size struct {
	W int `json:"w"`
	H int `json:"h"`
}

// Permissions declare what a widget may do.
type Permissions struct {
	// Hosts the widget may fetch through the tvshell proxy. A leading "*."
	// matches subdomains.
	Hosts []string `json:"hosts,omitempty"`
	// SettingsHosts names string settings that hold URLs, one per line
	// (feeds, calendars). The proxy also allows the hosts of the URLs
	// configured in placed instances of the widget.
	SettingsHosts []string `json:"settingsHosts,omitempty"`
}

// Manifest describes a widget bundle.
type Manifest struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Version     string `json:"version"`
	Description string `json:"description,omitempty"`
	Author      string `json:"author,omitempty"`
	Homepage    string `json:"homepage,omitempty"`
	// Entry is the ES module, relative to the bundle root.
	Entry string `json:"entry"`
	// Sizes lists allowed spans; the first is the default.
	Sizes []Size `json:"sizes"`
	// Interactive widgets can take focus and receive keys.
	Interactive bool        `json:"interactive,omitempty"`
	Permissions Permissions `json:"permissions,omitempty"`
	// Settings is a JSON Schema (object) for the instance settings.
	Settings json.RawMessage `json:"settings,omitempty"`
	// MinRefreshSeconds is the fastest the widget wants to refresh data; the
	// shell uses it to rate-limit the proxy.
	MinRefreshSeconds int `json:"minRefreshSeconds,omitempty"`
}

var (
	widgetIDRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	semverRe   = regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)
	hostRe     = regexp.MustCompile(`^(\*\.)?[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
)

// Validate checks the manifest.
func (m *Manifest) Validate() error {
	if !widgetIDRe.MatchString(m.ID) || len(m.ID) > 100 {
		return fmt.Errorf("manifest: id %q must be reverse-DNS style, e.g. io.github.alice.weather", m.ID)
	}
	if strings.HasPrefix(m.ID, "builtin") {
		return errors.New("manifest: ids starting with builtin are reserved")
	}
	if m.Name == "" {
		return errors.New("manifest: name is required")
	}
	if !semverRe.MatchString(m.Version) {
		return fmt.Errorf("manifest: version %q is not semver", m.Version)
	}
	if err := checkRelPath(m.Entry); err != nil {
		return fmt.Errorf("manifest: entry: %w", err)
	}
	if !strings.HasSuffix(m.Entry, ".js") && !strings.HasSuffix(m.Entry, ".mjs") {
		return errors.New("manifest: entry must be a .js or .mjs module")
	}
	if len(m.Sizes) == 0 {
		return errors.New("manifest: at least one size is required")
	}
	for _, s := range m.Sizes {
		if s.W < 1 || s.H < 1 || s.W > 24 || s.H > 14 {
			return fmt.Errorf("manifest: size %dx%d out of range", s.W, s.H)
		}
	}
	for _, h := range m.Permissions.Hosts {
		if !hostRe.MatchString(h) || net.ParseIP(strings.TrimPrefix(h, "*.")) != nil {
			return fmt.Errorf("manifest: host %q must be a DNS name", h)
		}
	}
	var schema struct {
		Type       string `json:"type"`
		Properties map[string]struct {
			Type string `json:"type"`
		} `json:"properties"`
	}
	if len(m.Settings) > 0 {
		if err := json.Unmarshal(m.Settings, &schema); err != nil || schema.Type != "object" {
			return errors.New("manifest: settings must be a JSON Schema with type object")
		}
	}
	for _, f := range m.Permissions.SettingsHosts {
		if p, ok := schema.Properties[f]; !ok || p.Type != "string" {
			return fmt.Errorf("manifest: settingsHosts names %q, which must be a string setting", f)
		}
	}
	return nil
}

// URLHosts returns the hosts of the http(s) URLs in s, one URL per line or
// separated by spaces. webcal:// counts as https. IP addresses, ports
// other than the default and malformed URLs are skipped.
func URLHosts(s string) []string {
	var out []string
	for _, f := range strings.Fields(s) {
		if rest, ok := strings.CutPrefix(f, "webcal://"); ok {
			f = "https://" + rest
		}
		u, err := url.Parse(f)
		if err != nil || u.Scheme != "https" || u.Port() != "" {
			continue
		}
		h := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
		if hostRe.MatchString(h) && !strings.HasPrefix(h, "*.") && net.ParseIP(h) == nil {
			out = append(out, h)
		}
	}
	return out
}

// AllowsHost reports whether the manifest permits fetching from host.
func (m *Manifest) AllowsHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, h := range m.Permissions.Hosts {
		if strings.HasPrefix(h, "*.") {
			if strings.HasSuffix(host, h[1:]) {
				return true
			}
		} else if host == h {
			return true
		}
	}
	return false
}

func checkRelPath(p string) error {
	if p == "" {
		return errors.New("empty path")
	}
	if strings.Contains(p, `\`) || path.IsAbs(p) {
		return fmt.Errorf("%q must be a relative slash path", p)
	}
	clean := path.Clean(p)
	if clean != p || clean == ".." || strings.HasPrefix(clean, "../") {
		return fmt.Errorf("%q must be a clean path inside the bundle", p)
	}
	return nil
}

// ParseManifest decodes and validates a manifest.
func ParseManifest(b []byte) (*Manifest, error) {
	var m Manifest
	dec := json.NewDecoder(strings.NewReader(string(b)))
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("manifest: %w", err)
	}
	return &m, m.Validate()
}
