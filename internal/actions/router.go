package actions

import (
	"sync"
	"time"
)

// RouterConfig tunes the Router's timing.
type RouterConfig struct {
	// RepeatDelay is how long a repeatable action must be held before it repeats.
	RepeatDelay time.Duration
	// RepeatInterval is the time between repeats once repeating.
	RepeatInterval time.Duration
	// LongPress is how long an action with a long-press mapping must be held.
	LongPress time.Duration
	// LongPressMap maps an action to the action triggered by holding it.
	// An action in this map triggers on release (short press) or after
	// LongPress (long press), never both.
	LongPressMap map[Action]Action
	// ReleaseWatchdog auto-releases a held input from sources that are known to
	// drop release messages (HDMI-CEC) if no fresh press arrives within it.
	// Zero disables the watchdog.
	ReleaseWatchdog time.Duration
}

// DefaultRouterConfig returns timings suited to a TV remote.
func DefaultRouterConfig() RouterConfig {
	return RouterConfig{
		RepeatDelay:     400 * time.Millisecond,
		RepeatInterval:  110 * time.Millisecond,
		LongPress:       800 * time.Millisecond,
		LongPressMap:    map[Action]Action{Back: Home},
		ReleaseWatchdog: 600 * time.Millisecond,
	}
}

type heldKey struct {
	source Source
	action Action
}

type held struct {
	timer    *time.Timer // repeat or long-press timer
	watchdog *time.Timer
	longDone bool // long press already fired; swallow the release
}

// Router converts raw edges into triggers, adding auto-repeat, long-press and
// a release watchdog. It is safe for concurrent use.
type Router struct {
	cfg  RouterConfig
	emit func(Trigger)

	mu   sync.Mutex
	held map[heldKey]*held
}

// NewRouter returns a Router that calls emit for every trigger. emit may be
// called from timer goroutines and must not block for long.
func NewRouter(cfg RouterConfig, emit func(Trigger)) *Router {
	return &Router{cfg: cfg, emit: emit, held: map[heldKey]*held{}}
}

// Handle processes one edge.
func (r *Router) Handle(e Edge) {
	if !Valid(e.Action) {
		return
	}
	k := heldKey{e.Source, e.Action}
	r.mu.Lock()
	defer r.mu.Unlock()

	if e.Pressed {
		if h, ok := r.held[k]; ok {
			// Already held: this is a source-generated repeat (CEC sends
			// User Control Pressed repeatedly). Our own timers handle repeat;
			// just keep the watchdog alive.
			r.armWatchdog(k, h)
			return
		}
		h := &held{}
		r.held[k] = h
		r.armWatchdog(k, h)
		if long, ok := r.cfg.LongPressMap[e.Action]; ok {
			h.timer = time.AfterFunc(r.cfg.LongPress, func() {
				r.mu.Lock()
				cur, ok := r.held[k]
				if !ok || cur != h {
					r.mu.Unlock()
					return
				}
				h.longDone = true
				r.mu.Unlock()
				r.emit(Trigger{Action: long, Source: e.Source, Long: true})
			})
			return
		}
		r.emitLocked(Trigger{Action: e.Action, Source: e.Source})
		if Repeatable(e.Action) {
			r.scheduleRepeat(k, h, r.cfg.RepeatDelay)
		}
		return
	}

	r.releaseLocked(k)
}

// releaseLocked ends a held input. r.mu must be held.
func (r *Router) releaseLocked(k heldKey) {
	h, ok := r.held[k]
	if !ok {
		return
	}
	delete(r.held, k)
	if h.timer != nil {
		h.timer.Stop()
	}
	if h.watchdog != nil {
		h.watchdog.Stop()
	}
	if _, isLong := r.cfg.LongPressMap[k.action]; isLong && !h.longDone {
		r.emitLocked(Trigger{Action: k.action, Source: k.source})
	}
}

func (r *Router) scheduleRepeat(k heldKey, h *held, after time.Duration) {
	h.timer = time.AfterFunc(after, func() {
		r.mu.Lock()
		cur, ok := r.held[k]
		if !ok || cur != h {
			r.mu.Unlock()
			return
		}
		r.scheduleRepeat(k, h, r.cfg.RepeatInterval)
		r.mu.Unlock()
		r.emit(Trigger{Action: k.action, Source: k.source, Repeat: true})
	})
}

func (r *Router) armWatchdog(k heldKey, h *held) {
	if r.cfg.ReleaseWatchdog <= 0 || k.source != SourceCEC {
		return
	}
	if h.watchdog != nil {
		h.watchdog.Stop()
	}
	h.watchdog = time.AfterFunc(r.cfg.ReleaseWatchdog, func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		if cur, ok := r.held[k]; ok && cur == h {
			r.releaseLocked(k)
		}
	})
}

// emitLocked emits while r.mu is held. emit must therefore never call back
// into the Router synchronously.
func (r *Router) emitLocked(t Trigger) { r.emit(t) }

// ReleaseAll releases every held input without emitting long-press-pending
// short presses. Used when input focus changes drastically (e.g. TV standby).
func (r *Router) ReleaseAll() {
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, h := range r.held {
		if h.timer != nil {
			h.timer.Stop()
		}
		if h.watchdog != nil {
			h.watchdog.Stop()
		}
		delete(r.held, k)
	}
}
