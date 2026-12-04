package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/spacestest"
)

// hide hides each space named on this machine's server, and says which it has none of; unhide shows it again. SPACE@DIR hides the space's worktree alone.
func TestHide(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	spacestest.Keep(t, "/src/gr")
	spaces.UseHost(nil)
	defer spaces.UseHost(nil)
	if err := os.MkdirAll(filepath.Join(cfgDir, "kspaces"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "kspaces", "kspaces.toml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) string {
		var out bytes.Buffer
		a := &app{stdout: &out, stderr: &out}
		cmd := a.rootCommand()
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			return "error: " + err.Error()
		}
		return out.String()
	}
	kept := func() []spaces.KeptSpace {
		hd, err := spaces.ThisHost().Load(true)
		if err != nil {
			t.Fatal(err)
		}
		return hd.AdHoc
	}
	got := []any{run("hide", "gr", "nope"), kept(), run("unhide", "gr"), run("hide", "gr@dev"), kept()}
	want := []any{"error: nope: no such space", []spaces.KeptSpace{{ID: "id:/src/gr", Name: "gr", Root: "/src/gr", Hidden: true}},
		"", "", []spaces.KeptSpace{{ID: "id:/src/gr", Name: "gr", Root: "/src/gr", HiddenWorktrees: []string{"dev"}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}
