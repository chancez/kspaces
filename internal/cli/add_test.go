package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/chancez/kspaces/internal/gittest"
	"github.com/chancez/kspaces/internal/spaces"
)

// add --yes makes the space of the repository PATH is in, or of a plain directory an ad hoc one named
// after it, as new-space --dir does.
func TestAdd(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".state"))
	spaces.UseHost(nil)
	defer spaces.UseHost(nil)
	for _, dir := range []string{filepath.Join(home, "repo", "sub"), filepath.Join(home, "plain"), filepath.Join(home, ".config", "kspaces")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(home, ".config", "kspaces", "kspaces.toml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	gittest.At(t, filepath.Join(home, "repo"))
	for _, path := range []string{filepath.Join(home, "repo", "sub"), filepath.Join(home, "plain")} {
		var out bytes.Buffer
		cmd := (&app{stdout: &out, stderr: &out}).rootCommand()
		cmd.SetArgs([]string{"add", "--yes", "--background", path})
		if err := cmd.Execute(); err != nil {
			t.Fatalf("add %s: %v\n%s", path, err, out.String())
		}
	}
	hd, err := spaces.ThisHost().Load(false)
	if err != nil {
		t.Fatal(err)
	}
	want := []spaces.KeptSpace{
		{ID: "id:" + filepath.Join(home, "repo"), Name: "repo", Root: filepath.Join(home, "repo")},
		{ID: "id:plain", Name: "plain", Dir: filepath.Join(home, "plain")},
	}
	if !reflect.DeepEqual(hd.AdHoc, want) {
		t.Errorf("kept %+v, want %+v", hd.AdHoc, want)
	}
}
