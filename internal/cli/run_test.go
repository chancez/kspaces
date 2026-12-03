package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// A command line after -- needs a word, and takes no form or inputs; --background needs --yes or one. The
// config is an empty one of the test's own, as --background is checked once it has loaded.
func TestRunArgsFlags(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	if err := os.MkdirAll(filepath.Join(cfgDir, "kspaces"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "kspaces", "kspaces.toml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, args := range [][]string{
		{"run", ".", "--"},
		{"run", "--yes", ".", "--", "ls"},
		{"run", "--input", "prompt=x", "--", "ls"},
		{"run", "--background", "claude"},
	} {
		var out bytes.Buffer
		cmd := (&app{stdout: &out, stderr: &out}).rootCommand()
		cmd.SetArgs(args)
		got = append(got, cmd.ExecuteContext(context.Background()).Error())
	}
	want := []string{
		"no command after --",
		"a command after -- takes no --from, --yes or --input",
		"a command after -- takes no --from, --yes or --input",
		"--background needs --yes",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}
