package server

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// Pairing implements PIN pairing of admin browsers: a browser asks for a PIN,
// the TV shows it, and the person types it into the browser.
type Pairing struct {
	path string
	ttl  time.Duration
	now  func() time.Time

	mu       sync.Mutex
	pin      string
	expires  time.Time
	attempts int
	sessions map[string]time.Time // token -> created
}

const maxPINAttempts = 5

// ErrNoPIN is returned when no pairing is in progress.
var ErrNoPIN = errors.New("no pairing in progress: request a new PIN")

// NewPairing loads sessions from path (may be empty for memory only).
func NewPairing(path string) (*Pairing, error) {
	p := &Pairing{path: path, ttl: 2 * time.Minute, now: time.Now, sessions: map[string]time.Time{}}
	if path == "" {
		return p, nil
	}
	b, err := os.ReadFile(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, err
	default:
		if err := json.Unmarshal(b, &p.sessions); err != nil {
			return nil, fmt.Errorf("sessions: %w", err)
		}
	}
	return p, nil
}

// Start creates a fresh PIN, replacing any pending one.
func (p *Pairing) Start() string {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		panic(err)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pin = fmt.Sprintf("%06d", n.Int64())
	p.expires = p.now().Add(p.ttl)
	p.attempts = 0
	return p.pin
}

// Confirm checks a PIN and returns a new session token on success.
func (p *Pairing) Confirm(pin string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.pin == "" || p.now().After(p.expires) {
		p.pin = ""
		return "", ErrNoPIN
	}
	p.attempts++
	if subtle.ConstantTimeCompare([]byte(pin), []byte(p.pin)) != 1 {
		if p.attempts >= maxPINAttempts {
			p.pin = ""
			return "", errors.New("too many wrong PINs: request a new PIN")
		}
		return "", errors.New("wrong PIN")
	}
	p.pin = ""
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	tok := hex.EncodeToString(b)
	p.sessions[tok] = p.now().UTC()
	return tok, p.saveLocked()
}

// Valid reports whether a session token is known.
func (p *Pairing) Valid(tok string) bool {
	if tok == "" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	_, ok := p.sessions[tok]
	return ok
}

// RevokeAll forgets every paired browser.
func (p *Pairing) RevokeAll() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sessions = map[string]time.Time{}
	return p.saveLocked()
}

func (p *Pairing) saveLocked() error {
	if p.path == "" {
		return nil
	}
	b, err := json.Marshal(p.sessions)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p.path), 0o700); err != nil {
		return err
	}
	tmp := p.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p.path)
}
