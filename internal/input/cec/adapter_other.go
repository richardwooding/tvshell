//go:build !linux

package cec

import "context"

// Adapter is unavailable on this platform.
type Adapter struct{}

// Open always fails on non-Linux platforms.
func Open(path, osdName string) (*Adapter, error) { return nil, ErrUnsupported }

func (*Adapter) Receive(context.Context) (*Msg, *State, error) { return nil, nil, ErrUnsupported }
func (*Adapter) Transmit(Msg) error                            { return ErrUnsupported }
func (*Adapter) State() State                                  { return State{Phys: InvalidPhysAddr, Logical: AddrUnregistered} }
func (*Adapter) Close() error                                  { return nil }
