package wallpaper

import (
	"strings"
	"testing"
)

func TestSaveListDelete(t *testing.T) {
	l, err := Open(t.TempDir(), "/media/wallpapers/")
	if err != nil {
		t.Fatal(err)
	}
	it, err := l.Save("My Beach.JPG", strings.NewReader("jpegdata"))
	if err != nil {
		t.Fatal(err)
	}
	if it.Name != "My-Beach.JPG" || it.Kind != "image" || it.URL != "/media/wallpapers/My-Beach.JPG" {
		t.Fatalf("item %+v", it)
	}
	if _, err := l.Save("loop.mp4", strings.NewReader("mp4")); err != nil {
		t.Fatal(err)
	}
	items, _ := l.List()
	if len(items) != 2 {
		t.Fatalf("list %+v", items)
	}
	if err := l.Delete("loop.mp4"); err != nil {
		t.Fatal(err)
	}
	if items, _ := l.List(); len(items) != 1 {
		t.Fatalf("after delete %+v", items)
	}
}

func TestRejectsBadNames(t *testing.T) {
	l, _ := Open(t.TempDir(), "/m")
	for _, n := range []string{"evil.exe", ".hidden.png", "a.html"} {
		if _, err := l.Save(n, strings.NewReader("x")); err == nil {
			t.Errorf("%s: expected error", n)
		}
	}
	if err := l.Delete("../../etc/passwd.png"); err == nil {
		t.Error("traversal delete accepted")
	}
}
