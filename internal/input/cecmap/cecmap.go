// Package cecmap maps HDMI-CEC remote keys to tvshell actions.
package cecmap

import (
	"github.com/richardwooding/cec"

	"github.com/richardwooding/tvshell/internal/actions"
)

var keys = map[cec.Key]actions.Action{
	cec.KeySelect:           actions.OK,
	cec.KeyUp:               actions.Up,
	cec.KeyDown:             actions.Down,
	cec.KeyLeft:             actions.Left,
	cec.KeyRight:            actions.Right,
	cec.KeyRootMenu:         actions.Home,
	cec.KeySetupMenu:        actions.Menu,
	cec.KeyContentsMenu:     actions.Menu,
	cec.KeyExit:             actions.Back,
	cec.KeyMediaTopMenu:     actions.Menu,
	cec.KeyMediaContextMenu: actions.Menu,
	cec.Key0:                actions.Digit0,
	cec.Key1:                actions.Digit1,
	cec.Key2:                actions.Digit2,
	cec.Key3:                actions.Digit3,
	cec.Key4:                actions.Digit4,
	cec.Key5:                actions.Digit5,
	cec.Key6:                actions.Digit6,
	cec.Key7:                actions.Digit7,
	cec.Key8:                actions.Digit8,
	cec.Key9:                actions.Digit9,
	cec.KeyDisplayInfo:      actions.Info,
	cec.KeyPower:            actions.Power,
	cec.KeyVolumeUp:         actions.VolumeUp,
	cec.KeyVolumeDown:       actions.VolumeDown,
	cec.KeyMute:             actions.Mute,
	cec.KeyPlay:             actions.Play,
	cec.KeyStop:             actions.Stop,
	cec.KeyPause:            actions.Pause,
	cec.KeyRewind:           actions.Rewind,
	cec.KeyFastForward:      actions.FastForward,
	cec.KeyForward:          actions.Next,
	cec.KeyBackward:         actions.Previous,
	cec.KeyEPG:              actions.Info,
	cec.KeyPlayFunction:     actions.Play,
	cec.KeyPausePlay:        actions.PlayPause,
	cec.KeyStopFunction:     actions.Stop,
	cec.KeyPowerToggle:      actions.Power,
	cec.KeyBlue:             actions.Blue,
	cec.KeyRed:              actions.Red,
	cec.KeyGreen:            actions.Green,
	cec.KeyYellow:           actions.Yellow,
	cec.KeyBack:             actions.Back,
}

// Action returns the action for a remote key.
func Action(k cec.Key) (actions.Action, bool) {
	a, ok := keys[k]
	return a, ok
}
