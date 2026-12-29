//go:build !linux

package gamepad

import (
	"context"
	"log/slog"

	"github.com/richardwooding/tvshell/internal/actions"
)

// Scanner is a no-op on platforms without evdev.
type Scanner struct {
	IgnoreNames []string
	Log         *slog.Logger
}

// Run blocks until ctx ends.
func (s *Scanner) Run(ctx context.Context, _ func(actions.Edge)) { <-ctx.Done() }
