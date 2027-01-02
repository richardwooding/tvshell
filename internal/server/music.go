package server

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"

	"github.com/richardwooding/tvshell/internal/layout"
)

// Resolving a pasted radio link into a stream the TV can play.
//
// People paste all sorts: the stream itself, a .pls or .m3u playlist that
// points at it (often what a station's "listen" link is), or an HLS
// playlist. LAN addresses are allowed on purpose: the TV's browser could
// play a LAN stream anyway, and a home Icecast server is a real use. Only
// paired admins can call this.

const (
	resolveTimeout  = 10 * time.Second
	playlistMaxBody = 64 << 10
)

// StationInfo is what a link resolves to.
type StationInfo struct {
	// Stream is the URL to play.
	Stream string `json:"stream"`
	// Name is the station's own name, if it gave one.
	Name string `json:"name,omitempty"`
}

var errNotRadio = errors.New("that link doesn't look like a radio stream or playlist")

func (s *Server) resolveMusic(w http.ResponseWriter, r *http.Request) {
	var body struct {
		URL string `json:"url"`
	}
	if err := readJSON(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	body.URL = strings.TrimSpace(body.URL)
	if err := checkLink(body.URL); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), resolveTimeout)
	defer cancel()
	info, err := ResolveStation(ctx, http.DefaultClient, body.URL)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	writeJSON(w, http.StatusOK, info)
}

func checkLink(s string) error {
	if len(s) > layout.MaxStationURL {
		return fmt.Errorf("link longer than %d characters", layout.MaxStationURL)
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("paste an http:// or https:// link")
	}
	return nil
}

// ResolveStation follows a pasted link to a playable stream: directly, or
// through up to two levels of .pls/.m3u playlists.
func ResolveStation(ctx context.Context, c *http.Client, link string) (StationInfo, error) {
	return resolve(ctx, c, link, 0)
}

func resolve(ctx context.Context, c *http.Client, link string, depth int) (StationInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return StationInfo{}, err
	}
	// Ask for the station's name; we never read the metadata itself.
	req.Header.Set("Icy-MetaData", "0")
	req.Header.Set("User-Agent", "tvshell")
	resp, err := c.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return StationInfo{}, errors.New("the station didn't answer in time")
		}
		return StationInfo{}, fmt.Errorf("couldn't reach %s", hostOf(link))
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return StationInfo{}, fmt.Errorf("%s answered %s", hostOf(link), resp.Status)
	}
	ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	name := strings.TrimSpace(resp.Header.Get("Icy-Name"))
	ext := strings.ToLower(path.Ext(req.URL.Path))

	if isAudio(ct) && !isPlaylistType(ct) {
		return StationInfo{Stream: link, Name: name}, nil
	}
	if !isPlaylistType(ct) && ext != ".pls" && ext != ".m3u" && ext != ".m3u8" && !strings.HasPrefix(ct, "text/") && ct != "" && ct != "application/octet-stream" {
		if ct == "text/html" {
			return StationInfo{}, errors.New("that link is a web page, not a stream: look for the station's stream or .pls/.m3u link")
		}
		return StationInfo{}, errNotRadio
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, playlistMaxBody))
	if err != nil && len(b) == 0 {
		return StationInfo{}, err
	}
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")))
	switch {
	case bytes.Contains(trimmed, []byte("#EXT-X-")):
		// HLS: Chromium plays the playlist itself.
		return StationInfo{Stream: link, Name: name}, nil
	case bytes.HasPrefix(bytes.ToLower(trimmed), []byte("[playlist]")):
		entry, title := parsePLS(trimmed, req.URL)
		return follow(ctx, c, entry, firstNonEmpty(title, name), depth)
	case bytes.HasPrefix(trimmed, []byte("<")):
		if ct == "text/html" || bytes.HasPrefix(bytes.ToLower(trimmed), []byte("<!doctype html")) || bytes.HasPrefix(bytes.ToLower(trimmed), []byte("<html")) {
			return StationInfo{}, errors.New("that link is a web page, not a stream: look for the station's stream or .pls/.m3u link")
		}
		return StationInfo{}, errNotRadio
	default:
		entry, title := parseM3U(trimmed, req.URL)
		if entry == "" && ct == "application/octet-stream" {
			// An unlabelled stream.
			return StationInfo{Stream: link, Name: name}, nil
		}
		return follow(ctx, c, entry, firstNonEmpty(title, name), depth)
	}
}

func follow(ctx context.Context, c *http.Client, entry, name string, depth int) (StationInfo, error) {
	if entry == "" {
		return StationInfo{}, errors.New("the playlist has no stream links in it")
	}
	if depth >= 2 {
		return StationInfo{}, errors.New("too many playlists inside playlists")
	}
	info, err := resolve(ctx, c, entry, depth+1)
	if err != nil {
		return StationInfo{}, err
	}
	if name != "" {
		info.Name = name
	}
	return info, nil
}

// parsePLS returns the first File entry and its Title.
func parsePLS(b []byte, base *url.URL) (entry, title string) {
	files := map[string]string{}
	titles := map[string]string{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		k, v, ok := strings.Cut(strings.TrimSpace(sc.Text()), "=")
		if !ok {
			continue
		}
		k = strings.ToLower(strings.TrimSpace(k))
		v = strings.TrimSpace(v)
		switch {
		case strings.HasPrefix(k, "file"):
			files[k[4:]] = v
		case strings.HasPrefix(k, "title"):
			titles[k[5:]] = v
		}
	}
	for _, n := range []string{"1", "0", "2", "3"} {
		if u := absolute(files[n], base); u != "" {
			return u, titles[n]
		}
	}
	for n, f := range files {
		if u := absolute(f, base); u != "" {
			return u, titles[n]
		}
	}
	return "", ""
}

// parseM3U returns the first link and its #EXTINF title.
func parseM3U(b []byte, base *url.URL) (entry, title string) {
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if rest, ok := strings.CutPrefix(line, "#EXTINF:"); ok {
			if _, t, ok := strings.Cut(rest, ","); ok {
				title = strings.TrimSpace(t)
			}
			continue
		}
		if strings.HasPrefix(line, "#") {
			continue
		}
		if u := absolute(line, base); u != "" {
			return u, title
		}
		return "", ""
	}
	return "", ""
}

func absolute(ref string, base *url.URL) string {
	if ref == "" {
		return ""
	}
	u, err := base.Parse(ref)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.String()
}

func isAudio(ct string) bool {
	return strings.HasPrefix(ct, "audio/") || ct == "application/ogg" || ct == "video/mp2t"
}

func isPlaylistType(ct string) bool {
	switch ct {
	case "audio/x-scpls", "audio/scpls", "application/pls+xml", "audio/x-mpegurl", "audio/mpegurl",
		"application/x-mpegurl", "application/vnd.apple.mpegurl", "application/mpegurl":
		return true
	}
	return false
}

func hostOf(link string) string {
	if u, err := url.Parse(link); err == nil && u.Host != "" {
		return u.Host
	}
	return "the station"
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
