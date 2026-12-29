package cec

import (
	"bytes"
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/richardwooding/tvshell/internal/actions"
)

type fakeTransport struct {
	mu    sync.Mutex
	state State
	sent  []Msg
}

func (f *fakeTransport) Receive(ctx context.Context) (*Msg, *State, error) {
	<-ctx.Done()
	return nil, nil, ctx.Err()
}
func (f *fakeTransport) Transmit(m Msg) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, m)
	return nil
}
func (f *fakeTransport) State() State { return f.state }
func (f *fakeTransport) Close() error { return nil }

func (f *fakeTransport) take() []Msg {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sent
	f.sent = nil
	return s
}

func newTestDevice(t *testing.T, opts Options) (*Device, *fakeTransport, chan Event) {
	t.Helper()
	ft := &fakeTransport{state: State{Phys: 0x1000, Logical: AddrPlayback1}}
	ev := make(chan Event, 32)
	d := NewDevice(ft, opts, ev, nil)
	d.onState(ft.state)
	return d, ft, ev
}

func drain(ch chan Event) []Event {
	var out []Event
	for {
		select {
		case e := <-ch:
			out = append(out, e)
		default:
			return out
		}
	}
}

// Frames as captured from a Samsung TV (initiator 0, us at 4).
func frame(t *testing.T, b ...byte) Msg {
	t.Helper()
	m, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestEncodeDecodeRoundTrip(t *testing.T) {
	m := New(AddrPlayback1, AddrBroadcast, OpActiveSource, 0x10, 0x00)
	b, err := m.Encode()
	if err != nil {
		t.Fatal(err)
	}
	if want := []byte{0x4f, 0x82, 0x10, 0x00}; !bytes.Equal(b, want) {
		t.Fatalf("encode = % x, want % x", b, want)
	}
	got, err := Decode(b)
	if err != nil {
		t.Fatal(err)
	}
	if got.Initiator != m.Initiator || got.Destination != m.Destination || got.Opcode != m.Opcode || !bytes.Equal(got.Operands, m.Operands) {
		t.Fatalf("round trip mismatch: %v vs %v", got, m)
	}
	if _, err := Decode(make([]byte, 17)); err == nil {
		t.Fatal("expected error for oversized frame")
	}
	if p, _ := Decode([]byte{0x04}); p.HasOpcode {
		t.Fatal("single byte frame is a poll")
	}
}

func TestPhysAddrString(t *testing.T) {
	if s := PhysAddr(0x1200).String(); s != "1.2.0.0" {
		t.Fatalf("got %s", s)
	}
}

func TestKeyPressRelease(t *testing.T) {
	d, _, ev := newTestDevice(t, Options{})
	drain(ev)
	d.Handle(frame(t, 0x04, OpUserControlPressed, 0x01)) // Up
	d.Handle(frame(t, 0x04, OpUserControlReleased))
	got := drain(ev)
	want := []Event{
		{Kind: EventKey, Edge: actions.Edge{Action: actions.Up, Pressed: true, Source: actions.SourceCEC}},
		{Kind: EventKey, Edge: actions.Edge{Action: actions.Up, Pressed: false, Source: actions.SourceCEC}},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestKeyChangeWithoutReleaseReleasesPrevious(t *testing.T) {
	d, _, ev := newTestDevice(t, Options{})
	drain(ev)
	d.Handle(frame(t, 0x04, OpUserControlPressed, 0x03)) // Left
	d.Handle(frame(t, 0x04, OpUserControlPressed, 0x00)) // Select
	got := drain(ev)
	if len(got) != 3 || got[1].Edge.Action != actions.Left || got[1].Edge.Pressed || got[2].Edge.Action != actions.OK {
		t.Fatalf("got %v", got)
	}
}

func TestRepliesToQueries(t *testing.T) {
	d, ft, _ := newTestDevice(t, Options{OSDName: "tvshell"})
	ft.take()
	d.Handle(frame(t, 0x04, OpGiveOSDName))
	d.Handle(frame(t, 0x04, OpGiveDevicePowerStatus))
	d.Handle(frame(t, 0x04, OpMenuRequest, 0x02))
	sent := ft.take()
	if len(sent) != 3 {
		t.Fatalf("sent %v", sent)
	}
	if sent[0].Opcode != OpSetOSDName || string(sent[0].Operands) != "tvshell" || sent[0].Destination != AddrTV {
		t.Errorf("bad OSD reply %v", sent[0])
	}
	if sent[1].Opcode != OpReportPowerStatus || sent[1].Operands[0] != PowerOn {
		t.Errorf("bad power reply %v", sent[1])
	}
	if sent[2].Opcode != OpMenuStatus || sent[2].Operands[0] != 0x00 {
		t.Errorf("bad menu reply %v", sent[2])
	}
}

func TestSetStreamPathMakesUsActive(t *testing.T) {
	d, ft, ev := newTestDevice(t, Options{})
	drain(ev)
	ft.take()
	d.Handle(frame(t, 0x0f, OpSetStreamPath, 0x10, 0x00))
	if !d.Active() {
		t.Fatal("expected active")
	}
	sent := ft.take()
	if len(sent) != 1 || sent[0].Opcode != OpActiveSource || !sent[0].Broadcast() {
		t.Fatalf("sent %v", sent)
	}
	// Another source takes over.
	d.Handle(frame(t, 0x8f, OpActiveSource, 0x20, 0x00))
	if d.Active() {
		t.Fatal("expected inactive")
	}
	got := drain(ev)
	if len(got) != 2 || got[0].Kind != EventActiveSource || got[1].Kind != EventInactiveSource {
		t.Fatalf("events %v", got)
	}
}

func TestStandbyEvent(t *testing.T) {
	d, _, ev := newTestDevice(t, Options{})
	drain(ev)
	d.Handle(frame(t, 0x0f, OpStandby))
	if got := drain(ev); len(got) != 1 || got[0].Kind != EventStandby {
		t.Fatalf("events %v", got)
	}
}

func TestUnknownDirectedOpcodeIsAborted(t *testing.T) {
	d, ft, _ := newTestDevice(t, Options{})
	ft.take()
	d.Handle(frame(t, 0x04, 0x33)) // Clear Analogue Timer: not supported
	sent := ft.take()
	if len(sent) != 1 || sent[0].Opcode != OpFeatureAbort || sent[0].Operands[0] != 0x33 {
		t.Fatalf("sent %v", sent)
	}
	d.Handle(frame(t, 0x0f, 0x33)) // broadcast: never abort
	if s := ft.take(); len(s) != 0 {
		t.Fatalf("aborted a broadcast: %v", s)
	}
}

func TestWakeTVOnConnect(t *testing.T) {
	ft := &fakeTransport{state: State{Phys: InvalidPhysAddr, Logical: AddrUnregistered}}
	ev := make(chan Event, 8)
	d := NewDevice(ft, Options{WakeTV: true}, ev, nil)
	d.onState(ft.state)
	if s := ft.take(); len(s) != 0 {
		t.Fatalf("sent while disconnected: %v", s)
	}
	d.onState(State{Phys: 0x1000, Logical: AddrPlayback1})
	sent := ft.take()
	if len(sent) != 2 || sent[0].Opcode != OpImageViewOn || sent[1].Opcode != OpActiveSource {
		t.Fatalf("sent %v", sent)
	}
}
