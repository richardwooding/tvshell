package widgets

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

// Release asset names a widget repo must publish.
const (
	AssetBundle   = "widget.zip"
	AssetChecksum = "widget.zip.sha256"
)

const (
	maxBundleBytes   = 32 << 20
	maxUnpackedBytes = 64 << 20
	maxFiles         = 2000
)

// Ref identifies a widget release on GitHub.
type Ref struct {
	Owner, Repo, Tag string // Tag "" means latest
}

func (r Ref) String() string {
	s := "github.com/" + r.Owner + "/" + r.Repo
	if r.Tag != "" {
		s += "@" + r.Tag
	}
	return s
}

var ghNameRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)

// ParseRef accepts owner/repo, github.com/owner/repo or
// https://github.com/owner/repo, each optionally followed by @tag.
func ParseRef(s string) (Ref, error) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "github.com/")
	var r Ref
	if at := strings.LastIndex(s, "@"); at >= 0 {
		r.Tag = s[at+1:]
		s = s[:at]
		if r.Tag == "latest" {
			r.Tag = ""
		}
	}
	parts := strings.Split(strings.TrimSuffix(s, "/"), "/")
	if len(parts) != 2 || !ghNameRe.MatchString(parts[0]) || !ghNameRe.MatchString(parts[1]) {
		return Ref{}, fmt.Errorf("widget ref %q: want owner/repo[@tag]", s)
	}
	if r.Tag != "" && !ghNameRe.MatchString(r.Tag) {
		return Ref{}, fmt.Errorf("widget ref: bad tag %q", r.Tag)
	}
	r.Owner, r.Repo = parts[0], parts[1]
	return r, nil
}

// Installed is a widget on disk.
type Installed struct {
	Manifest    Manifest  `json:"manifest"`
	Source      string    `json:"source"` // ref string or "local:<name>"
	Tag         string    `json:"tag,omitempty"`
	InstalledAt time.Time `json:"installedAt"`
}

// Registry tracks installed widgets under a directory:
//
//	<dir>/registry.json
//	<dir>/<id>/<version>/...
type Registry struct {
	dir string
	// APIBase is the GitHub API root; overridable for tests.
	APIBase string
	Client  *http.Client
	// Token is an optional GitHub token to raise API rate limits.
	Token string

	mu    sync.RWMutex
	items map[string]*Installed
}

// OpenRegistry loads (or creates) a registry.
func OpenRegistry(dir string) (*Registry, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	r := &Registry{dir: dir, APIBase: "https://api.github.com", Client: &http.Client{Timeout: 60 * time.Second}, items: map[string]*Installed{}}
	b, err := os.ReadFile(filepath.Join(dir, "registry.json"))
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		var list []*Installed
		if err := json.Unmarshal(b, &list); err != nil {
			return nil, fmt.Errorf("widget registry: %w", err)
		}
		for _, it := range list {
			r.items[it.Manifest.ID] = it
		}
	}
	return r, nil
}

// List returns installed widgets sorted by name.
func (r *Registry) List() []Installed {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Installed, 0, len(r.items))
	for _, it := range r.items {
		out = append(out, *it)
	}
	slices.SortFunc(out, func(a, b Installed) int { return strings.Compare(a.Manifest.Name, b.Manifest.Name) })
	return out
}

// Get returns one installed widget.
func (r *Registry) Get(id string) (Installed, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	it, ok := r.items[id]
	if !ok {
		return Installed{}, false
	}
	return *it, true
}

// Dir returns the directory holding an installed widget's files.
func (r *Registry) Dir(id string) (string, bool) {
	it, ok := r.Get(id)
	if !ok {
		return "", false
	}
	return filepath.Join(r.dir, it.Manifest.ID, it.Manifest.Version), true
}

// Remove uninstalls a widget.
func (r *Registry) Remove(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.items[id]; !ok {
		return fmt.Errorf("widget %s is not installed", id)
	}
	delete(r.items, id)
	if err := r.saveLocked(); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Join(r.dir, id))
}

func (r *Registry) saveLocked() error {
	list := make([]*Installed, 0, len(r.items))
	for _, it := range r.items {
		list = append(list, it)
	}
	slices.SortFunc(list, func(a, b *Installed) int { return strings.Compare(a.Manifest.ID, b.Manifest.ID) })
	b, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	tmp := filepath.Join(r.dir, "registry.json.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(r.dir, "registry.json"))
}

type ghRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
		Size int64  `json:"size"`
	} `json:"assets"`
}

func (r *Registry) get(ctx context.Context, url string, limit int64, accept string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	req.Header.Set("User-Agent", "tvshell-widget-installer")
	if r.Token != "" && strings.HasPrefix(url, r.APIBase) {
		req.Header.Set("Authorization", "Bearer "+r.Token)
	}
	resp, err := r.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("GET %s: response larger than %d bytes", url, limit)
	}
	return b, nil
}

