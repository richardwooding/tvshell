package server

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/richardwooding/tvshell/internal/layout"
	"github.com/richardwooding/tvshell/internal/widgets"
)

const (
	proxyMaxBody      = 8 << 20
	proxyPerMinute    = 120
	proxyTokenHeader  = "X-Tvshell-Widget"
	proxyUserAgent    = "tvshell-widget-proxy"
	proxyPassHeaders  = "Content-Type,Cache-Control,Etag,Last-Modified,Expires"
	proxyAllowHeaders = "X-Tvshell-Widget,Accept,If-None-Match,If-Modified-Since"
)

// Proxy lets sandboxed widgets fetch from the hosts their manifest allows,
// and nothing else: no LAN addresses, no other widgets' hosts.
type Proxy struct {
	Registry *widgets.Registry
	Signer   *widgets.Signer
	// Layout supplies the settings of placed widgets, for
	// permissions.settingsHosts.
	Layout *layout.Store
	// AllowPrivate permits private and loopback upstreams (tests only).
	AllowPrivate bool
	// Transport replaces the guarded transport (tests only).
	Transport http.RoundTripper

	once   sync.Once
	client *http.Client

	mu      sync.Mutex
	buckets map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

func (p *Proxy) httpClient() *http.Client {
	p.once.Do(func() {
		dialer := &net.Dialer{Timeout: 10 * time.Second}
		if !p.AllowPrivate {
			dialer.Control = func(network, address string, _ syscall.RawConn) error {
				host, _, err := net.SplitHostPort(address)
				if err != nil {
					return err
				}
				ip := net.ParseIP(host)
				if ip == nil || !publicIP(ip) {
					return fmt.Errorf("proxy: refusing to connect to non-public address %s", host)
				}
				return nil
			}
		}
		tr := &http.Transport{
			DialContext:           dialer.DialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 20 * time.Second,
			MaxIdleConnsPerHost:   2,
			Proxy:                 nil,
		}
		var rt http.RoundTripper = tr
		if p.Transport != nil {
			rt = p.Transport
		}
		p.client = &http.Client{
			Transport: rt,
			Timeout:   30 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("too many redirects")
				}
				return p.checkURL(req.Context().Value(widgetKey{}).(*widgets.Manifest), req.URL)
			},
		}
	})
	return p.client
}

type widgetKey struct{}

func publicIP(ip net.IP) bool {
	switch {
	case ip.IsLoopback(), ip.IsPrivate(), ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast(),
		ip.IsMulticast(), ip.IsUnspecified(), ip.IsInterfaceLocalMulticast():
		return false
	}
	return true
}

func (p *Proxy) checkURL(m *widgets.Manifest, u *url.URL) error {
	httpOK := p.AllowPrivate && u.Scheme == "http"
	if u.Scheme != "https" && !httpOK {
		return errors.New("only https URLs can be fetched")
	}
	if u.User != nil {
		return errors.New("credentials in URLs are not allowed")
	}
	if !m.AllowsHost(u.Hostname()) && !p.settingsAllow(m, u.Hostname()) {
		return fmt.Errorf("host %s is not in the widget's permissions.hosts or its settings", u.Hostname())
	}
	return nil
}

// settingsAllow reports whether host appears in a URL that the user put in
// one of the widget's settingsHosts fields, on any placed instance.
func (p *Proxy) settingsAllow(m *widgets.Manifest, host string) bool {
	if len(m.Permissions.SettingsHosts) == 0 || p.Layout == nil {
		return false
	}
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, pg := range p.Layout.Get().Pages {
		for _, inst := range pg.Widgets {
			if inst.Widget != m.ID {
				continue
			}
			for _, f := range m.Permissions.SettingsHosts {
				v, _ := inst.Settings[f].(string)
				for _, h := range widgets.URLHosts(v) {
					if h == host {
						return true
					}
				}
			}
		}
	}
	return false
}

func (p *Proxy) allow(id string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.buckets == nil {
		p.buckets = map[string]*bucket{}
	}
	now := time.Now()
	b, ok := p.buckets[id]
	if !ok {
		b = &bucket{tokens: proxyPerMinute, last: now}
		p.buckets[id] = b
	}
	b.tokens = min(proxyPerMinute, b.tokens+now.Sub(b.last).Minutes()*proxyPerMinute)
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Headers", proxyAllowHeaders)
	h.Set("Access-Control-Expose-Headers", proxyPassHeaders)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet {
		http.Error(w, "only GET is proxied", http.StatusMethodNotAllowed)
		return
	}
	id, ok := p.Signer.Verify(r.Header.Get(proxyTokenHeader))
	if !ok {
		http.Error(w, "missing or invalid widget token", http.StatusForbidden)
		return
	}
	inst, ok := p.Registry.Get(id)
	if !ok {
		http.Error(w, "widget not installed", http.StatusForbidden)
		return
	}
	target, err := url.Parse(r.URL.Query().Get("url"))
	if err != nil || !target.IsAbs() {
		http.Error(w, "url must be absolute", http.StatusBadRequest)
		return
	}
	m := inst.Manifest
	if err := p.checkURL(&m, target); err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	if !p.allow(id) {
		http.Error(w, "rate limit exceeded", http.StatusTooManyRequests)
		return
	}
	ctx := context.WithValue(r.Context(), widgetKey{}, &m)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	req.Header.Set("User-Agent", proxyUserAgent)
	for _, k := range []string{"Accept", "If-None-Match", "If-Modified-Since"} {
		if v := r.Header.Get(k); v != "" {
			req.Header.Set(k, v)
		}
	}
	resp, err := p.httpClient().Do(req)
	if err != nil {
		http.Error(w, "upstream: "+err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for _, k := range []string{"Content-Type", "Cache-Control", "Etag", "Last-Modified", "Expires"} {
		if v := resp.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	h.Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, io.LimitReader(resp.Body, proxyMaxBody))
}
