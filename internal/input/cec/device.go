package cec

import (
	"context"
	"log/slog"
	"sync"

	"github.com/richardwooding/tvshell/internal/actions"
)

// Transport is a configured CEC adapter.
type Transport interface {
	// Receive blocks until a message arrives, the adapter state changes, or
	// ctx ends. Exactly one of msg or state is non-nil on success.
	Receive(ctx context.Context) (msg *Msg, state *State, err error)
	// Transmit sends a message.
	Transmit(m Msg) error
	// State returns the current addresses.
	State() State
	Close() error
}

// State is the adapter's address state.
type State struct {
	Phys    PhysAddr
	Logical LogicalAddr // AddrUnregistered while not claimed
}

// EventKind classifies Device events.
type EventKind string

const (
	EventKey            EventKind = "key"             // Edge is set
	EventActiveSource   EventKind = "active-source"   // we became the active source
	EventInactiveSource EventKind = "inactive-source" // another device became active
	EventStandby        EventKind = "standby"         // the TV (or broadcast) asked us to sleep
	EventConnected      EventKind = "connected"       // a sink with a valid physical address is present
	EventDisconnected   EventKind = "disconnected"
)

// Event is produced by a Device.
type Event struct {
	Kind EventKind
	Edge actions.Edge
}

// Options configure a Device.
type Options struct {
	OSDName string
	// WakeTV powers the TV on and switches it to our input when a sink is
	// connected (One Touch Play).
	WakeTV bool
}

// Device runs the playback-device side of the CEC protocol.
type Device struct {
	t      Transport
	opts   Options
	events chan<- Event
	log    *slog.Logger

	mu        sync.Mutex
	state     State
	active    bool
	lastKey   actions.Action
	keyHeld   bool
	connected bool
}

// NewDevice wraps a transport. Events are delivered on events; the channel
// should be buffered and drained promptly.
func NewDevice(t Transport, opts Options, events chan<- Event, log *slog.Logger) *Device {
	if opts.OSDName == "" {
		opts.OSDName = "tvshell"
	}
	if len(opts.OSDName) > 14 {
		opts.OSDName = opts.OSDName[:14]
	}
	if log == nil {
		log = slog.Default()
	}
	return &Device{t: t, opts: opts, events: events, log: log}
}

