package cecmap

import (
	"testing"

	"github.com/richardwooding/cec"

	"github.com/richardwooding/tvshell/internal/actions"
)

func TestAction(t *testing.T) {
	for k, want := range map[cec.Key]actions.Action{
		cec.KeySelect: actions.OK, cec.KeyRootMenu: actions.Home, cec.KeyExit: actions.Back,
		cec.KeyBack: actions.Back, cec.KeyPausePlay: actions.PlayPause, cec.KeyBlue: actions.Blue,
	} {
		if got, ok := Action(k); !ok || got != want {
			t.Errorf("Action(%v) = %v, %v; want %v", k, got, ok, want)
		}
	}
	if _, ok := Action(cec.KeyEject); ok {
		t.Error("unmapped keys must report false")
	}
}
