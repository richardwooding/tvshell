//go:build !linux

// Package uinput provides a virtual keyboard for injecting keys system-wide.
package uinput

import (
	"errors"

	"github.com/richardwooding/tvshell/internal/keys"
)

// DeviceName is the name of the virtual keyboard.
const DeviceName = "tvshell virtual keyboard"

// Keyboard is unavailable on this platform.
type Keyboard struct{}

// Open always fails on non-Linux platforms.
func Open() (*Keyboard, error) { return nil, errors.New("uinput: only supported on Linux") }

func (*Keyboard) Tap(keys.Key) error { return errors.New("uinput: unsupported") }
func (*Keyboard) Close() error       { return nil }
