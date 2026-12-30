//go:build linux

package splash

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

// Run shows the splash in the current Wayland compositor until the home
// screen reports it is ready after the splash started (polled at readyURL,
// /api/info), ctx ends or timeout passes.
func Run(ctx context.Context, readyURL string, timeout time.Duration) error {
	since := time.Now().UnixMilli()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	win, err := open(time.Now().Add(10 * time.Second))
	if err != nil {
		return err
	}
	defer win.close()
	if err := win.show(Render(win.width, win.height)); err != nil {
		return err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		client := &http.Client{Timeout: time.Second}
		t := time.NewTicker(200 * time.Millisecond)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
			if ready(client, readyURL, since) {
				// Let the shell's first frame reach the screen.
				time.Sleep(300 * time.Millisecond)
				return
			}
		}
	}()
	return win.serve(done, Render)
}

func ready(c *http.Client, url string, since int64) bool {
	resp, err := c.Get(url)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var info struct {
		ShellReadyAt int64 `json:"shellReadyAt"`
	}
	return json.NewDecoder(resp.Body).Decode(&info) == nil && info.ShellReadyAt >= since
}
