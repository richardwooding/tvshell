//go:build !linux

package splash

import (
	"context"
	"errors"
	"time"
)

// Run is only available on Linux, where the kiosk runs.
func Run(context.Context, string, time.Duration) error {
	return errors.New("the splash screen needs Linux and Wayland")
}
