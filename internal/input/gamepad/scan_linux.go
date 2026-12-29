//go:build linux

package gamepad

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	evdev "github.com/holoplot/go-evdev"

	"github.com/richardwooding/tvshell/internal/actions"
)

const keyHomepage = 172 // KEY_HOMEPAGE: the "home" key on media keyboards and air mice

// Scanner discovers gamepads (and media keyboards' Home key) and reports
// edges. Devices are re-scanned periodically, so hotplug just works.
type Scanner struct {
	// IgnoreNames skips devices whose name contains any of these strings
	// (tvshell's own virtual keyboard).
	IgnoreNames []string
	Log         *slog.Logger

	mu   sync.Mutex
	open map[string]context.CancelFunc
}

// Run scans until ctx ends, sending edges to out.
func (s *Scanner) Run(ctx context.Context, out func(actions.Edge)) {
	if s.Log == nil {
		s.Log = slog.Default()
	}
	s.open = map[string]context.CancelFunc{}
	t := time.NewTicker(2 * time.Second)
	defer t.Stop()
	for {
		s.scan(ctx, out)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Scanner) scan(ctx context.Context, out func(actions.Edge)) {
	paths, err := evdev.ListDevicePaths()
	if err != nil {
		s.Log.Debug("gamepad: list devices", "err", err)
		return
	}
	for _, p := range paths {
		s.mu.Lock()
		_, known := s.open[p.Path]
		s.mu.Unlock()
		if known || s.ignored(p.Name) {
			continue
		}
		dev, err := evdev.Open(p.Path)
		if err != nil {
			continue
		}
		var keys []uint16
		for _, c := range dev.CapableEvents(evdev.EV_KEY) {
			keys = append(keys, uint16(c))
		}
		kind := ""
		switch {
		case IsGamepad(keys):
			kind = "gamepad"
		case hasKey(keys, keyHomepage):
			kind = "home-key"
		default:
			_ = dev.Close()
			continue
		}
		devCtx, cancel := context.WithCancel(ctx)
		s.mu.Lock()
		s.open[p.Path] = cancel
		s.mu.Unlock()
		s.Log.Info("input: device attached", "kind", kind, "name", p.Name, "path", p.Path)
		go s.read(devCtx, dev, p, kind, out)
	}
}

func (s *Scanner) ignored(name string) bool {
	for _, n := range s.IgnoreNames {
		if n != "" && strings.Contains(name, n) {
			return true
		}
	}
	return false
}

func hasKey(keys []uint16, k uint16) bool {
	for _, c := range keys {
		if c == k {
			return true
		}
	}
	return false
}

func (s *Scanner) read(ctx context.Context, dev *evdev.InputDevice, p evdev.InputPath, kind string, out func(actions.Edge)) {
	var tr *Translator
	if kind == "gamepad" {
		axes := map[uint16]AxisRange{}
		if infos, err := dev.AbsInfos(); err == nil {
			for _, code := range []evdev.EvCode{evdev.ABS_X, evdev.ABS_Y} {
				if ai, ok := infos[code]; ok {
					axes[uint16(code)] = AxisRange{Min: ai.Minimum, Max: ai.Maximum}
				}
			}
		}
		tr = NewTranslator(nil, axes)
	} else {
		tr = NewTranslator(map[uint16]actions.Action{keyHomepage: actions.Home}, nil)
	}

	go func() {
		<-ctx.Done()
		_ = dev.Close() // unblocks ReadOne
	}()
	defer func() {
		for _, e := range tr.ReleaseAll() {
			out(e)
		}
		s.mu.Lock()
		if cancel, ok := s.open[p.Path]; ok {
			cancel()
			delete(s.open, p.Path)
		}
		s.mu.Unlock()
		s.Log.Info("input: device detached", "name", p.Name)
	}()
	for {
		ev, err := dev.ReadOne()
		if err != nil {
			return
		}
		for _, e := range tr.Translate(Event{Type: uint16(ev.Type), Code: uint16(ev.Code), Value: ev.Value}) {
			if kind == "home-key" {
				e.Source = actions.SourceKeyboard
			}
			out(e)
		}
	}
}
