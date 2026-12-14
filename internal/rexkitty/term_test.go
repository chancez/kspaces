package rexkitty

import (
	"os"
	"reflect"
	"testing"

	"github.com/chancez/kspaces/internal/mirror"
	"github.com/chancez/kspaces/internal/term"
)

// A launch opens as kitty's launch action would: its place and side as kitty's type and location, its
// variables by name, and $VAR in its environment expanded.
func TestSpecOf(t *testing.T) {
	t.Setenv("KSPACES_TEST_HOME", "/home/me")
	got := []launchSpec{
		specOf(term.Launch{
			Place: term.PlaceSplit, Anchor: "7", Side: term.SideBelow, Size: 30, Cwd: "/src/gr", Session: "gr@dev",
			Vars: []string{"kspaces_space=gr", "kspaces_worktree=dev"}, Env: []string{"HOME=$KSPACES_TEST_HOME"},
			Argv: []string{"make", "test"}, Hold: true, KeepFocus: true, Via: []string{"launch"},
		}),
		specOf(term.Launch{Place: term.PlaceTab, Session: "gr", TabTitle: "logs"}),
	}
	want := []launchSpec{
		{
			Where: inSplit, Side: term.SideBelow, Size: 30, Cwd: "/src/gr", Session: "gr@dev",
			Vars: map[string]string{"kspaces_space": "gr", "kspaces_worktree": "dev"}, Env: []string{"HOME=/home/me"},
			Argv: []string{"make", "test"}, Hold: true, KeepFocus: true,
		},
		{Where: inTab, Session: "gr", TabTitle: "logs"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%+v\nwant\n%+v", got, want)
	}
}

// A panel floats in the middle of the tab, sized and told the pane it is for; a float floats there too;
// any other popup, and one for no pane, is an overlay.
func TestPopupSpec(t *testing.T) {
	argv := []string{"kspaces", "new", "/src/gr"}
	got := []launchSpec{
		popupSpec(term.Popup{Panel: true, Columns: 80, Lines: 20}, "7", "kspaces_form", argv),
		popupSpec(term.Popup{Float: true, Size: "60%x50%"}, "7", "kspaces_form", argv),
		popupSpec(term.Popup{Panel: true}, "", "kspaces_picker", argv),
	}
	want := []launchSpec{
		{Where: inPanel, Columns: 80, Lines: 20, Vars: map[string]string{"kspaces_form": "1", "kspaces_popup": "1"}, Env: []string{"KSPACES_FROM=7"}, Argv: argv},
		{Where: inFloat, FloatSize: "60%x50%", Vars: map[string]string{"kspaces_form": "1"}, Argv: argv},
		{Where: overAnchor, Vars: map[string]string{"kspaces_picker": "1"}, Argv: argv},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%+v\nwant\n%+v", got, want)
	}
}

// kspaces' own program launched on another host's block runs on this machine, relayed there with its
// directory and environment; another program runs there as it is.
func TestRelayed(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	got := []launchSpec{
		launchSpec{Where: overAnchor, Cwd: "/src/gr", Env: []string{"A=1"}, Argv: []string{exe, "edit-space", "gr"}}.relayed(),
		launchSpec{Where: inSplit, Cwd: "/home/me", Argv: []string{"htop"}}.relayed(),
	}
	argv := []string{"kspaces", "mirror", "run", "--front", mirror.Name(), "--cwd", "/src/gr"}
	for _, kv := range append(PassEnv(), "A=1") {
		argv = append(argv, "--env", kv)
	}
	want := []launchSpec{
		{Where: overAnchor, Argv: append(argv, "--", "edit-space", "gr")},
		{Where: inSplit, Cwd: "/home/me", Argv: []string{"htop"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("relayed\n%+v\nwant\n%+v", got, want)
	}
}
