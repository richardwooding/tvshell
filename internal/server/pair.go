package server

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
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
	sessions map[string]*session // token -> session
	saved    time.Time            // when sessions were last written
}

// session is one paired browser. The token itself is never shown: browsers
// are named by ID (a hash of the token) when listing and forgetting them.
type session struct {
	Created  time.Time `json:"created"`
	LastSeen time.Time `json:"lastSeen,omitempty"`
	Name     string    `json:"name,omitempty"`
}

// Device describes a paired browser for the admin.
type Device struct {
	ID       string    `json:"id"`
	Name     string    `json:"name"`
	Created  time.Time `json:"created"`
	LastSeen time.Time `json:"lastSeen,omitzero"`
	Current  bool      `json:"current"`
}

// lastSeenEvery limits how often "last used" times are written to disk (an
// SD card): a browser in use is marked at most this often.
const lastSeenEvery = 10 * time.Minute

// sessionID names a session without revealing its token.
func sessionID(tok string) string {
	h := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(h[:6])
}

const maxPINAttempts = 5

// ErrNoPIN is returned when no pairing is in progress.
var ErrNoPIN = errors.New("no pairing in progress: request a new PIN")

// NewPairing loads sessions from path (may be empty for memory only).
func NewPairing(path string) (*Pairing, error) {
	p := &Pairing{path: path, ttl: 2 * time.Minute, now: time.Now, sessions: map[string]*session{}}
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
			// Before v0.2.6 the file held token -> creation time only.
			var old map[string]time.Time
			if json.Unmarshal(b, &old) != nil {
				return nil, fmt.Errorf("sessions: %w", err)
			}
			for tok, created := range old {
				p.sessions[tok] = &session{Created: created}
			}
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

// Confirm checks a PIN and returns a new session token on success. name
// describes the browser for the device list, e.g. "iPhone · Safari".
func (p *Pairing) Confirm(pin, name string) (string, error) {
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
	now := p.now().UTC()
	p.sessions[tok] = &session{Created: now, LastSeen: now, Name: name}
	return tok, p.saveLocked()
}

// Valid reports whether a session token is known, and notes that the
// browser was seen.
func (p *Pairing) Valid(tok string) bool {
	if tok == "" {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.sessions[tok]
	if !ok {
		return false
	}
	now := p.now().UTC()
	if now.Sub(s.LastSeen) >= time.Minute {
		s.LastSeen = now
		if now.Sub(p.saved) >= lastSeenEvery {
			_ = p.saveLocked() // best effort; the time is only informational
		}
	}
	return true
}

// NameIfUnknown names a session paired before names were recorded (before
// v0.2.6), the first time that browser is seen again.
func (p *Pairing) NameIfUnknown(tok, name string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if s, ok := p.sessions[tok]; ok && s.Name == "" && name != "" {
		s.Name = name
		_ = p.saveLocked() // best effort: happens once per old session
	}
}

// Devices lists paired browsers, most recently used first. current is the
// asking browser's token (empty for the TV itself).
func (p *Pairing) Devices(current string) []Device {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Device, 0, len(p.sessions))
	for tok, s := range p.sessions {
		name := s.Name
		if name == "" {
			name = "Browser"
		}
		out = append(out, Device{
			ID: sessionID(tok), Name: name, Created: s.Created, LastSeen: s.LastSeen,
			Current: current != "" && tok == current,
		})
	}
	slices.SortFunc(out, func(a, b Device) int {
		if c := b.LastSeen.Compare(a.LastSeen); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// ErrNoDevice is returned when forgetting a device that isn't paired.
var ErrNoDevice = errors.New("no such paired device")

// Revoke forgets one paired browser by its ID and returns its token.
func (p *Pairing) Revoke(id string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for tok := range p.sessions {
		if sessionID(tok) == id {
			delete(p.sessions, tok)
			return tok, p.saveLocked()
		}
	}
	return "", ErrNoDevice
}

// RevokeToken forgets the browser holding tok (signing out).
func (p *Pairing) RevokeToken(tok string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, ok := p.sessions[tok]; !ok {
		return nil
	}
	delete(p.sessions, tok)
	return p.saveLocked()
}

// RevokeAll forgets every paired browser.
func (p *Pairing) RevokeAll() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.sessions = map[string]*session{}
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
	if err := os.Rename(tmp, p.path); err != nil {
		return err
	}
	p.saved = p.now()
	return nil
}

// browserName makes a short, human description of a browser from its
// User-Agent, e.g. "iPhone · Safari" or "Mac · Chrome".
func browserName(ua string) string {
	device := ""
	switch {
	case strings.Contains(ua, "iPhone"):
		device = "iPhone"
	case strings.Contains(ua, "iPad"):
		device = "iPad"
	case strings.Contains(ua, "Android"):
		device = "Android"
		if !strings.Contains(ua, "Mobile") {
			device = "Android tablet"
		}
	case strings.Contains(ua, "CrOS"):
		device = "Chromebook"
	case strings.Contains(ua, "Macintosh"):
		device = "Mac"
	case strings.Contains(ua, "Windows"):
		device = "Windows PC"
	case strings.Contains(ua, "Linux"):
		device = "Linux PC"
	}
	browser := ""
	switch {
	case strings.Contains(ua, "Edg/"), strings.Contains(ua, "EdgiOS"), strings.Contains(ua, "EdgA"):
		browser = "Edge"
	case strings.Contains(ua, "SamsungBrowser"):
		browser = "Samsung Internet"
	case strings.Contains(ua, "Firefox"), strings.Contains(ua, "FxiOS"):
		browser = "Firefox"
	case strings.Contains(ua, "OPR/"):
		browser = "Opera"
	case strings.Contains(ua, "Chrome"), strings.Contains(ua, "CriOS"):
		browser = "Chrome"
	case strings.Contains(ua, "Safari"):
		browser = "Safari"
	}
	switch {
	case device != "" && browser != "":
		return device + " · " + browser
	case device != "":
		return device
	case browser != "":
		return browser
	}
	return "Browser"
}
