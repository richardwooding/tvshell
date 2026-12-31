package server

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/richardwooding/tvshell/internal/update"
)

type fakeUpdates struct {
	checked   int
	installed string
	auto      bool
}

func (f *fakeUpdates) Status() update.Status {
	return update.Status{Current: "0.2.8", Supported: true, Auto: f.auto, Available: true,
		Latest: &update.Release{Version: "0.2.9", HasAsset: true}, Requested: f.installed}
}
func (f *fakeUpdates) Check(context.Context) error { f.checked++; return nil }
func (f *fakeUpdates) Install(v string) error {
	if v != "0.2.9" {
		return update.ErrNotAvailable
	}
	f.installed = v
	return nil
}
func (f *fakeUpdates) SetAuto(on bool) error { f.auto = on; return nil }

func TestUpdateAPI(t *testing.T) {
	e := newEnv(t)
	if rec := e.do("GET", "/api/update", tv, nil, nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("without updater: %d", rec.Code)
	}
	f := &fakeUpdates{}
	e.srv.opts.Updates = f

	for _, r := range []struct{ method, path string }{
		{"GET", "/api/update"}, {"POST", "/api/update/check"}, {"POST", "/api/update/install"}, {"PUT", "/api/update/settings"},
	} {
		if rec := e.do(r.method, r.path, lan, map[string]any{}, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("unpaired %s %s: %d", r.method, r.path, rec.Code)
		}
	}
	if rec := e.do("POST", "/api/update/check", tv, nil, nil); rec.Code != 200 || f.checked != 1 {
		t.Fatalf("check: %d (%d checks)", rec.Code, f.checked)
	}
	if rec := e.do("POST", "/api/update/install", tv, map[string]string{"version": "0.3.0"}, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("install unavailable: %d", rec.Code)
	}
	rec := e.do("POST", "/api/update/install", tv, map[string]string{"version": "0.2.9"}, nil)
	var st update.Status
	if rec.Code != http.StatusAccepted || json.Unmarshal(rec.Body.Bytes(), &st) != nil || st.Requested != "0.2.9" {
		t.Fatalf("install: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("PUT", "/api/update/settings", tv, map[string]any{}, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("settings without auto: %d", rec.Code)
	}
	if rec := e.do("PUT", "/api/update/settings", tv, map[string]bool{"auto": true}, nil); rec.Code != 200 || !f.auto {
		t.Fatalf("settings: %d auto=%v", rec.Code, f.auto)
	}
}
