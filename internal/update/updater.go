package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"time"
)

// Paths shared by the two halves.
const (
	// RequestFile, in tvshelld's state directory, asks the Applier to
	// install a version. tvshell-update.path starts the Applier when it
	// appears.
	RequestFile = "update/request.json"
	// StatusDir is the Applier's own (root-owned) directory; its
	// status.json tells tvshelld how the last install went.
	StatusDir = "/var/lib/tvshell-update"
	// ServiceUnit is installed by the package; without it updates can't be
	// applied (development, other OSes).
	ServiceUnit = "/usr/lib/systemd/system/tvshell-update.service"
)

// Request is what tvshelld writes to RequestFile.
type Request struct {
	Version string    `json:"version"`
	At      time.Time `json:"at"`
}

// Install states, written by the Applier to status.json.
const (
	StateDownloading = "downloading"
	StateInstalling  = "installing"
	StateRestarting  = "restarting"
	StateDone        = "done"
	StateFailed      = "failed"
	StateRolledBack  = "rolled-back"
)

// InstallStatus is the Applier's report (status.json).
type InstallStatus struct {
	State   string    `json:"state"`
	Version string    `json:"version"`
	From    string    `json:"from,omitempty"`
	Message string    `json:"message,omitempty"`
	At      time.Time `json:"at"`
}

// Finished reports whether the install is over (one way or another).
func (s InstallStatus) Finished() bool {
	return s.State == StateDone || s.State == StateFailed || s.State == StateRolledBack
}

// Status is what the admin shows.
type Status struct {
	Current string `json:"current"`
	// Dev is set for development builds, which never update.
	Dev bool `json:"dev"`
	// Supported is false where updates can't be installed (no update
	// service: development machines, other OSes).
	Supported  bool       `json:"supported"`
	Auto       bool       `json:"auto"`
	Checking   bool       `json:"checking"`
	LastCheck  *time.Time `json:"lastCheck,omitempty"`
	CheckError string     `json:"checkError,omitempty"`
	Latest     *Release   `json:"latest,omitempty"`
	// Available: Latest is newer than Current and has a package for this
	// device.
	Available bool `json:"available"`
	// Requested is the version asked for and not yet picked up.
	Requested string `json:"requested,omitempty"`
	// Install is the last install's report, if any.
	Install *InstallStatus `json:"install,omitempty"`
}

// Options configures an Updater.
type Options struct {
	Current  string // the running version
	StateDir string // tvshelld's state directory
	APIBase  string // GitHub API root (tests)
	Token    string // optional GitHub token
	Client   *http.Client
	Log      *slog.Logger
	// StatusDir and ServiceUnit override the constants (tests).
	StatusDir   string
	ServiceUnit string
	Arch        string
	Now         func() time.Time
}

// Updater checks for and requests updates inside tvshelld.
type Updater struct {
	o Options

	mu        sync.Mutex
	auto      bool
	checking  bool
	lastCheck time.Time
	checkErr  string
	latest    *Release
	requested string
}

type settings struct {
	Auto bool `json:"auto"`
}

