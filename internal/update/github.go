package update

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Repo is where tvshell is released. The Applier only ever downloads from
// here; it is not configurable.
const Repo = "richardwooding/tvshell"

// Release is a published tvshell release.
type Release struct {
	Version   string    `json:"version"`
	Notes     string    `json:"notes"`
	URL       string    `json:"url"`
	Published time.Time `json:"published"`
	// HasAsset reports whether the release has a package for this device.
	HasAsset bool `json:"hasAsset"`
}

type ghRelease struct {
	TagName     string    `json:"tag_name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []struct {
		Name string `json:"name"`
	} `json:"assets"`
}

// maxNotes caps release notes shown in the admin.
const maxNotes = 16 << 10

// latestRelease asks GitHub for the latest (non-draft, non-pre-release)
// release of Repo.
func latestRelease(ctx context.Context, client *http.Client, apiBase, token, arch string) (*Release, error) {
	u := strings.TrimRight(apiBase, "/") + "/repos/" + Repo + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "tvshell-updater")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub: %s", resp.Status)
	}
	var gr ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&gr); err != nil {
		return nil, fmt.Errorf("GitHub release: %w", err)
	}
	if gr.Draft || gr.Prerelease {
		return nil, fmt.Errorf("latest release %s is not final", gr.TagName)
	}
	v, err := ParseVersion(gr.TagName)
	if err != nil {
		return nil, err
	}
	notes := gr.Body
	if len(notes) > maxNotes {
		notes = notes[:maxNotes] + "…"
	}
	rel := &Release{Version: v.String(), Notes: notes, URL: gr.HTMLURL, Published: gr.PublishedAt}
	want := AssetName(v, arch)
	for _, a := range gr.Assets {
		if a.Name == want {
			rel.HasAsset = true
		}
	}
	return rel, nil
}
