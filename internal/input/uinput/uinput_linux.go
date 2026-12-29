//go:build linux

// Package uinput provides a virtual keyboard for injecting keys system-wide.
package uinput

import (
	"errors"
	"sync"
	"syscall"

	evdev "github.com/holoplot/go-evdev"

	"github.com/richardwooding/tvshell/internal/keys"
)

// DeviceName is the name of the virtual keyboard. Input scanners must ignore it.
const DeviceName = "tvshell virtual keyboard"

// Keyboard is a uinput virtual keyboard. It implements keys.Sink.
type Keyboard struct {
	mu  sync.Mutex
	dev *evdev.InputDevice
}

// Open creates the virtual keyboard. It needs write access to /dev/uinput.
func Open() (*Keyboard, error) {
	var codes []evdev.EvCode
	for _, k := range keys.Named {
		if k.Linux != 0 {
			codes = append(codes, evdev.EvCode(k.Linux))
		}
	}
	dev, err := evdev.CreateDevice(DeviceName, evdev.InputID{BusType: 0x06 /* BUS_VIRTUAL */, Vendor: 0x7476, Product: 0x0001, Version: 1},
		map[evdev.EvType][]evdev.EvCode{evdev.EV_KEY: codes})
	if err != nil {
		return nil, err
	}
	return &Keyboard{dev: dev}, nil
}

// Tap presses and releases a key.
func (k *Keyboard) Tap(key keys.Key) error {
	if key.Linux == 0 {
		return errors.New("uinput: key has no Linux code")
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	for _, v := range []int32{1, 0} {
		if err := k.write(evdev.EV_KEY, evdev.EvCode(key.Linux), v); err != nil {
			return err
		}
		if err := k.write(evdev.EV_SYN, evdev.SYN_REPORT, 0); err != nil {
			return err
		}
	}
	return nil
}

func (k *Keyboard) write(t evdev.EvType, c evdev.EvCode, v int32) error {
	return k.dev.WriteOne(&evdev.InputEvent{Time: syscall.Timeval{}, Type: t, Code: c, Value: v})
}

// Close destroys the virtual keyboard.
func (k *Keyboard) Close() error { return evdev.DestroyDevice(k.dev) }
