package keys

import (
	"testing"

	"github.com/richardwooding/tvshell/internal/actions"
)

func TestEveryDefaultIsNamed(t *testing.T) {
	for a, name := range Defaults {
		if _, ok := Named[name]; !ok {
			t.Errorf("action %s maps to unknown key %q", a, name)
		}
	}
}

func TestReservedActionsAreNotInjected(t *testing.T) {
	for _, a := range []actions.Action{actions.Home, actions.Power} {
		if _, ok := Resolve(a, nil); ok {
			t.Errorf("%s must not be injected", a)
		}
	}
}

func TestOverrides(t *testing.T) {
	k, ok := Resolve(actions.Back, map[actions.Action]string{actions.Back: "BrowserBack"})
	if !ok || k.Key != "BrowserBack" {
		t.Fatalf("got %+v %v", k, ok)
	}
	if _, ok := Resolve(actions.Menu, map[actions.Action]string{actions.Menu: ""}); ok {
		t.Fatal("empty override should disable")
	}
	if k, _ := Resolve(actions.OK, nil); k.Text != "\r" {
		t.Fatal("Enter should carry text")
	}
}
