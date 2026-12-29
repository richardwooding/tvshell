package widgets

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"strings"
)

// Signer issues per-widget tokens. A widget's host page carries its token,
// and the fetch proxy uses it to know which widget's host allowlist applies,
// so one widget cannot borrow another's permissions.
type Signer struct{ key []byte }

// NewSigner returns a signer with a random key (tokens do not survive a
// daemon restart, which is fine: host pages are regenerated on load).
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
