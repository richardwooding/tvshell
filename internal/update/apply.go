package update

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Applier installs a requested update. It runs as root, so it trusts
// nothing from tvshelld but a version number: it downloads that release
// from GitHub itself and verifies it.
type Applier struct {
	RequestPath  string // tvshelld's request file
	WorkDir      string // root-owned: downloads and status.json
	DownloadBase string // https://github.com/<Repo>/releases/download
	Client       *http.Client
	Arch         string // Debian architecture, e.g. arm64
	HealthURL    string // tvshelld's /api/info on loopback
	// HealthTimeout is how long the new version gets to bring the home
	// screen back before it's rolled back.
	HealthTimeout time.Duration
	// Run runs a command and returns its combined output.
	Run func(ctx context.Context, name string, args ...string) ([]byte, error)
	// Free returns the free bytes on WorkDir's file system.
	Free func(dir string) (uint64, error)
	Log  *slog.Logger
	Now  func() time.Time
}

const (
	maxPackage   = 256 << 20
	maxChecksums = 64 << 10
	maxRequest   = 4 << 10
)

// NewApplier returns an Applier with the production settings.
func NewApplier(stateDir, healthURL string, log *slog.Logger) *Applier {
	return &Applier{
		RequestPath:   filepath.Join(stateDir, RequestFile),
		WorkDir:       StatusDir,
		DownloadBase:  "https://github.com/" + Repo + "/releases/download",
		Client:        &http.Client{Timeout: 10 * time.Minute},
		HealthURL:     healthURL,
		HealthTimeout: 3 * time.Minute,
		Run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			cmd := exec.CommandContext(ctx, name, args...)
			cmd.Env = append(os.Environ(), "DEBIAN_FRONTEND=noninteractive", "LC_ALL=C")
			return cmd.CombinedOutput()
		},
		Free: freeBytes,
		Log:  log,
		Now:  time.Now,
	}
}

func freeBytes(dir string) (uint64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return uint64(st.Bavail) * uint64(st.Bsize), nil //nolint:unconvert // field types differ by OS
}

func (a *Applier) status(s InstallStatus) {
	s.At = a.Now().UTC()
	b, _ := json.Marshal(s)
	if err := writeFileAtomic(filepath.Join(a.WorkDir, "status.json"), b, 0o644); err != nil {
		a.Log.Error("update: write status", "err", err)
	}
	a.Log.Info("update", "state", s.State, "version", s.Version, "message", s.Message)
}

// readRequest reads and removes the request. It is in a directory tvshelld
// can write, so it is opened without following links and size-limited.
func (a *Applier) readRequest() (Version, error) {
	defer func() { _ = os.Remove(a.RequestPath) }() // never act on one twice
	fi, err := os.Lstat(a.RequestPath)
	if err != nil {
		return Version{}, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > maxRequest {
		return Version{}, errors.New("request is not a small regular file")
	}
	f, err := os.OpenFile(a.RequestPath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return Version{}, err
	}
	defer func() { _ = f.Close() }()
	var r Request
	if err := json.NewDecoder(io.LimitReader(f, maxRequest)).Decode(&r); err != nil {
		return Version{}, fmt.Errorf("request: %w", err)
	}
	return ParseVersion(r.Version)
}

// installedVersion asks dpkg which tvshell is installed.
func (a *Applier) installedVersion(ctx context.Context) (string, error) {
	out, err := a.Run(ctx, "dpkg-query", "-W", "-f=${Version}", "tvshell")
	if err != nil {
		return "", fmt.Errorf("dpkg-query: %v: %s", err, bytes.TrimSpace(out))
	}
	return strings.TrimSpace(string(out)), nil
}

func (a *Applier) get(ctx context.Context, url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "tvshell-updater")
	resp, err := a.Client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return resp, nil
}