func (r *Registry) release(ctx context.Context, ref Ref) (*ghRelease, error) {
	u := fmt.Sprintf("%s/repos/%s/%s/releases/latest", r.APIBase, ref.Owner, ref.Repo)
	if ref.Tag != "" {
		u = fmt.Sprintf("%s/repos/%s/%s/releases/tags/%s", r.APIBase, ref.Owner, ref.Repo, ref.Tag)
	}
	b, err := r.get(ctx, u, 1<<20, "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	var rel ghRelease
	if err := json.Unmarshal(b, &rel); err != nil {
		return nil, fmt.Errorf("github release: %w", err)
	}
	return &rel, nil
}

// LatestTag returns the tag of the latest release of an installed widget.
func (r *Registry) LatestTag(ctx context.Context, id string) (string, error) {
	it, ok := r.Get(id)
	if !ok {
		return "", fmt.Errorf("widget %s is not installed", id)
	}
	ref, err := ParseRef(it.Source)
	if err != nil {
		return "", fmt.Errorf("widget %s was not installed from GitHub", id)
	}
	ref.Tag = ""
	rel, err := r.release(ctx, ref)
	if err != nil {
		return "", err
	}
	return rel.TagName, nil
}

// Install downloads, verifies and installs a widget release.
func (r *Registry) Install(ctx context.Context, ref Ref) (*Installed, error) {
	rel, err := r.release(ctx, ref)
	if err != nil {
		return nil, err
	}
	var bundleURL, sumURL string
	for _, a := range rel.Assets {
		switch a.Name {
		case AssetBundle:
			bundleURL = a.URL
		case AssetChecksum:
			sumURL = a.URL
		}
	}
	if bundleURL == "" || sumURL == "" {
		return nil, fmt.Errorf("release %s of %s/%s must have %s and %s assets", rel.TagName, ref.Owner, ref.Repo, AssetBundle, AssetChecksum)
	}
	sumFile, err := r.get(ctx, sumURL, 4096, "application/octet-stream")
	if err != nil {
		return nil, err
	}
	want, err := parseChecksum(sumFile)
	if err != nil {
		return nil, err
	}
	bundle, err := r.get(ctx, bundleURL, maxBundleBytes, "application/octet-stream")
	if err != nil {
		return nil, err
	}
	got := sha256.Sum256(bundle)
	if hex.EncodeToString(got[:]) != want {
		return nil, fmt.Errorf("checksum mismatch for %s: release says %s, download is %x", AssetBundle, want, got)
	}
	src := Ref{Owner: ref.Owner, Repo: ref.Repo, Tag: rel.TagName}
	return r.InstallZip(bundle, src.String(), rel.TagName)
}

func parseChecksum(b []byte) (string, error) {
	f := strings.Fields(string(b))
	if len(f) == 0 || len(f[0]) != 64 {
		return "", errors.New("checksum file must start with a hex sha256")
	}
	if _, err := hex.DecodeString(f[0]); err != nil {
		return "", errors.New("checksum file must start with a hex sha256")
	}
	return strings.ToLower(f[0]), nil
}

// InstallZip installs a bundle from memory. source is recorded for updates.
func (r *Registry) InstallZip(bundle []byte, source, tag string) (*Installed, error) {
	zr, err := zip.NewReader(bytes.NewReader(bundle), int64(len(bundle)))
	if err != nil {
		return nil, fmt.Errorf("widget bundle: %w", err)
	}
	if len(zr.File) > maxFiles {
		return nil, fmt.Errorf("widget bundle has more than %d files", maxFiles)
	}
	staging, err := os.MkdirTemp(r.dir, ".staging-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(staging)

	var total int64
	for _, f := range zr.File {
		name := strings.TrimPrefix(f.Name, "./")
		if strings.HasSuffix(name, "/") {
			continue
		}
		if err := checkRelPath(name); err != nil {
			return nil, fmt.Errorf("widget bundle: %w", err)
		}
		if !f.Mode().IsRegular() {
			return nil, fmt.Errorf("widget bundle: %s is not a regular file", name)
		}
		dst := filepath.Join(staging, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return nil, err
		}
		n, err := extract(f, dst, maxUnpackedBytes-total)
		if err != nil {
			return nil, err
		}
		total += n
	}

	mb, err := os.ReadFile(filepath.Join(staging, ManifestFile))
	if err != nil {
		return nil, fmt.Errorf("widget bundle has no %s at its root", ManifestFile)
	}
	m, err := ParseManifest(mb)
	if err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(staging, filepath.FromSlash(m.Entry))); err != nil {
		return nil, fmt.Errorf("widget entry %s is missing from the bundle", m.Entry)
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	final := filepath.Join(r.dir, m.ID, m.Version)
	if err := os.RemoveAll(filepath.Join(r.dir, m.ID)); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(final), 0o755); err != nil {
		return nil, err
	}
	if err := os.Rename(staging, final); err != nil {
		return nil, err
	}
	it := &Installed{Manifest: *m, Source: source, Tag: tag, InstalledAt: time.Now().UTC()}
	r.items[m.ID] = it
	if err := r.saveLocked(); err != nil {
		return nil, err
	}
	cp := *it
	return &cp, nil
}

func extract(f *zip.File, dst string, budget int64) (int64, error) {
	rc, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return 0, err
	}
	n, err := io.Copy(out, io.LimitReader(rc, budget+1))
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return n, err
	}
	if n > budget {
		return n, errors.New("widget bundle unpacks to more than the size limit")
	}
	return n, nil
}