// NewUpdater loads saved settings.
func NewUpdater(o Options) *Updater {
	if o.APIBase == "" {
		o.APIBase = "https://api.github.com"
	}
	if o.Client == nil {
		o.Client = &http.Client{Timeout: 30 * time.Second}
	}
	if o.StatusDir == "" {
		o.StatusDir = StatusDir
	}
	if o.ServiceUnit == "" {
		o.ServiceUnit = ServiceUnit
	}
	if o.Arch == "" {
		o.Arch = runtime.GOARCH
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	u := &Updater{o: o}
	var s settings
	if b, err := os.ReadFile(u.settingsPath()); err == nil && json.Unmarshal(b, &s) == nil {
		u.auto = s.Auto
	}
	return u
}

func (u *Updater) settingsPath() string {
	return filepath.Join(u.o.StateDir, "update", "settings.json")
}
func (u *Updater) requestPath() string { return filepath.Join(u.o.StateDir, RequestFile) }

func (u *Updater) supported() bool {
	_, err := os.Stat(u.o.ServiceUnit)
	return err == nil
}

// installStatus reads the Applier's last report.
func (u *Updater) installStatus() *InstallStatus {
	b, err := os.ReadFile(filepath.Join(u.o.StatusDir, "status.json"))
	if err != nil {
		return nil
	}
	var s InstallStatus
	if json.Unmarshal(b, &s) != nil {
		return nil
	}
	return &s
}

// Status returns what the admin shows.
func (u *Updater) Status() Status {
	inst := u.installStatus()
	_, reqErr := os.Stat(u.requestPath())
	u.mu.Lock()
	defer u.mu.Unlock()
	st := Status{
		Current: u.o.Current, Dev: IsDev(u.o.Current), Supported: u.supported(),
		Auto: u.auto, Checking: u.checking, CheckError: u.checkErr, Latest: u.latest,
		Install: inst,
	}
	if !u.lastCheck.IsZero() {
		t := u.lastCheck
		st.LastCheck = &t
	}
	st.Available = u.availableLocked()
	if reqErr == nil {
		st.Requested = u.requested
		if st.Requested == "" {
			st.Requested = "?"
		}
	}
	return st
}

func (u *Updater) availableLocked() bool {
	if u.latest == nil || !u.latest.HasAsset {
		return false
	}
	cur, err := ParseVersion(u.o.Current)
	if err != nil {
		return false
	}
	lat, err := ParseVersion(u.latest.Version)
	return err == nil && lat.Compare(cur) > 0
}

// Check asks GitHub for the latest release.
func (u *Updater) Check(ctx context.Context) error {
	u.mu.Lock()
	if u.checking {
		u.mu.Unlock()
		return nil
	}
	u.checking = true
	u.mu.Unlock()

	rel, err := latestRelease(ctx, u.o.Client, u.o.APIBase, u.o.Token, u.o.Arch)

	u.mu.Lock()
	defer u.mu.Unlock()
	u.checking = false
	u.lastCheck = u.o.Now()
	if err != nil {
		u.checkErr = "Couldn't check for updates: " + err.Error()
		return err
	}
	u.checkErr = ""
	u.latest = rel
	return nil
}

// ErrNotAvailable is returned when asked to install something that isn't
// the available update.
var ErrNotAvailable = errors.New("that update isn't available: check for updates again")

// Install asks the Applier to install version, which must be the available
// update.
func (u *Updater) Install(version string) error {
	if IsDev(u.o.Current) {
		return errors.New("this is a development build: it doesn't update itself")
	}
	if !u.supported() {
		return errors.New("updates can't be installed on this device (no update service)")
	}
	if inst := u.installStatus(); inst != nil && !inst.Finished() && u.o.Now().Sub(inst.At) < 15*time.Minute {
		return fmt.Errorf("an update to %s is already being installed", inst.Version)
	}
	u.mu.Lock()
	ok := u.availableLocked() && u.latest.Version == version
	u.mu.Unlock()
	if !ok {
		return ErrNotAvailable
	}
	b, _ := json.Marshal(Request{Version: version, At: u.o.Now().UTC()})
	if err := writeFileAtomic(u.requestPath(), b, 0o644); err != nil {
		return fmt.Errorf("request the update: %w", err)
	}
	u.mu.Lock()
	u.requested = version
	u.mu.Unlock()
	u.o.Log.Info("update requested", "version", version, "from", u.o.Current)
	return nil
}

// SetAuto turns automatic installs on or off.
func (u *Updater) SetAuto(on bool) error {
	b, _ := json.Marshal(settings{Auto: on})
	if err := writeFileAtomic(u.settingsPath(), b, 0o644); err != nil {
		return err
	}
	u.mu.Lock()
	u.auto = on
	u.mu.Unlock()
	return nil
}

// Run checks for updates now and then, and installs automatically when
// that's on and quiet() says it's a good moment (night, TV off, nothing
// playing).
func (u *Updater) Run(ctx context.Context, quiet func() bool) {
	const (
		firstCheck = 2 * time.Minute // let boot settle; never on the boot path
		every      = 12 * time.Hour
		autoTick   = 10 * time.Minute
	)
	check := time.NewTimer(firstCheck)
	defer check.Stop()
	tick := time.NewTicker(autoTick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-check.C:
			cctx, cancel := context.WithTimeout(ctx, time.Minute)
			if err := u.Check(cctx); err != nil {
				u.o.Log.Info("update check failed", "err", err)
			}
			cancel()
			check.Reset(every)
		case <-tick.C:
			st := u.Status()
			if st.Auto && st.Available && st.Supported && st.Requested == "" && quiet() {
				if err := u.Install(st.Latest.Version); err != nil {
					u.o.Log.Info("automatic update not started", "err", err)
				}
			}
		}
	}
}

func writeFileAtomic(path string, b []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, mode); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
