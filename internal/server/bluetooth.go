package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/richardwooding/tvshell/internal/bluetooth"
)

// Bluetooth pairs controllers; *bluetooth.Manager implements it.
type Bluetooth interface {
	Status() (bluetooth.Status, error)
	Scan(time.Duration) error
	Pair(ctx context.Context, addr string) error
	Forget(addr string) error
}

// btScanFor is how long one "Pair a controller" search runs.
const btScanFor = 60 * time.Second

func (s *Server) btStatus(w http.ResponseWriter, r *http.Request) {
	if s.opts.Bluetooth == nil {
		writeJSON(w, http.StatusOK, bluetooth.Status{Devices: []bluetooth.Device{}})
		return
	}
	st, err := s.opts.Bluetooth.Status()
	if err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) btScan(w http.ResponseWriter, r *http.Request) {
	if s.opts.Bluetooth == nil {
		writeErr(w, http.StatusServiceUnavailable, bluetooth.ErrUnavailable)
		return
	}
	if err := s.opts.Bluetooth.Scan(btScanFor); err != nil {
		writeErr(w, http.StatusServiceUnavailable, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]int{"seconds": int(btScanFor / time.Second)})
}

// btAddr reads and checks the {addr} path value.
func (s *Server) btAddr(w http.ResponseWriter, r *http.Request) (string, bool) {
	if s.opts.Bluetooth == nil {
		writeErr(w, http.StatusServiceUnavailable, bluetooth.ErrUnavailable)
		return "", false
	}
	addr, ok := bluetooth.NormalizeAddress(r.PathValue("addr"))
	if !ok {
		writeErr(w, http.StatusBadRequest, errors.New("bad Bluetooth address"))
		return "", false
	}
	return addr, true
}

func (s *Server) btPair(w http.ResponseWriter, r *http.Request) {
	addr, ok := s.btAddr(w, r)
	if !ok {
		return
	}
	// Not tied to the request: pairing finishes even if the browser leaves.
	if err := s.opts.Bluetooth.Pair(context.WithoutCancel(r.Context()), addr); err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, bluetooth.ErrNoDevice) {
			status = http.StatusNotFound
		}
		writeErr(w, status, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) btForget(w http.ResponseWriter, r *http.Request) {
	addr, ok := s.btAddr(w, r)
	if !ok {
		return
	}
	if err := s.opts.Bluetooth.Forget(addr); err != nil {
		status := http.StatusBadGateway
		if errors.Is(err, bluetooth.ErrNoDevice) {
			status = http.StatusNotFound
		}
		writeErr(w, status, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
