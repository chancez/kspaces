// Package spacestest keeps spaces for tests, as this machine's kspaces server would.
package spacestest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/chancez/kspaces/internal/state"
)

// Keep writes this machine's spaces file, in the state directory, keeping the repositories at roots as
// spaces, in order, in no group, until the test ends.
func Keep(t testing.TB, roots ...string) {
	t.Helper()
	type entry struct {
		Dir  string `json:"dir"`
		Repo bool   `json:"repo"`
	}
	entries := []entry{}
	for _, root := range roots {
		entries = append(entries, entry{Dir: root, Repo: true})
	}
	data, err := json.Marshal(map[string]any{"spaces": entries})
	if err != nil {
		t.Fatal(err)
	}
	dir, err := state.Dir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "spaces.json")
	before, err := os.ReadFile(path)
	had := err == nil
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	// The state directory may be the package's, shared by its tests: left as it was.
	t.Cleanup(func() {
		if had {
			_ = os.WriteFile(path, before, 0o644)
		} else {
			_ = os.Remove(path)
		}
	})
}
