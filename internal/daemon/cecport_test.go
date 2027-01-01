package daemon

import (
	"testing"

	"github.com/richardwooding/cec"
)

func TestCECPath(t *testing.T) {
	defer func(d func() []string, r func(string) (cec.PhysAddr, error)) { cecDevices, readPhysAddr = d, r }(cecDevices, readPhysAddr)
	var phys map[string]cec.PhysAddr
	cecDevices = func() []string {
		var out []string
		for p := range phys {
			out = append(out, p)
		}
		return out
	}
	readPhysAddr = func(p string) (cec.PhysAddr, error) { return phys[p], nil }

	d := &Daemon{cfg: Defaults()}
	cases := []struct {
		name string
		phys map[string]cec.PhysAddr
		want string
	}{
		{"TV on the first port", map[string]cec.PhysAddr{"/dev/cec0": 0x1000, "/dev/cec1": cec.InvalidPhysAddr}, "/dev/cec0"},
		{"TV on the second port", map[string]cec.PhysAddr{"/dev/cec0": cec.InvalidPhysAddr, "/dev/cec1": 0x3000}, "/dev/cec1"},
		{"no TV: the first port", map[string]cec.PhysAddr{"/dev/cec1": cec.InvalidPhysAddr, "/dev/cec0": cec.InvalidPhysAddr}, "/dev/cec0"},
		{"no CEC devices", map[string]cec.PhysAddr{}, "/dev/cec0"},
	}
	for _, c := range cases {
		phys = c.phys
		if got := d.cecPath(); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}

	// A device named in the config always wins.
	phys = map[string]cec.PhysAddr{"/dev/cec0": cec.InvalidPhysAddr, "/dev/cec1": 0x3000}
	d.cfg.CEC.Device = "/dev/cec0"
	if got := d.cecPath(); got != "/dev/cec0" {
		t.Errorf("configured device: %s", got)
	}
}
