package cec

import "github.com/richardwooding/tvshell/internal/actions"

// UI command codes carried by <User Control Pressed> (CEC 1.4b table 27).
var uiCommands = map[byte]actions.Action{
	0x00: actions.OK, // Select
	0x01: actions.Up,
	0x02: actions.Down,
	0x03: actions.Left,
	0x04: actions.Right,
	0x09: actions.Home, // Root Menu
	0x0a: actions.Menu, // Setup Menu
	0x0b: actions.Menu, // Contents Menu
	0x0d: actions.Back, // Exit
	0x10: actions.Menu, // Media Top Menu
	0x11: actions.Menu, // Media Context-sensitive Menu
	0x20: actions.Digit0,
	0x21: actions.Digit1,
	0x22: actions.Digit2,
	0x23: actions.Digit3,
	0x24: actions.Digit4,
	0x25: actions.Digit5,
	0x26: actions.Digit6,
	0x27: actions.Digit7,
	0x28: actions.Digit8,
	0x29: actions.Digit9,
	0x35: actions.Info, // Display Information
	0x40: actions.Power,
	0x41: actions.VolumeUp,
	0x42: actions.VolumeDown,
	0x43: actions.Mute,
	0x44: actions.Play,
	0x45: actions.Stop,
	0x46: actions.Pause,
	0x48: actions.Rewind,
	0x49: actions.FastForward,
	0x4b: actions.Next,     // Forward
	0x4c: actions.Previous, // Backward
	0x53: actions.Info,     // Electronic Program Guide
	0x60: actions.Play,     // Play Function
	0x61: actions.PlayPause,
	0x64: actions.Stop,  // Stop Function
	0x6b: actions.Power, // Power Toggle Function
	0x71: actions.Blue,  // F1
	0x72: actions.Red,   // F2
	0x73: actions.Green, // F3
	0x74: actions.Yellow,
	0x91: actions.Back, // Return (CEC 2.0 "Back")
}

// ActionForUICommand maps a UI command code to an action.
func ActionForUICommand(code byte) (actions.Action, bool) {
	a, ok := uiCommands[code]
	return a, ok
}