// Run processes messages until ctx ends.
func (d *Device) Run(ctx context.Context) error {
	d.onState(d.t.State())
	for {
		msg, st, err := d.t.Receive(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		switch {
		case st != nil:
			d.onState(*st)
		case msg != nil:
			d.Handle(*msg)
		}
	}
}

func (d *Device) emit(e Event) {
	select {
	case d.events <- e:
	default:
		d.log.Warn("cec: event dropped", "kind", e.Kind)
	}
}

func (d *Device) onState(s State) {
	d.mu.Lock()
	d.state = s
	wasConnected := d.connected
	d.connected = s.Phys != InvalidPhysAddr && s.Logical != AddrUnregistered
	nowConnected := d.connected
	d.mu.Unlock()
	d.log.Info("cec: adapter state", "phys", s.Phys, "logical", s.Logical)
	switch {
	case nowConnected && !wasConnected:
		d.emit(Event{Kind: EventConnected})
		if d.opts.WakeTV {
			d.OneTouchPlay()
		}
	case !nowConnected && wasConnected:
		d.emit(Event{Kind: EventDisconnected})
	}
}

func (d *Device) send(m Msg) {
	if err := d.t.Transmit(m); err != nil {
		d.log.Debug("cec: transmit failed", "msg", m, "err", err)
	}
}

// OneTouchPlay wakes the TV and makes tvshell the active source.
func (d *Device) OneTouchPlay() {
	d.mu.Lock()
	s := d.state
	d.active = true
	d.mu.Unlock()
	d.send(New(s.Logical, AddrTV, OpImageViewOn))
	d.send(New(s.Logical, AddrBroadcast, OpActiveSource, physOperands(s.Phys)...))
	d.emit(Event{Kind: EventActiveSource})
}

// StandbyTV asks the TV to go to standby.
func (d *Device) StandbyTV() {
	d.mu.Lock()
	s := d.state
	d.mu.Unlock()
	d.send(New(s.Logical, AddrTV, OpStandby))
}

// Handle processes one received message. Exposed for tests.
func (d *Device) Handle(m Msg) {
	if !m.HasOpcode {
		return
	}
	d.mu.Lock()
	s := d.state
	d.mu.Unlock()
	me := s.Logical

	switch m.Opcode {
	case OpUserControlPressed:
		if len(m.Operands) < 1 {
			return
		}
		a, ok := ActionForUICommand(m.Operands[0])
		if !ok {
			d.log.Debug("cec: unmapped UI command", "code", m.Operands[0])
			return
		}
		d.mu.Lock()
		prev, prevHeld := d.lastKey, d.keyHeld
		d.lastKey, d.keyHeld = a, true
		d.mu.Unlock()
		if prevHeld && prev != a {
			// A different key without a release in between: release the old one.
			d.emit(Event{Kind: EventKey, Edge: actions.Edge{Action: prev, Pressed: false, Source: actions.SourceCEC}})
		}
		d.emit(Event{Kind: EventKey, Edge: actions.Edge{Action: a, Pressed: true, Source: actions.SourceCEC}})

	case OpUserControlReleased:
		d.mu.Lock()
		a, held := d.lastKey, d.keyHeld
		d.keyHeld = false
		d.mu.Unlock()
		if held {
			d.emit(Event{Kind: EventKey, Edge: actions.Edge{Action: a, Pressed: false, Source: actions.SourceCEC}})
		}

	case OpGiveOSDName:
		d.send(New(me, m.Initiator, OpSetOSDName, []byte(d.opts.OSDName)...))

	case OpGiveDevicePowerStatus:
		d.send(New(me, m.Initiator, OpReportPowerStatus, PowerOn))

	case OpMenuRequest:
		// Many TVs only forward remote keys while the menu is "activated".
		d.send(New(me, m.Initiator, OpMenuStatus, 0x00))

	case OpRequestActiveSource:
		d.mu.Lock()
		active := d.active
		d.mu.Unlock()
		if active {
			d.send(New(me, AddrBroadcast, OpActiveSource, physOperands(s.Phys)...))
		}

	case OpSetStreamPath:
		if p, ok := physFrom(m.Operands); ok && p == s.Phys {
			d.setActive(true)
			d.send(New(me, AddrBroadcast, OpActiveSource, physOperands(s.Phys)...))
		}

	case OpRoutingChange:
		if len(m.Operands) >= 4 {
			if p, ok := physFrom(m.Operands[2:]); ok {
				d.setActive(p == s.Phys)
			}
		}

	case OpRoutingInformation:
		if p, ok := physFrom(m.Operands); ok {
			d.setActive(p == s.Phys)
		}

	case OpActiveSource:
		if p, ok := physFrom(m.Operands); ok && p != s.Phys {
			d.setActive(false)
		}

	case OpStandby:
		d.setActive(false)
		d.emit(Event{Kind: EventStandby})

	case OpFeatureAbort, OpAbort, OpReportPowerStatus, OpReportPhysicalAddr,
		OpDeviceVendorID, OpCECVersion, OpSetOSDName, OpMenuStatus,
		OpInactiveSource, OpImageViewOn, OpTextViewOn, OpReportFeatures,
		OpVendorCommand, OpVendorCommandWithID, OpVendorRemoteButtonDown,
		OpVendorRemoteButtonUp, OpGivePhysicalAddr, OpGiveDeviceVendorID,
		OpGetCECVersion, OpGiveFeatures:
		// Informational, or answered by the kernel CEC core.

	default:
		if !m.Broadcast() && m.Destination == me {
			d.send(New(me, m.Initiator, OpFeatureAbort, m.Opcode, AbortUnrecognized))
		}
	}
}

func (d *Device) setActive(active bool) {
	d.mu.Lock()
	changed := d.active != active
	d.active = active
	d.mu.Unlock()
	if !changed {
		return
	}
	if active {
		d.emit(Event{Kind: EventActiveSource})
	} else {
		d.emit(Event{Kind: EventInactiveSource})
	}
}

// Active reports whether tvshell is the active source.
func (d *Device) Active() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.active
}
