//go:build !linux

package bluetooth

import (
	"context"
	"log/slog"
	"time"
)

// Manager is unavailable off Linux.
type Manager struct{}

// Open reports that there is no Bluetooth off Linux.
func Open(*slog.Logger) (*Manager, error) { return nil, ErrUnavailable }

// Status is never reached off Linux.
func (*Manager) Status() (Status, error) { return Status{}, ErrUnavailable }

// Scan is never reached off Linux.
func (*Manager) Scan(time.Duration) error { return ErrUnavailable }

// Pair is never reached off Linux.
func (*Manager) Pair(context.Context, string) error { return ErrUnavailable }

// Forget is never reached off Linux.
func (*Manager) Forget(string) error { return ErrUnavailable }

// Close is never reached off Linux.
func (*Manager) Close() error { return nil }
