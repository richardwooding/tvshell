// Package gamepad turns Linux evdev gamepad events into tvshell action edges.
//
// The Translator is OS-independent so it can be unit tested anywhere; the
// device scanner in scan_linux.go feeds it.
package gamepad

import "github.com/richardwooding/tvshell/internal/actions"

// Linux input event types and codes (include/uapi/linux/input-event-codes.h).
const (
	evKey = 0x01
	evAbs = 0x03

	btnSouth  = 0x130 // A / Cross
	btnEast   = 0x131 // B / Circle
	btnNorth  = 0x133 // Y / Triangle
	btnWest   = 0x134 // X / Square
	btnTL     = 0x136
	btnTR     = 0x137
	btnSelect = 0x13a
	btnStart  = 0x13b
	btnMode   = 0x13c // Guide / PS / Home

	btnDpadUp    = 0x220
	btnDpadDown  = 0x221
	btnDpadLeft  = 0x222
	btnDpadRight = 0x223

	absX     = 0x00
	absY     = 0x01
	absHat0X = 0x10
	absHat0Y = 0x11
)

// Event is the subset of an evdev input_event the translator needs.
type Event struct {
	Type  uint16
	Code  uint16
	Value int32
}

// AxisRange describes an absolute axis.
type AxisRange struct{ Min, Max int32 }

// DefaultButtons is the standard mapping for Xbox/PlayStation/8BitDo pads
// using the Linux gamepad layout (Documentation/input/gamepad.rst).
var DefaultButtons = map[uint16]actions.Action{
	btnSouth:     actions.OK,
	btnEast:      actions.Back,
	btnNorth:     actions.Info,
	btnWest:      actions.PlayPause,
	btnTL:        actions.Previous,
	btnTR:        actions.Next,
	btnSelect:    actions.Back,
	btnStart:     actions.Menu,
	btnMode:      actions.Home,
	btnDpadUp:    actions.Up,
	btnDpadDown:  actions.Down,
	btnDpadLeft:  actions.Left,
	btnDpadRight: actions.Right,
}

// vendorNintendo is the USB vendor ID of Nintendo controllers.
const vendorNintendo = 0x057e

// ButtonsFor returns the button mapping for a controller by USB vendor ID.
//
// Linux names face buttons by position (south is the bottom one), and the
// default mapping selects with the bottom button: Cross on PlayStation, A on
// Xbox. Nintendo puts A on the right and B at the bottom, and on a Switch A
// selects and B goes back, so Nintendo controllers get those two swapped:
// each controller works the way its own console does.
func ButtonsFor(vendor uint16) map[uint16]actions.Action {
	if vendor != vendorNintendo {
		return DefaultButtons
	}
	m := make(map[uint16]actions.Action, len(DefaultButtons))
	for k, v := range DefaultButtons {
		m[k] = v
	}
	m[btnEast], m[btnSouth] = DefaultButtons[btnSouth], DefaultButtons[btnEast]
	return m
}

// Translator converts one gamepad's events into edges.
type Translator struct {
	buttons map[uint16]actions.Action
	axes    map[uint16]AxisRange
	// held direction per axis pair, so a stick or hat produces clean
	// press/release edges.
	dir map[uint16]actions.Action
}

// NewTranslator creates a translator. axes gives the ranges of the left
// stick axes, if present; a nil map disables the stick.
func NewTranslator(buttons map[uint16]actions.Action, axes map[uint16]AxisRange) *Translator {
	if buttons == nil {
		buttons = DefaultButtons
	}
	return &Translator{buttons: buttons, axes: axes, dir: map[uint16]actions.Action{}}
}

const (
	pressThreshold   = 0.6
	releaseThreshold = 0.35
)

// Translate returns the edges produced by one event.
func (t *Translator) Translate(e Event) []actions.Edge {
	switch e.Type {
	case evKey:
		a, ok := t.buttons[e.Code]
		if !ok {
			return nil
		}
		switch e.Value {
		case 1:
			return []actions.Edge{{Action: a, Pressed: true, Source: actions.SourceGamepad}}
		case 0:
			return []actions.Edge{{Action: a, Pressed: false, Source: actions.SourceGamepad}}
		}
		return nil // 2 = kernel autorepeat; the router repeats itself
	case evAbs:
		switch e.Code {
		case absHat0X:
			return t.setDir(absHat0X, hatDir(e.Value, actions.Left, actions.Right))
		case absHat0Y:
			return t.setDir(absHat0Y, hatDir(e.Value, actions.Up, actions.Down))
		case absX, absY:
			r, ok := t.axes[e.Code]
			if !ok || r.Max <= r.Min {
				return nil
			}
			neg, pos := actions.Left, actions.Right
			if e.Code == absY {
				neg, pos = actions.Up, actions.Down
			}
			return t.stick(e.Code, normalise(e.Value, r), neg, pos)
		}
	}
	return nil
}

func hatDir(v int32, neg, pos actions.Action) actions.Action {
	switch {
	case v < 0:
		return neg
	case v > 0:
		return pos
	}
	return ""
}

// normalise maps an axis value to [-1, 1].
func normalise(v int32, r AxisRange) float64 {
	mid := (float64(r.Min) + float64(r.Max)) / 2
	half := (float64(r.Max) - float64(r.Min)) / 2
	return (float64(v) - mid) / half
}

func (t *Translator) stick(axis uint16, v float64, neg, pos actions.Action) []actions.Edge {
	cur := t.dir[axis]
	abs := v
	if abs < 0 {
		abs = -abs
	}
	want := cur
	switch {
	case abs >= pressThreshold && v < 0:
		want = neg
	case abs >= pressThreshold && v > 0:
		want = pos
	case abs < releaseThreshold:
		want = ""
	}
	return t.setDir(axis, want)
}

func (t *Translator) setDir(axis uint16, want actions.Action) []actions.Edge {
	cur := t.dir[axis]
	if cur == want {
		return nil
	}
	var out []actions.Edge
	if cur != "" {
		out = append(out, actions.Edge{Action: cur, Pressed: false, Source: actions.SourceGamepad})
	}
	if want != "" {
		out = append(out, actions.Edge{Action: want, Pressed: true, Source: actions.SourceGamepad})
	}
	t.dir[axis] = want
	return out
}

// ReleaseAll returns release edges for every held direction, used when the
// device disappears.
func (t *Translator) ReleaseAll() []actions.Edge {
	var out []actions.Edge
	for axis, a := range t.dir {
		if a != "" {
			out = append(out, actions.Edge{Action: a, Pressed: false, Source: actions.SourceGamepad})
		}
		delete(t.dir, axis)
	}
	return out
}

// IsGamepad reports whether a device with the given key capabilities looks
// like a gamepad (it has the south face button or a gamepad trigger).
func IsGamepad(keyCodes []uint16) bool {
	for _, c := range keyCodes {
		if c == btnSouth || c == btnMode || c == btnStart {
			return true
		}
	}
	return false
}
