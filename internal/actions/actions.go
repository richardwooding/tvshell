// Package actions defines the semantic input vocabulary of tvshell and the
// router that turns raw press/release edges from every input source (HDMI-CEC
// remote, gamepad, keyboard, virtual remote) into discrete triggers.
package actions

// Action is a semantic, source-independent input.
type Action string

const (
	Up          Action = "up"
	Down        Action = "down"
	Left        Action = "left"
	Right       Action = "right"
	OK          Action = "ok"
	Back        Action = "back"
	Home        Action = "home"
	Menu        Action = "menu"
	Info        Action = "info"
	PlayPause   Action = "playpause"
	Play        Action = "play"
	Pause       Action = "pause"
	Stop        Action = "stop"
	Rewind      Action = "rewind"
	FastForward Action = "fastforward"
	Next        Action = "next"
	Previous    Action = "previous"
	VolumeUp    Action = "volumeup"
	VolumeDown  Action = "volumedown"
	Mute        Action = "mute"
	Power       Action = "power"
	Red         Action = "red"
	Green       Action = "green"
	Yellow      Action = "yellow"
	Blue        Action = "blue"
	Digit0      Action = "0"
	Digit1      Action = "1"
	Digit2      Action = "2"
	Digit3      Action = "3"
	Digit4      Action = "4"
	Digit5      Action = "5"
	Digit6      Action = "6"
	Digit7      Action = "7"
	Digit8      Action = "8"
	Digit9      Action = "9"
)

// All lists every known action, in a stable order.
var All = []Action{
	Up, Down, Left, Right, OK, Back, Home, Menu, Info,
	PlayPause, Play, Pause, Stop, Rewind, FastForward, Next, Previous,
	VolumeUp, VolumeDown, Mute, Power,
	Red, Green, Yellow, Blue,
	Digit0, Digit1, Digit2, Digit3, Digit4, Digit5, Digit6, Digit7, Digit8, Digit9,
}

var known = func() map[Action]bool {
	m := make(map[Action]bool, len(All))
	for _, a := range All {
		m[a] = true
	}
	return m
}()

// Valid reports whether a is a known action.
func Valid(a Action) bool { return known[a] }

// Repeatable reports whether holding the action should auto-repeat.
func Repeatable(a Action) bool {
	switch a {
	case Up, Down, Left, Right, VolumeUp, VolumeDown, Rewind, FastForward:
		return true
	}
	return false
}

// Source identifies where an input came from.
type Source string

const (
	SourceCEC      Source = "cec"
	SourceGamepad  Source = "gamepad"
	SourceKeyboard Source = "keyboard"
	SourceRemote   Source = "remote" // the virtual remote in the admin web UI
)

// Edge is a raw press or release reported by an input source.
type Edge struct {
	Action  Action
	Pressed bool
	Source  Source
}

// Trigger is a discrete action produced by the Router.
type Trigger struct {
	Action Action `json:"action"`
	Source Source `json:"source"`
	Repeat bool   `json:"repeat,omitempty"` // produced by holding the input
	Long   bool   `json:"long,omitempty"`   // produced by a long press
}
