package widgets

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Signer issues per-widget tokens. A widget's host page carries its token,
// and the fetch proxy uses it to know which widget's host allowlist applies,
// so one widget cannot borrow another's permissions.
type Signer struct{ key []byte }

// LoadSigner returns a signer whose key is kept in path, creating it on
// first use. Widget frames already on screen keep their token across a
// daemon restart (an update, a crash), so their fetches keep working
// without reloading the home screen.
func LoadSigner(path string) (*Signer, error) {
	k, err := os.ReadFile(path)
	if err == nil && len(k) == 32 {
		return &Signer{key: k}, nil
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	s := NewSigner()
	tmp, err := os.CreateTemp(filepath.Dir(path), ".widget-key-*")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if _, err := tmp.Write(s.key); err != nil {
		_ = tmp.Close()
		return nil, err
	}
	if err := tmp.Close(); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return nil, fmt.Errorf("widget key: %w", err)
	}
	return s, nil
}

// NewSigner returns a signer with a random key, which tokens don't outlive.
func NewSigner() *Signer {
	k := make([]byte, 32)
	if _, err := rand.Read(k); err != nil {
		panic(err)
	}
	return &Signer{key: k}
}

func (s *Signer) mac(id string) string {
	h := hmac.New(sha256.New, s.key)
	h.Write([]byte(id))
	return base64.RawURLEncoding.EncodeToString(h.Sum(nil))
}

// Token returns the token for a widget id.
func (s *Signer) Token(id string) string { return id + "~" + s.mac(id) }

// Verify returns the widget id a token was issued for.
func (s *Signer) Verify(tok string) (string, bool) {
	id, mac, ok := strings.Cut(tok, "~")
	if !ok || id == "" {
		return "", false
	}
	return id, hmac.Equal([]byte(mac), []byte(s.mac(id)))
}
