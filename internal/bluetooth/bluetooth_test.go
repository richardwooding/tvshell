package bluetooth

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeAddress(t *testing.T) {
	for in, want := range map[string]bool{
		"a0:b1:c2:d3:e4:f5": true, " A0:B1:C2:D3:E4:F5 ": true,
		"A0:B1:C2:D3:E4": false, "A0-B1-C2-D3-E4-F5": false, "../hci0": false, "": false,
	} {
		got, ok := NormalizeAddress(in)
		if ok != want {
			t.Errorf("NormalizeAddress(%q) ok = %v", in, ok)
		}
		if ok && got != "A0:B1:C2:D3:E4:F5" {
			t.Errorf("NormalizeAddress(%q) = %q", in, got)
		}
	}
}

func TestKindAndShow(t *testing.T) {
	if kindOf("input-gaming") != "controller" || kindOf("input-keyboard") != "keyboard" || kindOf("audio-headset") != "" {
		t.Fatal("kindOf")
	}
	cases := []struct {
		d     Device
		named bool
		want  bool
	}{
		{Device{Kind: "controller"}, true, true},      // found controller
		{Device{Kind: "controller"}, false, false},    // unnamed: noise
		{Device{Kind: ""}, true, false},               // a phone or speaker nearby
		{Device{Kind: "", Paired: true}, false, true}, // anything paired stays visible
	}
	for _, c := range cases {
		if got := show(c.d, c.named); got != c.want {
			t.Errorf("show(%+v, %v) = %v", c.d, c.named, got)
		}
	}
}

func TestSortDevices(t *testing.T) {
	ds := []Device{
		{Name: "zeta found", Address: "1"},
		{Name: "Pro Controller", Address: "2", Paired: true},
		{Name: "DualSense", Address: "3", Paired: true, Connected: true},
		{Name: "alpha found", Address: "4"},
	}
	sortDevices(ds)
	var got []string
	for _, d := range ds {
		got = append(got, d.Address)
	}
	if want := "3241"; joined(got) != want {
		t.Fatalf("order %v, want %s", got, want)
	}
}

func joined(s []string) (out string) {
	for _, x := range s {
		out += x
	}
	return
}

func TestBatteryFor(t *testing.T) {
	dir := t.TempDir()
	powerSupplyDir = dir
	t.Cleanup(func() { powerSupplyDir = "/sys/class/power_supply" })
	mk := func(name, capacity string) {
		os.MkdirAll(filepath.Join(dir, name), 0o755)
		os.WriteFile(filepath.Join(dir, name, "capacity"), []byte(capacity), 0o644)
	}
	mk("ps-controller-battery-a0:b1:c2:d3:e4:f5", "80\n")
	mk("nintendo_switch_controller_battery_11:22:33:44:55:66", "bogus")
	mk("BAT0", "50")
	if b := batteryFor("A0:B1:C2:D3:E4:F5"); b == nil || *b != 80 {
		t.Fatalf("dualsense battery = %v", b)
	}
	if b := batteryFor("11:22:33:44:55:66"); b != nil {
		t.Fatalf("unreadable capacity should be nil, got %d", *b)
	}
	if b := batteryFor("99:99:99:99:99:99"); b != nil {
		t.Fatal("unknown controller has a battery")
	}
}

func TestBluetoothBlocked(t *testing.T) {
	dir := t.TempDir()
	rfkillDir = dir
	t.Cleanup(func() { rfkillDir = "/sys/class/rfkill" })
	mk := func(name, typ, soft string) {
		os.MkdirAll(filepath.Join(dir, name), 0o755)
		os.WriteFile(filepath.Join(dir, name, "type"), []byte(typ+"\n"), 0o644)
		os.WriteFile(filepath.Join(dir, name, "soft"), []byte(soft+"\n"), 0o644)
	}
	mk("rfkill1", "wlan", "1")
	if bluetoothBlocked() {
		t.Fatal("a blocked Wi-Fi radio isn't Bluetooth")
	}
	mk("rfkill0", "bluetooth", "1")
	if !bluetoothBlocked() {
		t.Fatal("blocked bluetooth not seen")
	}
}

func TestRfkillEvent(t *testing.T) {
	// struct rfkill_event v1: idx u32, type u8, op u8, soft u8, hard u8.
	e := rfkillUnblockBluetooth
	if len(e) != 8 || e[4] != 2 || e[5] != 3 || e[6] != 0 {
		t.Fatalf("bad rfkill event % x", e)
	}
}
