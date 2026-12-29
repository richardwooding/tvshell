package widgets

import (
	"os"
	"path/filepath"
	"testing"
)

// The example and template manifests in the repo must stay valid.
func TestExampleManifestsAreValid(t *testing.T) {
	paths, _ := filepath.Glob("../../examples/*/" + ManifestFile)
	if len(paths) == 0 {
		t.Fatal("no example manifests found")
	}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ParseManifest(b); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
}
