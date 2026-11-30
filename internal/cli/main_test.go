package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestMain keeps the tests out of the user's state directory: a test that does not give one of its own
// shares a temporary one.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "kspaces-cli-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("XDG_STATE_HOME", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// keepSpaces has this machine's server keep the repositories at roots as spaces, in a state directory of
// the test's own, as making them with new-space would: the config lists none.
func keepSpaces(t *testing.T, roots ...string) {
	t.Helper()
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	var entries []string
	for _, root := range roots {
		entries = append(entries, fmt.Sprintf(`{"dir":%q,"repo":true}`, root))
	}
	if err := os.MkdirAll(filepath.Join(state, "kspaces"), 0o755); err != nil {
		t.Fatal(err)
	}
	data := `{"spaces":[` + strings.Join(entries, ",") + `]}`
	if err := os.WriteFile(filepath.Join(state, "kspaces", "spaces.json"), []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}
