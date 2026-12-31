package gamepad

import (
	"slices"
	"testing"

	"github.com/richardwooding/tvshell/internal/actions"
)

func press(a actions.Action) actions.Edge {
	return actions.Edge{Action: a, Pressed: true, Source: actions.SourceGamepad}
}
func release(a actions.Action) actions.Edge {
	return actions.Edge{Action: a, Pressed: false, Source: actions.SourceGamepad}
}

func TestButtons(t *testing.T) {
	tr := NewTranslator(nil, nil)
	if got := tr.Translate(Event{evKey, btnSouth, 1}); !slices.Equal(got, []actions.Edge{press(actions.OK)}) {
		t.Fatalf("got %v", got)
	}
	if got := tr.Translate(Event{evKey, btnSouth, 2}); got != nil {
		t.Fatalf("autorepeat should be ignored, got %v", got)
	}
	if got := tr.Translate(Event{evKey, btnSouth, 0}); !slices.Equal(got, []actions.Edge{release(actions.OK)}) {
		t.Fatalf("got %v", got)
	}
	if got := tr.Translate(Event{evKey, btnMode, 1}); !slices.Equal(got, []actions.Edge{press(actions.Home)}) {
		t.Fatalf("got %v", got)
	}
	if got := tr.Translate(Event{evKey, 0x2ff, 1}); got != nil {
		t.Fatalf("unmapped key produced %v", got)
	}
}

func TestHat(t *testing.T) {
	tr := NewTranslator(nil, nil)
	steps := []struct {
		ev   Event
		want []actions.Edge
	}{
		{Event{evAbs, absHat0X, -1}, []actions.Edge{press(actions.Left)}},
		{Event{evAbs, absHat0X, 1}, []actions.Edge{release(actions.Left), press(actions.Right)}},
		{Event{evAbs, absHat0X, 0}, []actions.Edge{release(actions.Right)}},
		{Event{evAbs, absHat0Y, 1}, []actions.Edge{press(actions.Down)}},
		{Event{evAbs, absHat0Y, 1}, nil},
	}
	for i, s := range steps {
		if got := tr.Translate(s.ev); !slices.Equal(got, s.want) {
			t.Fatalf("step %d: got %v, want %v", i, got, s.want)
		}
	}
}

func TestStickHysteresis(t *testing.T) {
	tr := NewTranslator(nil, map[uint16]AxisRange{absX: {-32768, 32767}, absY: {0, 255}})
	steps := []struct {
		ev   Event
		want []actions.Edge
	}{
		{Event{evAbs, absX, 10000}, nil},                                  // ~0.3: dead zone
		{Event{evAbs, absX, 25000}, []actions.Edge{press(actions.Right)}}, // ~0.76
		{Event{evAbs, absX, 15000}, nil},                                  // ~0.46: still held (hysteresis)
		{Event{evAbs, absX, 2000}, []actions.Edge{release(actions.Right)}},
		{Event{evAbs, absY, 0}, []actions.Edge{press(actions.Up)}}, // 0..255 axis, 0 = full up
		{Event{evAbs, absY, 128}, []actions.Edge{release(actions.Up)}},
	}
	for i, s := range steps {
		if got := tr.Translate(s.ev); !slices.Equal(got, s.want) {
			t.Fatalf("step %d: got %v, want %v", i, got, s.want)
		}
	}
}

func TestReleaseAll(t *testing.T) {
	tr := NewTranslator(nil, nil)
	tr.Translate(Event{evAbs, absHat0Y, -1})
	got := tr.ReleaseAll()
	if !slices.Equal(got, []actions.Edge{release(actions.Up)}) {
		t.Fatalf("got %v", got)
	}
}

func TestIsGamepad(t *testing.T) {
	if !IsGamepad([]uint16{0x1e, btnSouth}) {
		t.Fatal("expected gamepad")
	}
	if IsGamepad([]uint16{0x1e, 0x1f}) {
		t.Fatal("keyboard is not a gamepad")
	}
}

func TestNintendoSwapsAAndB(t *testing.T) {
	// Switch controllers: A (east, right) selects and B (south, bottom) goes back.
	n := ButtonsFor(vendorNintendo)
	if n[btnEast] != actions.OK || n[btnSouth] != actions.Back {
		t.Fatalf("nintendo: east=%v south=%v", n[btnEast], n[btnSouth])
	}
	if n[btnMode] != actions.Home || n[btnDpadUp] != actions.Up {
		t.Fatal("nintendo mapping lost other buttons")
	}
	// Everyone else (PlayStation 0x054c, Xbox 0x045e): bottom button selects.
	for _, v := range []uint16{0x054c, 0x045e, 0} {
		m := ButtonsFor(v)
		if m[btnSouth] != actions.OK || m[btnEast] != actions.Back {
			t.Fatalf("vendor %#x: south=%v east=%v", v, m[btnSouth], m[btnEast])
		}
	}
	// The shared default is never modified.
	if DefaultButtons[btnSouth] != actions.OK {
		t.Fatal("DefaultButtons was changed")
	}
}
