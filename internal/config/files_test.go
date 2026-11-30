package config

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// configDir writes files into a fresh config directory, by name, and points Load at it.
func configDir(t *testing.T, files map[string]string) string {
	t.Helper()
	t.Setenv("HOME", "/home/me")
	base := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", base)
	t.Setenv(EnvVar, "")
	dir := filepath.Join(base, "kspaces")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const mainConfig = `layout = "review"

[worktrees]
dir = ".wt"

[[commands]]
name = "gr"
run = ["gr"]
`

const workConfig = `[space.api]
worktree_layout = "review"

[worktrees]
branch_prefix = "pr/me"
delete_branch = true

[[layouts]]
name = "review"
tabs = [{ panes = [{ command = "gr" }] }]
`

// The other .toml files beside kspaces.toml add up with it, by name after it, as one file saying all of
// it would: lists one after another, settings each from the file that sets them, and what one file
// names from another, a layout running another's command, found. Hidden and other files are left out.
func TestLoadFiles(t *testing.T) {
	configDir(t, map[string]string{
		"kspaces.toml":        mainConfig,
		"conf.d/work.toml":    workConfig,
		"conf.d/extra.toml":   "[editor]\nvim = true\n",
		".kspaces.toml.123":   "nope = 1\n",
		"conf.d/.hidden.toml": "nope = 1\n",
		"notes.txt":           "nope",
	})
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want, err := Parse(`layout = "review"

[worktrees]
dir = ".wt"
branch_prefix = "pr/me"
delete_branch = true

[editor]
vim = true

[space.api]
worktree_layout = "review"

[[commands]]
name = "gr"
run = ["gr"]

[[layouts]]
name = "review"
tabs = [{ panes = [{ command = "gr" }] }]
`)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

// Without kspaces.toml the other files are the config; without any file, it is missing.
func TestLoadFilesWithoutMain(t *testing.T) {
	configDir(t, map[string]string{"conf.d/work.toml": "launch = [\"x\"]\n"})
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want, _ := Parse("launch = [\"x\"]\n")
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
	configDir(t, nil)
	if _, err := Load(); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("no files: %v", err)
	}
}

// A config.toml, kspaces.toml's earlier name, is an error saying to rename it, and another file beside
// kspaces.toml one saying to move it into conf.d.
func TestLoadFilesLegacy(t *testing.T) {
	for _, c := range []struct {
		name string
		want string
	}{
		{"config.toml", "the config is kspaces.toml now; rename config.toml to it"},
		{"work.toml", "move work.toml into conf.d, where the other config files are read from"},
	} {
		dir := configDir(t, map[string]string{c.name: "spaces = [\"~/api\"]\n"})
		if _, err := Load(); err == nil || err.Error() != dir+": "+c.want {
			t.Errorf("%s: %v", c.name, err)
		}
	}
}

// A setting, a key of a space, a command or a layout in two files is an error naming both; an error in one
// file names it, and one of them all the directory.
func TestLoadFilesErrors(t *testing.T) {
	main := "[worktrees]\ndir = \".wt\"\n\n[space.gr]\nlayout = \"review\"\n\n[[commands]]\nname = \"gr\"\nrun = [\"gr\"]\n\n[[layouts]]\nname = \"review\"\ntabs = [{ panes = [{}] }]\n"
	for _, c := range []struct {
		work string
		// Whether the error is work.toml's alone rather than the files'.
		own  bool
		want string
	}{
		{"launch = [\"x\"]\n[worktrees]\ndir = \"w\"\n", false, "worktrees.dir is set both in kspaces.toml and in conf.d/work.toml; set it in one"},
		{"[space.gr]\nlayout = \"review\"\n", false, "gr's layout is set both in kspaces.toml and in conf.d/work.toml; set it in one"},
		{"[[commands]]\nname = \"gr\"\nrun = [\"x\"]\n", false, "commands: gr is defined both in kspaces.toml and in conf.d/work.toml; define it in one"},
		{"[[layouts]]\nname = \"other\"\ntabs = [{ panes = [{ command = \"nope\" }] }]\n", false,
			`layouts: other: tab 1 pane 1: command is "nope", no command has that name`},
		{"nope = 1\n", true, "unknown keys: nope"},
	} {
		dir := configDir(t, map[string]string{"kspaces.toml": main, "conf.d/work.toml": c.work})
		where := dir
		if c.own {
			where = filepath.Join(dir, "conf.d/work.toml")
		}
		if _, err := Load(); err == nil || err.Error() != where+": "+c.want {
			t.Errorf("%q: %v", c.work, err)
		}
	}
}

// A layout is saved in the file that has it, and a new one in kspaces.toml, each checked with the other
// files: kspaces.toml's layout can run work.toml's command.
func TestSaveLayoutFiles(t *testing.T) {
	dir := configDir(t, map[string]string{
		"kspaces.toml":     "spaces = [\"~/a\"]\n",
		"conf.d/work.toml": "[[commands]]\nname = \"gr\"\nrun = [\"gr\"]\n\n[[layouts]]\nname = \"review\"\ntabs = [{ panes = [{}] }]\n",
	})
	l := Layout{Name: "review", Tabs: []LayoutTab{{Panes: []Pane{{Command: "gr"}}}}}
	if err := SaveLayout(l, true); err != nil {
		t.Fatal(err)
	}
	l.Name = "new"
	if err := SaveLayout(l, false); err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(filepath.Join(dir, "kspaces.toml"))
	b, _ := os.ReadFile(filepath.Join(dir, "conf.d/work.toml"))
	got := []string{string(a), string(b)}
	want := []string{
		"spaces = [\"~/a\"]\n\n[[layouts]]\nname = \"new\"\n[[layouts.tabs]]\npanes = [\n  { command = \"gr\" },\n]\n",
		"[[commands]]\nname = \"gr\"\nrun = [\"gr\"]\n\n[[layouts]]\nname = \"review\"\n[[layouts.tabs]]\npanes = [\n  { command = \"gr\" },\n]\n",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// The overlays of the environments, in KSPACES_ENV's order, then kspaces.local.toml, come after the other
// files and take the place of what they set: a setting, a key of a space, a command or layout called the
// same. An environment not listed is left out.
func TestLoadOverlays(t *testing.T) {
	configDir(t, map[string]string{
		"kspaces.toml":     mainConfig,
		"conf.d/work.toml": workConfig,
		"kspaces.mbp.toml": `layout = "shell"

[worktrees]
dir = ".mbp"

[space.api]
worktree_layout = "shell"

[sidebar]
width = 30

[[commands]]
name = "gr"
run = ["gr", "--mbp"]

[[layouts]]
name = "shell"
tabs = [{ panes = [{}] }]
`,
		"kspaces.desk.toml":  "[worktrees]\ndir = \".desk\"\n",
		"kspaces.other.toml": "[worktrees]\ndir = \".other\"\n",
		"kspaces.local.toml": "[sidebar]\nwidth = 32\n",
	})
	t.Setenv(EnvVar, "desk,mbp")
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want, err := Parse(`layout = "shell"

[worktrees]
dir = ".mbp"
branch_prefix = "pr/me"
delete_branch = true

[sidebar]
width = 32

[space.api]
worktree_layout = "shell"

[[commands]]
name = "gr"
run = ["gr", "--mbp"]

[[layouts]]
name = "review"
tabs = [{ panes = [{ command = "gr" }] }]

[[layouts]]
name = "shell"
tabs = [{ panes = [{}] }]
`)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

// An overlay is checked as the other files are: what it defines twice itself is an error naming it.
func TestLoadOverlayErrors(t *testing.T) {
	dir := configDir(t, map[string]string{
		"kspaces.toml":     mainConfig,
		"kspaces.mbp.toml": "[[commands]]\nname = \"x\"\nrun = [\"x\"]\n\n[[commands]]\nname = \"x\"\nrun = [\"y\"]\n",
	})
	t.Setenv(EnvVar, "mbp")
	if _, err := Load(); err == nil || err.Error() != dir+": commands: x is defined twice" {
		t.Errorf("got %v", err)
	}
}

// KSPACES_ENV's names in order, each once, local and empty ones left out; unset, the host's name.
func TestEnvs(t *testing.T) {
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	host, _, _ = strings.Cut(host, ".")
	os.Unsetenv(EnvVar)
	t.Cleanup(func() { os.Unsetenv(EnvVar) })
	got, err := Envs()
	if want := []string{host}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("unset: %q, %v, want %q", got, err, want)
	}
	t.Setenv(EnvVar, " work, mbp,,local,work")
	got, err = Envs()
	if want := []string{"work", "mbp"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("listed: %q, %v, want %q", got, err, want)
	}
	t.Setenv(EnvVar, "")
	if got, err = Envs(); err != nil || got != nil {
		t.Errorf("empty: %q, %v", got, err)
	}
	t.Setenv(EnvVar, "../x")
	if _, err = Envs(); err == nil || err.Error() != `KSPACES_ENV: "../x" cannot name a config file` {
		t.Errorf("a path: %v", err)
	}
}

// A layout an overlay has in place of kspaces.toml's is saved in the overlay, as it is the one in use.
func TestSaveLayoutOverlay(t *testing.T) {
	dir := configDir(t, map[string]string{
		"kspaces.toml":     "[[layouts]]\nname = \"review\"\ntabs = [{ panes = [{}] }]\n",
		"kspaces.mbp.toml": "[[layouts]]\nname = \"review\"\ntabs = [{ panes = [{}] }]\n",
	})
	t.Setenv(EnvVar, "mbp")
	if err := SaveLayout(Layout{Name: "review", Tabs: []LayoutTab{{Panes: []Pane{{Command: "", Cwd: "/x"}}}}}, true); err != nil {
		t.Fatal(err)
	}
	a, _ := os.ReadFile(filepath.Join(dir, "kspaces.toml"))
	b, _ := os.ReadFile(filepath.Join(dir, "kspaces.mbp.toml"))
	got := []string{string(a), string(b)}
	want := []string{
		"[[layouts]]\nname = \"review\"\ntabs = [{ panes = [{}] }]\n",
		"[[layouts]]\nname = \"review\"\n[[layouts.tabs]]\npanes = [\n  { cwd = \"/x\" },\n]\n",
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q\nwant %q", got, want)
	}
}

// This machine among [hosts], as a config every host shares lists it, is left out, whatever its case.
func TestLoadHostsLeavesThisOut(t *testing.T) {
	host, err := shortHostname()
	if err != nil {
		t.Fatal(err)
	}
	other := strings.ToLower(host)
	if other == host {
		other = strings.ToUpper(host)
	}
	configDir(t, map[string]string{
		"kspaces.toml": "[hosts.white]\n[hosts." + other + "]\nssh = \"me@here\"\n",
	})
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]HostSettings{"white": {}}; !reflect.DeepEqual(got.Hosts, want) {
		t.Errorf("got %+v, want %+v", got.Hosts, want)
	}
}
