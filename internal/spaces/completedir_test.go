package spaces

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// A directory typed completes to the directories in its parent whose names start with what follows its
// last /, ~/ as typed, hidden ones only for a dot typed, files left out; as far as they agree.
func TestCompleteDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, d := range []string{"src/kspaces", "src/kitty", "srv", ".config", "notes"} {
		if err := os.MkdirAll(filepath.Join(home, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, "src", "kfile"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	got := []any{CompleteDir("~/s"), CompleteDir("~/"), CompleteDir("~/."), CompleteDir("~/src/k"), CompletedDir("~/src/k", CompleteDir("~/src/k")), CompletedDir("~/n", CompleteDir("~/n")), CompleteDir("notes")}
	want := []any{[]string{"~/src/", "~/srv/"}, []string{"~/notes/", "~/src/", "~/srv/"}, []string{"~/.config/"}, []string{"~/src/kitty/", "~/src/kspaces/"}, "~/src/k", "~/notes/", []string(nil)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
