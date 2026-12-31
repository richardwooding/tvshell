// Package update keeps tvshell up to date from its GitHub releases.
//
// It has two halves. The Updater runs inside tvshelld (unprivileged): it
// checks GitHub for a newer release, shows it in the admin, and, when asked,
// writes a request naming the version to install. The Applier runs as root
// in a separate service (tvshell-update.service, started by a path unit when
// the request appears): it downloads that version from GitHub itself,
// verifies it against the release's checksums, checks the package, installs
// it, waits for the home screen to come back and rolls back if it doesn't.
// tvshelld never hands root a package, only a version number.
package update

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// Version is a release version: major.minor.patch.
type Version struct{ Major, Minor, Patch int }

var versionRE = regexp.MustCompile(`^v?(\d{1,4})\.(\d{1,4})\.(\d{1,4})$`)

// ParseVersion parses "0.2.7" or "v0.2.7". Anything else, such as a
// development build ("dev", "0.2.8-dev"), is an error.
func ParseVersion(s string) (Version, error) {
	m := versionRE.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return Version{}, fmt.Errorf("not a release version: %q", s)
	}
	var v Version
	v.Major, _ = strconv.Atoi(m[1])
	v.Minor, _ = strconv.Atoi(m[2])
	v.Patch, _ = strconv.Atoi(m[3])
	return v, nil
}

func (v Version) String() string { return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch) }

// Compare returns -1, 0 or 1.
func (v Version) Compare(o Version) int {
	for _, d := range [3]int{v.Major - o.Major, v.Minor - o.Minor, v.Patch - o.Patch} {
		if d < 0 {
			return -1
		}
		if d > 0 {
			return 1
		}
	}
	return 0
}

// IsDev reports whether a version string is a development build, which
// never updates itself.
func IsDev(s string) bool {
	_, err := ParseVersion(s)
	return err != nil
}

// AssetName is the .deb a release publishes for an architecture, as
// goreleaser names it.
func AssetName(v Version, arch string) string {
	return fmt.Sprintf("tvshell_%s_linux_%s.deb", v, arch)
}
