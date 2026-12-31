// Package bluetooth pairs Bluetooth controllers (and keyboards) through
// BlueZ, the Linux Bluetooth service, over D-Bus. It powers the adapter on
// when asked, searches for devices, pairs, trusts and connects them, and
// forgets them. Trusted devices then reconnect by themselves, e.g. when a
// controller's PS or Home button is pressed.
//
// The OS-independent parts live here so they can be tested anywhere; the
// BlueZ client is in bluez_linux.go.
package bluetooth

import (
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// ErrUnavailable is returned where there is no Bluetooth (no adapter, no
// BlueZ, or not Linux).
var ErrUnavailable = errors.New("bluetooth isn't available on this device")

// ErrNoDevice is returned for an address BlueZ doesn't know.
var ErrNoDevice = errors.New("no such Bluetooth device: search again")

// Device is a Bluetooth device as shown in the admin.
type Device struct {
	Address   string `json:"address"`
	Name      string `json:"name"`
	Kind      string `json:"kind,omitempty"` // controller, keyboard, pointer; "" for others
	Paired    bool   `json:"paired"`
	Connected bool   `json:"connected"`
	// Battery is the charge in percent, when the controller's driver
	// reports it (DualShock/DualSense, Switch controllers).
	Battery *int `json:"battery,omitempty"`
	// Pairing is set while a pairing with this device is in progress.
	Pairing bool `json:"pairing,omitempty"`
}

// Status is the adapter state and the devices worth showing: everything
// paired, plus controllers and keyboards found while searching.
type Status struct {
	Available bool     `json:"available"`
	Powered   bool     `json:"powered"`
	Scanning  bool     `json:"scanning"`
	Devices   []Device `json:"devices"`
}

var addrRE = regexp.MustCompile(`^([0-9A-F]{2}:){5}[0-9A-F]{2}$`)

// NormalizeAddress upper-cases a Bluetooth address and checks its form.
func NormalizeAddress(a string) (string, bool) {
	a = strings.ToUpper(strings.TrimSpace(a))
	return a, addrRE.MatchString(a)
}

// kindOf maps BlueZ's Icon property (from the device class) to a kind.
func kindOf(icon string) string {
	switch icon {
	case "input-gaming":
		return "controller"
	case "input-keyboard":
		return "keyboard"
	case "input-mouse", "input-tablet":
		return "pointer"
	}
	return ""
}

// show reports whether a device belongs in the list: anything paired, and
// named input devices found while searching (unnamed ones are noise).
func show(d Device, named bool) bool {
	return d.Paired || (d.Kind != "" && named)
}

// sortDevices puts paired devices first, connected ones first among them,
// then sorts by name.
func sortDevices(ds []Device) {
	rank := func(d Device) int {
		switch {
		case d.Paired && d.Connected:
			return 0
		case d.Paired:
			return 1
		}
		return 2
	}
	slices.SortFunc(ds, func(a, b Device) int {
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra - rb
		}
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.Address, b.Address)
	})
}

// powerSupplyDir is where Linux lists batteries; a var for tests.
var powerSupplyDir = "/sys/class/power_supply"

// batteryFor finds a controller's battery level. The kernel's controller
// drivers name the battery after the controller's address, e.g.
// ps-controller-battery-a0:b1:c2:d3:e4:f5.
func batteryFor(addr string) *int {
	entries, err := os.ReadDir(powerSupplyDir)
	if err != nil {
		return nil
	}
	want := strings.ToLower(addr)
	for _, e := range entries {
		if !strings.Contains(strings.ToLower(e.Name()), want) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(powerSupplyDir, e.Name(), "capacity"))
		if err != nil {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil || n < 0 || n > 100 {
			continue
		}
		return &n
	}
	return nil
}

// rfkillDir lists radio kill switches; a var for tests.
var rfkillDir = "/sys/class/rfkill"

// bluetoothBlocked reports whether a Bluetooth radio is soft-blocked
// (switched off in software, as Raspberry Pi OS ships it).
func bluetoothBlocked() bool {
	entries, _ := os.ReadDir(rfkillDir)
	for _, e := range entries {
		dir := filepath.Join(rfkillDir, e.Name())
		t, _ := os.ReadFile(filepath.Join(dir, "type"))
		s, _ := os.ReadFile(filepath.Join(dir, "soft"))
		if strings.TrimSpace(string(t)) == "bluetooth" && strings.TrimSpace(string(s)) == "1" {
			return true
		}
	}
	return false
}

// rfkillUnblockBluetooth is the rfkill event (struct rfkill_event, the
// 8-byte v1 layout) that lifts the soft block on every Bluetooth radio:
// idx 0, type RFKILL_TYPE_BLUETOOTH (2), op RFKILL_OP_CHANGE_ALL (3),
// soft 0, hard 0.
var rfkillUnblockBluetooth = []byte{0, 0, 0, 0, 2, 3, 0, 0}