// checksum fetches a release's checksums.txt and returns the SHA-256 for
// one file.
func (a *Applier) checksum(ctx context.Context, v Version, name string) (string, error) {
	resp, err := a.get(ctx, fmt.Sprintf("%s/v%s/checksums.txt", a.DownloadBase, v))
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	sc := bufio.NewScanner(io.LimitReader(resp.Body, maxChecksums))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name && len(f[0]) == 64 {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("%s is not in the release's checksums", name)
}

// download fetches a release's package for this device into dst and checks
// it against the release's checksums.
func (a *Applier) download(ctx context.Context, v Version, dst string) error {
	name := AssetName(v, a.Arch)
	want, err := a.checksum(ctx, v, name)
	if err != nil {
		return err
	}
	resp, err := a.get(ctx, fmt.Sprintf("%s/v%s/%s", a.DownloadBase, v, name))
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.ContentLength > maxPackage {
		return fmt.Errorf("package is too large (%d bytes)", resp.ContentLength)
	}
	if free, err := a.Free(a.WorkDir); err == nil && resp.ContentLength > 0 && free < uint64(resp.ContentLength)*3 {
		return fmt.Errorf("not enough free space: %d MB free, need %d MB", free>>20, uint64(resp.ContentLength)*3>>20)
	}
	tmp := dst + ".part"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, maxPackage+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxPackage {
		err = errors.New("package is too large")
	}
	if err == nil {
		if got := hex.EncodeToString(h.Sum(nil)); got != want {
			err = fmt.Errorf("%s doesn't match the release's checksum", name)
		}
	}
	if err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// checkPackage confirms a .deb is tvshell, for this device, at version v.
func (a *Applier) checkPackage(ctx context.Context, path string, v Version) error {
	out, err := a.Run(ctx, "dpkg-deb", "-f", path, "Package", "Version", "Architecture")
	if err != nil {
		return fmt.Errorf("not a valid package: %v", err)
	}
	fields := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		if k, val, ok := strings.Cut(line, ":"); ok {
			fields[strings.TrimSpace(k)] = strings.TrimSpace(val)
		}
	}
	switch {
	case fields["Package"] != "tvshell":
		return fmt.Errorf("package is %q, not tvshell", fields["Package"])
	case fields["Version"] != v.String():
		return fmt.Errorf("package version is %q, not %s", fields["Version"], v)
	case fields["Architecture"] != a.Arch:
		return fmt.Errorf("package is for %q, not %s", fields["Architecture"], a.Arch)
	}
	return nil
}

func (a *Applier) install(ctx context.Context, path string, downgrade bool) error {
	args := []string{"install", "-y", "-q", "-o", "Dpkg::Options::=--force-confold"}
	if downgrade {
		args = append(args, "--allow-downgrades")
	}
	args = append(args, path)
	var out []byte
	var err error
	for try := 0; try < 6; try++ { // apt may be busy (e.g. unattended upgrades)
		if out, err = a.Run(ctx, "apt-get", args...); err == nil {
			return nil
		}
		if !bytes.Contains(out, []byte("Could not get lock")) {
			break
		}
		time.Sleep(10 * time.Second)
	}
	return fmt.Errorf("apt-get: %v: %s", err, tail(out, 400))
}

func tail(b []byte, n int) string {
	s := strings.TrimSpace(string(b))
	if len(s) > n {
		s = "…" + s[len(s)-n:]
	}
	return s
}

// healthy waits for tvshelld to report version v and a ready home screen.
func (a *Applier) healthy(ctx context.Context, v Version, since time.Time) bool {
	ctx, cancel := context.WithTimeout(ctx, a.HealthTimeout)
	defer cancel()
	for {
		if a.ready(ctx, v, since) {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(2 * time.Second):
		}
	}
}

func (a *Applier) ready(ctx context.Context, v Version, since time.Time) bool {
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	resp, err := a.get(rctx, a.HealthURL)
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	var info struct {
		Version      string `json:"version"`
		ShellReadyAt int64  `json:"shellReadyAt"` // Unix ms
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&info) != nil {
		return false
	}
	return info.Version == v.String() && info.ShellReadyAt >= since.UnixMilli()
}

// Apply installs the requested update, rolling back if the new version
// doesn't bring the home screen back.
func (a *Applier) Apply(ctx context.Context) error {
	target, err := a.readRequest()
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil // nothing asked
		}
		a.status(InstallStatus{State: StateFailed, Message: "Bad update request: " + err.Error()})
		return err
	}
	fail := func(from string, err error) error {
		a.status(InstallStatus{State: StateFailed, Version: target.String(), From: from, Message: err.Error()})
		return err
	}
	if err := os.MkdirAll(a.WorkDir, 0o755); err != nil {
		return fail("", err)
	}
	from, err := a.installedVersion(ctx)
	if err != nil {
		return fail("", err)
	}
	prev, prevErr := ParseVersion(from)
	if prevErr == nil && target.Compare(prev) <= 0 {
		return fail(from, fmt.Errorf("%s is already installed", from))
	}

	a.status(InstallStatus{State: StateDownloading, Version: target.String(), From: from})
	newDeb := filepath.Join(a.WorkDir, "tvshell-new.deb")
	prevDeb := filepath.Join(a.WorkDir, "tvshell-previous.deb")
	defer func() { _ = os.Remove(newDeb); _ = os.Remove(prevDeb) }()
	if err := a.download(ctx, target, newDeb); err != nil {
		return fail(from, fmt.Errorf("download: %w", err))
	}
	if err := a.checkPackage(ctx, newDeb, target); err != nil {
		return fail(from, err)
	}
	// The running version, to roll back to.
	canRollBack := false
	if prevErr == nil {
		if err := a.download(ctx, prev, prevDeb); err != nil {
			a.Log.Warn("update: previous version not downloadable; no rollback", "err", err)
		} else if err := a.checkPackage(ctx, prevDeb, prev); err == nil {
			canRollBack = true
		}
	}

	a.status(InstallStatus{State: StateInstalling, Version: target.String(), From: from})
	started := a.Now()
	if err := a.install(ctx, newDeb, false); err != nil {
		return fail(from, err)
	}
	a.status(InstallStatus{State: StateRestarting, Version: target.String(), From: from})
	if a.healthy(ctx, target, started) {
		a.status(InstallStatus{State: StateDone, Version: target.String(), From: from})
		return nil
	}
	if !canRollBack {
		return fail(from, fmt.Errorf("%s didn't bring the home screen back, and %s can't be reinstalled automatically", target, from))
	}
	if err := a.install(ctx, prevDeb, true); err != nil {
		return fail(from, fmt.Errorf("%s didn't bring the home screen back, and going back to %s failed: %w", target, from, err))
	}
	a.status(InstallStatus{
		State: StateRolledBack, Version: target.String(), From: from,
		Message: fmt.Sprintf("%s didn't bring the home screen back within %s, so %s was put back.", target, a.HealthTimeout, from),
	})
	return errors.New("rolled back")
}
