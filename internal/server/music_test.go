package server

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func radioServer(t *testing.T) *httptest.Server {
	t.Helper()
	var srv *httptest.Server
	mux := http.NewServeMux()
	mux.HandleFunc("/live.mp3", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/mpeg")
		w.Header().Set("icy-name", "Test FM")
		w.WriteHeader(http.StatusOK)
		// A stream never ends; the resolver must not wait for it.
		fl, _ := w.(http.Flusher)
		for i := 0; i < 50; i++ {
			if _, err := w.Write(make([]byte, 1024)); err != nil {
				return
			}
			if fl != nil {
				fl.Flush()
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
	mux.HandleFunc("/station.pls", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/x-scpls")
		fmt.Fprintf(w, "[playlist]\nNumberOfEntries=1\nFile1=%s/live.mp3\nTitle1=Jazz Lounge\nLength1=-1\nVersion=2\n", srv.URL)
	})
	mux.HandleFunc("/station.m3u", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/x-mpegurl")
		fmt.Fprint(w, "#EXTM3U\n#EXTINF:-1,Morning Radio\nlive.mp3\n")
	})
	mux.HandleFunc("/nested.m3u", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprint(w, "station.pls\n")
	})
	mux.HandleFunc("/loop.m3u", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "loop.m3u\n")
	})
	mux.HandleFunc("/hls.m3u8", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-STREAM-INF:BANDWIDTH=128000\nchunks.m3u8\n")
	})
	mux.HandleFunc("/page", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, "<!doctype html><title>Listen live</title>")
	})
	mux.HandleFunc("/empty.pls", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "[playlist]\nNumberOfEntries=0\n")
	})
	mux.HandleFunc("/image.png", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		fmt.Fprint(w, "\x89PNG")
	})
	mux.HandleFunc("/slow.mp3", func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestResolveStation(t *testing.T) {
	srv := radioServer(t)
	live := srv.URL + "/live.mp3"
	cases := []struct {
		path, stream, name, err string
	}{
		{path: "/live.mp3", stream: live, name: "Test FM"},
		{path: "/station.pls", stream: live, name: "Jazz Lounge"},
		{path: "/station.m3u", stream: live, name: "Morning Radio"},
		{path: "/nested.m3u", stream: live, name: "Jazz Lounge"},
		{path: "/hls.m3u8", stream: srv.URL + "/hls.m3u8"},
		{path: "/page", err: "web page"},
		{path: "/empty.pls", err: "no stream links"},
		{path: "/loop.m3u", err: "playlists inside playlists"},
		{path: "/image.png", err: "doesn't look like"},
		{path: "/missing", err: "404"},
	}
	for _, c := range cases {
		t.Run(c.path, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			start := time.Now()
			got, err := ResolveStation(ctx, http.DefaultClient, srv.URL+c.path)
			if c.err != "" {
				if err == nil || !strings.Contains(err.Error(), c.err) {
					t.Fatalf("err = %v, want %q", err, c.err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got.Stream != c.stream || got.Name != c.name {
				t.Fatalf("got %+v, want stream %s name %q", got, c.stream, c.name)
			}
			if time.Since(start) > 500*time.Millisecond {
				t.Fatalf("took %v: it waited for the stream to end", time.Since(start))
			}
		})
	}
}

func TestResolveTimesOut(t *testing.T) {
	srv := radioServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_, err := ResolveStation(ctx, http.DefaultClient, srv.URL+"/slow.mp3")
	if err == nil || !strings.Contains(err.Error(), "in time") {
		t.Fatalf("err = %v", err)
	}
}

func TestResolveEndpoint(t *testing.T) {
	e := newEnv(t)
	srv := radioServer(t)
	for _, c := range []struct {
		url  string
		code int
	}{
		{srv.URL + "/station.pls", http.StatusOK},
		{"file:///etc/passwd", http.StatusBadRequest},
		{"not a link", http.StatusBadRequest},
		{srv.URL + "/page", http.StatusBadGateway},
	} {
		rec := e.do("POST", "/api/music/resolve", tv, map[string]string{"url": c.url}, nil)
		if rec.Code != c.code {
			t.Errorf("%s: %d %s, want %d", c.url, rec.Code, rec.Body.String(), c.code)
		}
	}
	// A LAN browser that hasn't paired can't use it.
	if rec := e.do("POST", "/api/music/resolve", lan, map[string]string{"url": srv.URL + "/live.mp3"}, nil); rec.Code == http.StatusOK {
		t.Error("unpaired LAN browser resolved a link")
	}
}
