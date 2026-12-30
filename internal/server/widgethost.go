package server

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"html/template"
	"net/http"
	"path"
	"path/filepath"
	"strings"
)

// widgetFile serves a file from an installed widget bundle. Widgets run in
// sandboxed iframes with an opaque origin, so their module scripts are
// cross-origin requests and need CORS.
func (s *Server) widgetFile(w http.ResponseWriter, r *http.Request) {
	dir, ok := s.opts.Widgets.Dir(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	p := path.Clean("/" + r.PathValue("path"))
	if strings.Contains(p, "\\") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFile(w, r, filepath.Join(dir, filepath.FromSlash(p)))
}

var hostTmpl = template.Must(template.New("host").Parse(`<!doctype html>
<html><head><meta charset="utf-8">
<meta http-equiv="Content-Security-Policy" content="{{.CSP}}">
<meta name="color-scheme" content="dark">
<style>:root{color-scheme:dark;--tv-text:#fff;--tv-muted:rgb(255 255 255 / 68%);--tv-font:system-ui,-apple-system,"Segoe UI",Roboto,"Noto Sans",sans-serif;--tv-gap:4cqmin}html,body{margin:0;width:100%;height:100%;overflow:hidden;background:transparent;color:var(--tv-text);font-family:var(--tv-font)}body{container-type:size}</style>
</head><body>
<script type="module" nonce="{{.Nonce}}">
import { boot } from "{{.Origin}}/sdk/runtime.js";
boot({{.Config}});
</script>
</body></html>`))

// widgetHost renders the page loaded into a widget's sandboxed iframe. It
// boots the SDK runtime, which imports the widget's entry module and wires
// it to the shell over postMessage. The CSP limits the widget to its own
// files, the SDK, and the fetch proxy.
func (s *Server) widgetHost(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	it, ok := s.opts.Widgets.Get(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	m := it.Manifest
	origin := "http://" + r.Host
	base := origin + "/widgets/" + m.ID + "/files/"

	nb := make([]byte, 16)
	_, _ = rand.Read(nb)
	nonce := base64.StdEncoding.EncodeToString(nb)

	media := []string{"'self'", origin, "data:", "blob:"}
	for _, h := range m.Permissions.Hosts {
		media = append(media, "https://"+h)
	}
	mediaSrc := strings.Join(media, " ")
	csp := strings.Join([]string{
		"default-src 'none'",
		"script-src 'nonce-" + nonce + "' " + origin + "/sdk/ " + base,
		"style-src 'unsafe-inline' " + base,
		"font-src data: " + base,
		"img-src " + mediaSrc,
		"media-src " + mediaSrc,
		"connect-src " + origin + "/api/proxy " + base,
	}, "; ")

	cfg, _ := json.Marshal(map[string]any{
		"id":      m.ID,
		"version": m.Version,
		"entry":   base + m.Entry,
		"base":    base,
		"proxy":   origin + "/api/proxy",
		"token":   s.opts.Signer.Token(m.ID),
	})
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_ = hostTmpl.Execute(w, map[string]any{
		"CSP":    csp,
		"Nonce":  nonce,
		"Origin": origin, // html/template escapes it for the JS string context
		"Config": template.JS(cfg),
	})
}
