// Package keys maps tvshell actions onto keyboard keys, both as DOM key
// events (for injection over the Chrome DevTools Protocol) and as Linux
// keycodes (for injection through a uinput virtual keyboard).
package keys

import "github.com/richardwooding/tvshell/internal/actions"

// Key describes one key in both worlds.
type Key struct {
	Key   string // DOM KeyboardEvent.key
	Code  string // DOM KeyboardEvent.code
	VK    int64  // Windows virtual key code (KeyboardEvent.keyCode)
	Text  string // text produced on keydown, if any
	Linux uint16 // Linux KEY_* code; 0 if not injectable via uinput
}

// Named keys, by DOM key name. App catalogue entries refer to these names.
var Named = map[string]Key{
	"ArrowUp":            {Key: "ArrowUp", Code: "ArrowUp", VK: 38, Linux: 103},
	"ArrowDown":          {Key: "ArrowDown", Code: "ArrowDown", VK: 40, Linux: 108},
	"ArrowLeft":          {Key: "ArrowLeft", Code: "ArrowLeft", VK: 37, Linux: 105},
	"ArrowRight":         {Key: "ArrowRight", Code: "ArrowRight", VK: 39, Linux: 106},
	"Enter":              {Key: "Enter", Code: "Enter", VK: 13, Text: "\r", Linux: 28},
	"Escape":             {Key: "Escape", Code: "Escape", VK: 27, Linux: 1},
	"Tab":                {Key: "Tab", Code: "Tab", VK: 9, Linux: 15},
	"Backspace":          {Key: "Backspace", Code: "Backspace", VK: 8, Linux: 14},
	"Space":              {Key: " ", Code: "Space", VK: 32, Text: " ", Linux: 57},
	"PageUp":             {Key: "PageUp", Code: "PageUp", VK: 33, Linux: 104},
	"PageDown":           {Key: "PageDown", Code: "PageDown", VK: 34, Linux: 109},
	"BrowserBack":        {Key: "BrowserBack", Code: "BrowserBack", VK: 166, Linux: 158},
	"ContextMenu":        {Key: "ContextMenu", Code: "ContextMenu", VK: 93, Linux: 127},
	"Info":               {Key: "Info", Code: "", VK: 457, Linux: 358},
	"MediaPlayPause":     {Key: "MediaPlayPause", Code: "MediaPlayPause", VK: 179, Linux: 164},
	"MediaPlay":          {Key: "MediaPlay", Code: "MediaPlay", VK: 250, Linux: 207},
	"MediaPause":         {Key: "MediaPause", Code: "MediaPause", VK: 19, Linux: 119},
	"MediaStop":          {Key: "MediaStop", Code: "MediaStop", VK: 178, Linux: 166},
	"MediaRewind":        {Key: "MediaRewind", Code: "MediaRewind", VK: 227, Linux: 168},
	"MediaFastForward":   {Key: "MediaFastForward", Code: "MediaFastForward", VK: 228, Linux: 208},
	"MediaTrackNext":     {Key: "MediaTrackNext", Code: "MediaTrackNext", VK: 176, Linux: 163},
	"MediaTrackPrevious": {Key: "MediaTrackPrevious", Code: "MediaTrackPrevious", VK: 177, Linux: 165},
	"AudioVolumeUp":      {Key: "AudioVolumeUp", Code: "AudioVolumeUp", VK: 175, Linux: 115},
	"AudioVolumeDown":    {Key: "AudioVolumeDown", Code: "AudioVolumeDown", VK: 174, Linux: 114},
	"AudioVolumeMute":    {Key: "AudioVolumeMute", Code: "AudioVolumeMute", VK: 173, Linux: 113},
	"ColorF0Red":         {Key: "ColorF0Red", VK: 403, Linux: 0x18e},
	"ColorF1Green":       {Key: "ColorF1Green", VK: 404, Linux: 0x18f},
	"ColorF2Yellow":      {Key: "ColorF2Yellow", VK: 405, Linux: 0x190},
	"ColorF3Blue":        {Key: "ColorF3Blue", VK: 406, Linux: 0x191},
	"0":                  {Key: "0", Code: "Digit0", VK: 48, Text: "0", Linux: 11},
	"1":                  {Key: "1", Code: "Digit1", VK: 49, Text: "1", Linux: 2},
	"2":                  {Key: "2", Code: "Digit2", VK: 50, Text: "2", Linux: 3},
	"3":                  {Key: "3", Code: "Digit3", VK: 51, Text: "3", Linux: 4},
	"4":                  {Key: "4", Code: "Digit4", VK: 52, Text: "4", Linux: 5},
	"5":                  {Key: "5", Code: "Digit5", VK: 53, Text: "5", Linux: 6},
	"6":                  {Key: "6", Code: "Digit6", VK: 54, Text: "6", Linux: 7},
	"7":                  {Key: "7", Code: "Digit7", VK: 55, Text: "7", Linux: 8},
	"8":                  {Key: "8", Code: "Digit8", VK: 56, Text: "8", Linux: 9},
	"9":                  {Key: "9", Code: "Digit9", VK: 57, Text: "9", Linux: 10},
}

// Defaults maps actions to key names for the shell UI. Home and Power are
// handled by the daemon and never injected.
var Defaults = map[actions.Action]string{
	actions.Up:          "ArrowUp",
	actions.Down:        "ArrowDown",
	actions.Left:        "ArrowLeft",
	actions.Right:       "ArrowRight",
	actions.OK:          "Enter",
	actions.Back:        "Escape",
	actions.Menu:        "ContextMenu",
	actions.Info:        "Info",
	actions.PlayPause:   "MediaPlayPause",
	actions.Play:        "MediaPlay",
	actions.Pause:       "MediaPause",
	actions.Stop:        "MediaStop",
	actions.Rewind:      "MediaRewind",
	actions.FastForward: "MediaFastForward",
	actions.Next:        "MediaTrackNext",
	actions.Previous:    "MediaTrackPrevious",
	actions.VolumeUp:    "AudioVolumeUp",
	actions.VolumeDown:  "AudioVolumeDown",
	actions.Mute:        "AudioVolumeMute",
	actions.Red:         "ColorF0Red",
	actions.Green:       "ColorF1Green",
	actions.Yellow:      "ColorF2Yellow",
	actions.Blue:        "ColorF3Blue",
	actions.Digit0:      "0",
	actions.Digit1:      "1",
	actions.Digit2:      "2",
	actions.Digit3:      "3",
	actions.Digit4:      "4",
	actions.Digit5:      "5",
	actions.Digit6:      "6",
	actions.Digit7:      "7",
	actions.Digit8:      "8",
	actions.Digit9:      "9",
}

// Resolve returns the key for an action, applying per-app overrides. An
// override of "" disables the action for that app.
func Resolve(a actions.Action, overrides map[actions.Action]string) (Key, bool) {
	name, ok := overrides[a]
	if !ok {
		name, ok = Defaults[a]
	}
	if !ok || name == "" {
		return Key{}, false
	}
	k, ok := Named[name]
	return k, ok
}

// Sink delivers keys to whatever currently has focus.
type Sink interface {
	Tap(k Key) error
}
