package actions

import (
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

type recorder struct {
	mu sync.Mutex
	ts []Trigger
}

func (r *recorder) emit(t Trigger) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.ts = append(r.ts, t)
}

func (r *recorder) got() []Trigger {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.ts)
}

func TestTapEmitsOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rec := &recorder{}
		r := NewRouter(DefaultRouterConfig(), rec.emit)
		r.Handle(Edge{Action: OK, Pressed: true, Source: SourceGamepad})
		time.Sleep(2 * time.Second) // OK is not repeatable
		r.Handle(Edge{Action: OK, Pressed: false, Source: SourceGamepad})
		synctest.Wait()
		want := []Trigger{{Action: OK, Source: SourceGamepad}}
		if got := rec.got(); !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})
}

func TestDirectionalRepeat(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := DefaultRouterConfig()
		rec := &recorder{}
		r := NewRouter(cfg, rec.emit)
		r.Handle(Edge{Action: Down, Pressed: true, Source: SourceGamepad})
		// initial + repeats at 400, 510, 620
		time.Sleep(cfg.RepeatDelay + 2*cfg.RepeatInterval + time.Millisecond)
		r.Handle(Edge{Action: Down, Pressed: false, Source: SourceGamepad})
		time.Sleep(time.Second)
		synctest.Wait()
		got := rec.got()
		if len(got) != 4 {
			t.Fatalf("got %d triggers (%v), want 4", len(got), got)
		}
		if got[0].Repeat || !got[1].Repeat || !got[3].Repeat {
			t.Fatalf("repeat flags wrong: %v", got)
		}
	})
}

func TestShortBackIsBack(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rec := &recorder{}
		r := NewRouter(DefaultRouterConfig(), rec.emit)
		r.Handle(Edge{Action: Back, Pressed: true, Source: SourceGamepad})
		time.Sleep(200 * time.Millisecond)
		if len(rec.got()) != 0 {
			t.Fatal("back must not fire on press")
		}
		r.Handle(Edge{Action: Back, Pressed: false, Source: SourceGamepad})
		synctest.Wait()
		want := []Trigger{{Action: Back, Source: SourceGamepad}}
		if got := rec.got(); !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})
}

func TestLongBackIsHome(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := DefaultRouterConfig()
		rec := &recorder{}
		r := NewRouter(cfg, rec.emit)
		r.Handle(Edge{Action: Back, Pressed: true, Source: SourceKeyboard})
		time.Sleep(cfg.LongPress + time.Millisecond)
		r.Handle(Edge{Action: Back, Pressed: false, Source: SourceKeyboard})
		synctest.Wait()
		want := []Trigger{{Action: Home, Source: SourceKeyboard, Long: true}}
		if got := rec.got(); !slices.Equal(got, want) {
			t.Fatalf("got %v, want %v", got, want)
		}
	})
}

func TestCECRepeatedPressesDoNotDuplicate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		rec := &recorder{}
		r := NewRouter(DefaultRouterConfig(), rec.emit)
		// TV sends User Control Pressed every 200ms while OK is held.
		for range 5 {
			r.Handle(Edge{Action: OK, Pressed: true, Source: SourceCEC})
			time.Sleep(200 * time.Millisecond)
		}
		r.Handle(Edge{Action: OK, Pressed: false, Source: SourceCEC})
		synctest.Wait()
		if got := rec.got(); len(got) != 1 {
			t.Fatalf("got %v, want a single OK", got)
		}
	})
}

func TestCECWatchdogReleasesStuckKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		cfg := DefaultRouterConfig()
		rec := &recorder{}
		r := NewRouter(cfg, rec.emit)
		r.Handle(Edge{Action: Right, Pressed: true, Source: SourceCEC})
		// No release ever arrives. The watchdog fires at 600ms; repeats at
		// 400 and 510 happen before it.
		time.Sleep(5 * time.Second)
		synctest.Wait()
		got := rec.got()
		if len(got) != 3 {
			t.Fatalf("got %d triggers (%v), want 3: watchdog should stop repeat", len(got), got)
		}
		// A new press after the watchdog starts a fresh hold.
		r.Handle(Edge{Action: Right, Pressed: true, Source: SourceCEC})
		r.Handle(Edge{Action: Right, Pressed: false, Source: SourceCEC})
		synctest.Wait()
		if n := len(rec.got()); n != 4 {
			t.Fatalf("got %d triggers after re-press, want 4", n)
		}
	})
}

func TestUnknownActionIgnored(t *testing.T) {
	rec := &recorder{}
	r := NewRouter(DefaultRouterConfig(), rec.emit)
	r.Handle(Edge{Action: "teleport", Pressed: true, Source: SourceRemote})
	if len(rec.got()) != 0 {
		t.Fatal("unknown action should be ignored")
	}
}
