package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/richardwooding/tvshell/internal/update"
)

// Updates checks for and installs tvshell updates; *update.Updater
// implements it.
type Updates interface {
	Status() update.Status
	Check(ctx context.Context) error
	Install(version string) error
	SetAuto(on bool) error
}

func (s *Server) updates(w http.ResponseWriter) (Updates, bool) {
	if s.opts.Updates == nil {
		writeErr(w, http.StatusServiceUnavailable, errors.New("updates are off"))
		return nil, false
	}
	return s.opts.Updates, true
}

func (s *Server) updateStatus(w http.ResponseWriter, r *http.Request) {
	u, ok := s.updates(w)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, u.Status())
}

func (s *Server) updateCheck(w http.ResponseWriter, r *http.Request) {
	u, ok := s.updates(w)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	_ = u.Check(ctx) // the error is in the status
	writeJSON(w, http.StatusOK, u.Status())
}

func (s *Server) updateInstall(w http.ResponseWriter, r *http.Request) {
	u, ok := s.updates(w)
	if !ok {
		return
	}
	var body struct {
		Version string `json:"version"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := u.Install(body.Version); err != nil {
		status := http.StatusConflict
		if errors.Is(err, update.ErrNotAvailable) {
			status = http.StatusNotFound
		}
		writeErr(w, status, err)
		return
	}
	writeJSON(w, http.StatusAccepted, u.Status())
}

func (s *Server) updateSettings(w http.ResponseWriter, r *http.Request) {
	u, ok := s.updates(w)
	if !ok {
		return
	}
	var body struct {
		Auto *bool `json:"auto"`
	}
	if err := readJSON(r, &body); err != nil || body.Auto == nil {
		writeErr(w, http.StatusBadRequest, errors.New(`send {"auto": true|false}`))
		return
	}
	if err := u.SetAuto(*body.Auto); err != nil {
		writeErr(w, http.StatusInternalServerError, err)
		return
	}
	writeJSON(w, http.StatusOK, u.Status())
}
