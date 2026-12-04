package cli

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/gittest"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/spacestest"
)

// trust --yes trusts a space's file from any of its worktrees, so list no longer says it is untrusted;
// --revoke forgets it again. A broken file, or a space without one, is an error, and list says what is
// wrong with a broken one trusted.
func TestTrust(t *testing.T) {
	r := gittest.New(t)
	r.Commit("first")
	linked := r.Worktree("dev", ".worktrees/dev")
	other := gittest.New(t)
	other.Commit("first")
	cfgDir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", cfgDir)
	spacestest.Keep(t, r.Dir, other.Dir)
	if err := os.MkdirAll(filepath.Join(cfgDir, "kspaces"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "kspaces", "kspaces.toml"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(r.Dir, config.SpaceFileName)
	write := func(text string) {
		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("[[commands]]\nname = \"test\"\nrun = [\"make\", \"test\"]\n")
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
	name, otherName := filepath.Base(r.Dir), filepath.Base(other.Dir)
	// Kept by spacestest.Keep, which gives them no ID.
	worktrees := fmt.Sprintf("%s\t%s\tmain\t\n%s@dev\t%s\tdev\t\n", name, r.Dir, name, linked.Dir)
	others := fmt.Sprintf("%s\t%s\tmain\t\n", otherName, other.Dir)
	untrusted := fmt.Sprintf("%s\t%s\tuntrusted config: kspaces trust %s\n", name, file, r.Dir)
	got := []string{
		run("list"),
		run("trust", "--yes", linked.Dir),
		run("list"),
		run("trust", "--revoke", file),
		run("list"),
		run("trust", "--yes", other.Dir),
		run("trust", "--yes", "--revoke", r.Dir),
	}
	write("nope = 1\n")
	got = append(got, run("trust", "--yes", r.Dir))
	// Trusted while broken, as when trusted and then a layout it names goes from the global config.
	if err := spaces.Trust(file, []byte("nope = 1\n")); err != nil {
		t.Fatal(err)
	}
	got = append(got, run("list"))
	want := []string{
		worktrees + untrusted + others,
		"",
		worktrees + others,
		"",
		worktrees + untrusted + others,
		"error: " + otherName + " has no .kspaces.toml",
		"error: if any flags in the group [yes revoke] are set none of the others can be; [revoke yes] were all set",
		"error: " + config.Tilde(file) + ": unknown keys: nope",
		worktrees + fmt.Sprintf("%s\t%s\terror: %s: unknown keys: nope\n", name, r.Dir, config.Tilde(file)) + others,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%q\nwant\n%q", got, want)
	}
}

// trust --host has the host trust its copy's file as it has it, by the space's name or root there, or
// forget it with --revoke; nothing is trusted here.
func TestTrustOnHost(t *testing.T) {
	asked := useHomelab(t)
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	var errs []string
	for _, args := range [][]string{
		{"trust", "--host", "white", "--yes", "homelab"},
		{"trust", "--host", "white", "--revoke", "/home/me/homelab"},
		{"trust", "--host", "white", "--yes"},
	} {
		var out bytes.Buffer
		cmd := (&app{stdout: &out, stderr: &out}).rootCommand()
		cmd.SetArgs(args)
		if err := cmd.Execute(); err != nil {
			errs = append(errs, err.Error())
		}
	}
	type result struct {
		Asked []string
		Errs  []string
	}
	got := result{*asked, errs}
	want := result{
		Asked: []string{`trust /home/me/homelab "[worktrees]\nbranch_prefix = \"cz\"\n" false`, `trust /home/me/homelab "" true`},
		Errs:  []string{"--host needs the space on that host, its root or name"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
}
