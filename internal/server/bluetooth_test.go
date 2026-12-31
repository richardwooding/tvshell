package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/richardwooding/tvshell/internal/bluetooth"
)

type fakeBT struct {
	scanned          time.Duration
	paired, forgot   []string
	pairErr          error
	pairCtxCancelled bool
}

func (f *fakeBT) Status() (bluetooth.Status, error) {
	return bluetooth.Status{Available: true, Powered: true, Devices: []bluetooth.Device{
		{Address: "A0:B1:C2:D3:E4:F5", Name: "DualSense Wireless Controller", Kind: "controller", Paired: true, Connected: true},
	}}, nil
}
func (f *fakeBT) Scan(d time.Duration) error { f.scanned = d; return nil }
func (f *fakeBT) Pair(ctx context.Context, addr string) error {
	f.paired = append(f.paired, addr)
	f.pairCtxCancelled = ctx.Err() != nil
	return f.pairErr
}
func (f *fakeBT) Forget(addr string) error {
	if addr != "A0:B1:C2:D3:E4:F5" {
		return bluetooth.ErrNoDevice
	}
	f.forgot = append(f.forgot, addr)
	return nil
}

func TestBluetoothUnavailable(t *testing.T) {
	e := newEnv(t) // no Bluetooth configured
	rec := e.do("GET", "/api/bluetooth", tv, nil, nil)
	var st bluetooth.Status
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &st) != nil || st.Available || st.Devices == nil {
		t.Fatalf("status without bluetooth: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("POST", "/api/bluetooth/scan", tv, nil, nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("scan without bluetooth: %d", rec.Code)
	}
}

func TestBluetoothAPI(t *testing.T) {
	e := newEnv(t)
	bt := &fakeBT{}
	e.srv.opts.Bluetooth = bt

	// Paired browsers only.
	for _, r := range []struct{ method, path string }{
		{"GET", "/api/bluetooth"}, {"POST", "/api/bluetooth/scan"},
		{"POST", "/api/bluetooth/devices/A0:B1:C2:D3:E4:F5/pair"}, {"DELETE", "/api/bluetooth/devices/A0:B1:C2:D3:E4:F5"},
	} {
		if rec := e.do(r.method, r.path, lan, nil, nil); rec.Code != http.StatusUnauthorized {
			t.Errorf("unpaired %s %s: %d", r.method, r.path, rec.Code)
		}
	}

	rec := e.do("GET", "/api/bluetooth", tv, nil, nil)
	if rec.Code != 200 || !json.Valid(rec.Body.Bytes()) {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("POST", "/api/bluetooth/scan", tv, nil, nil); rec.Code != http.StatusAccepted || bt.scanned != btScanFor {
		t.Fatalf("scan: %d, scanned %v", rec.Code, bt.scanned)
	}
	// Addresses are normalised and checked.
	if rec := e.do("POST", "/api/bluetooth/devices/a0:b1:c2:d3:e4:f5/pair", tv, nil, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("pair: %d %s", rec.Code, rec.Body)
	}
	if len(bt.paired) != 1 || bt.paired[0] != "A0:B1:C2:D3:E4:F5" || bt.pairCtxCancelled {
		t.Fatalf("paired %v (ctx cancelled %v)", bt.paired, bt.pairCtxCancelled)
	}
	if rec := e.do("POST", "/api/bluetooth/devices/not-an-address/pair", tv, nil, nil); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad address: %d", rec.Code)
	}
	bt.pairErr = errors.New("the device refused to pair")
	rec = e.do("POST", "/api/bluetooth/devices/A0:B1:C2:D3:E4:F5/pair", tv, nil, nil)
	if rec.Code != http.StatusBadGateway || !json.Valid(rec.Body.Bytes()) {
		t.Fatalf("pair error: %d %s", rec.Code, rec.Body)
	}
	if rec := e.do("DELETE", "/api/bluetooth/devices/A0:B1:C2:D3:E4:F5", tv, nil, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("forget: %d", rec.Code)
	}
	if rec := e.do("DELETE", "/api/bluetooth/devices/11:22:33:44:55:66", tv, nil, nil); rec.Code != http.StatusNotFound {
		t.Fatalf("forget unknown: %d", rec.Code)
	}
}
