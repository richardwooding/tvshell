// Package wallpaper stores uploaded wallpaper media.
package wallpaper

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// MaxBytes is the largest accepted upload.
const MaxBytes = 512 << 20

var kinds = map[string]string{
	".jpg": "image", ".jpeg": "image", ".png": "image", ".webp": "image", ".avif": "image",
	".mp4": "video", ".webm": "video",
}

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,120}$`)

// Item is one stored file.
type Item struct {
	Name     string    `json:"name"`
	Kind     string    `json:"kind"` // image or video
	URL      string    `json:"url"`
	Size     int64     `json:"size"`
	Modified time.Time `json:"modified"`
}

// Library is a directory of media files served under URLPrefix.
type Library struct {
	Dir       string
	URLPrefix string
}

// Open creates the directory if needed.
func Open(dir, urlPrefix string) (*Library, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Library{Dir: dir, URLPrefix: strings.TrimRight(urlPrefix, "/")}, nil
}

// CleanName validates a file name and returns the stored name and its kind.
func CleanName(name string) (clean, kind string, err error) {
	name = strings.ReplaceAll(filepath.Base(name), " ", "-")
	if !nameRe.MatchString(name) {
		return "", "", fmt.Errorf("wallpaper: bad file name %q", name)
	}
	kind, ok := kinds[strings.ToLower(filepath.Ext(name))]
	if !ok {
		return "", "", errors.New("wallpaper: only jpg, png, webp, avif, mp4 and webm files are accepted")
	}
	return name, kind, nil
}

// Save stores r under name, replacing any file with the same name.
func (l *Library) Save(name string, r io.Reader) (Item, error) {
	clean, kind, err := CleanName(name)
	if err != nil {
		return Item{}, err
	}
	tmp, err := os.CreateTemp(l.Dir, ".upload-")
	if err != nil {
		return Item{}, err
	}
	defer os.Remove(tmp.Name())
	n, err := io.Copy(tmp, io.LimitReader(r, MaxBytes+1))
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return Item{}, err
	}
	if n > MaxBytes {
		return Item{}, fmt.Errorf("wallpaper: file larger than %d MiB", MaxBytes>>20)
	}
	dst := filepath.Join(l.Dir, clean)
	if err := os.Rename(tmp.Name(), dst); err != nil {
		return Item{}, err
	}
	st, err := os.Stat(dst)
	if err != nil {
		return Item{}, err
	}
	return l.item(clean, kind, st), nil
}

func (l *Library) item(name, kind string, st os.FileInfo) Item {
	return Item{Name: name, Kind: kind, URL: l.URLPrefix + "/" + name, Size: st.Size(), Modified: st.ModTime().UTC()}
}

// List returns stored files, newest first.
func (l *Library) List() ([]Item, error) {
	ents, err := os.ReadDir(l.Dir)
	if err != nil {
		return nil, err
	}
	var out []Item
	for _, e := range ents {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		_, kind, err := CleanName(e.Name())
		if err != nil {
			continue
		}
		st, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, l.item(e.Name(), kind, st))
	}
	slices.SortFunc(out, func(a, b Item) int { return b.Modified.Compare(a.Modified) })
	return out, nil
}

// Delete removes a file.
func (l *Library) Delete(name string) error {
	clean, _, err := CleanName(name)
	if err != nil || clean != name {
		return fmt.Errorf("wallpaper: bad file name %q", name)
	}
	return os.Remove(filepath.Join(l.Dir, clean))
}
