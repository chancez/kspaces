package kitty

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/chancez/kspaces/internal/term"
)

// fakeKitten puts a kitten on PATH that records each call, its arguments one a line, prints ls for
// `@ ls`, and fails a launch of a panel or a float when refuse is not empty, as kitty does on X11 or
// before floats. It returns the
// calls so far.
func fakeKitten(t *testing.T, ls, refuse string) func() [][]string {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	// Only shell builtins: PATH is this directory alone.
	script := `#!/bin/sh
for a; do printf '%s\n' "$a"; done >> ` + log + `
echo -- >> ` + log + `
case "$2 $3" in
"ls ") printf '%s\n' '` + ls + `' ;;
"launch --type=os-panel"|"launch --type=float-tab") if [ -n "` + refuse + `" ]; then echo "` + refuse + `" >&2; exit 1; fi ;;
esac
`
	if err := os.WriteFile(filepath.Join(dir, "kitten"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	t.Setenv("KITTY_INSTALLATION_DIR", "")
	return func() [][]string {
		data, err := os.ReadFile(log)
		if err != nil {
			return nil
		}
		var out [][]string
		for _, call := range strings.Split(strings.TrimSuffix(string(data), "--\n"), "--\n") {
			out = append(out, strings.Split(strings.TrimSuffix(call, "\n"), "\n"))
		}
		return out
	}
}

// A panel is centered, of the popup's size, takes the keyboard, sits above other windows and is told
// the window it is for; a float is modal over that window's tab, of the popup's size; an overlay goes over
// that window, as it always has.
func TestLaunchPopup(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	panel := term.Popup{Panel: true, Columns: 90, Lines: 24}
	panelLaunch := []string{
		"@", "launch", "--type=os-panel", "--os-panel", "edge=center-sized", "--os-panel", "columns=90",
		"--os-panel", "lines=24", "--os-panel", "focus-policy=exclusive", "--os-panel", "layer=overlay",
		"--var=kspaces_form=1", "--var=kspaces_popup=1", "--env", "KSPACES_FROM=11", exe, "new", "/src/gr",
	}
	float := term.Popup{Float: true, Size: "60%x70%"}
	floatLaunch := []string{
		"@", "launch", "--type=float-tab", "--match", "window_id:11", "--float-spec", "size=60%x70% " + floatSpec,
		"--var=kspaces_form=1", exe, "new", "/src/gr",
	}
	overlayLaunch := []string{"@", "launch", "--type=overlay", "--var=kspaces_form=1", "--next-to", "id:11", exe, "new", "/src/gr"}
	for _, c := range []struct {
		name   string
		p      term.Popup
		from   term.ID
		refuse string
		kind   string
		want   [][]string
	}{
		{"overlay", term.Popup{}, "11", "", "", [][]string{overlayLaunch}},
		{"overlay over the active window", term.Popup{}, "", "", "", [][]string{{"@", "launch", "--type=overlay", "--var=kspaces_form=1", exe, "new", "/src/gr"}}},
		{"panel", panel, "11", "", "", [][]string{panelLaunch}},
		// With no window to be for, it would be for no session.
		{"panel for no window", panel, "", "", "", [][]string{{"@", "launch", "--type=overlay", "--var=kspaces_form=1", exe, "new", "/src/gr"}}},
		{"panel refused", panel, "11", "Creating desktop panels is not supported on this platform", "panel", [][]string{panelLaunch, overlayLaunch}},
		{"float", float, "11", "", "", [][]string{floatLaunch}},
		{"float refused", float, "11", "unknown type float-tab", "floating window", [][]string{floatLaunch, overlayLaunch}},
	} {
		calls := fakeKitten(t, "", c.refuse)
		acted.Store(false)
		err := LaunchPopup(c.p, c.from, "kspaces_form", "new", "/src/gr")
		// The popup has the keyboard, so a panel closing after opening it leaves it there.
		if !Acted() {
			t.Errorf("%s: opened a popup, but not Acted", c.name)
		}
		if got := calls(); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: launched %q, want %q", c.name, got, c.want)
		}
		var refused *term.PopupRefused
		switch {
		case c.refuse == "" && err != nil:
			t.Errorf("%s: %v", c.name, err)
		case c.refuse != "" && (!errors.As(err, &refused) || err.Error() != "opened an overlay, as the terminal could not open a "+c.kind+": kitten @ launch: "+c.refuse):
			t.Errorf("%s: error %v", c.name, err)
		}
	}
}

// forgetLeft lets a test leave a panel afresh, as each process leaves its panel once.
func forgetLeft(t *testing.T) {
	left.Store(false)
	t.Cleanup(func() { left.Store(false) })
}

// In a panel the first action leaves it, so a kitten launcher acting on kitty's active tab acts on the
// window's OS window, and each runs on the window the panel was opened from, unless it names its own.
func TestActionInPanel(t *testing.T) {
	forgetLeft(t)
	calls := fakeKitten(t, `[{"is_focused": true, "tabs": [{"windows": [{"id": 11}]}]}, {"tabs": [{"windows": [{"id": 20}]}]}]`, "")
	if err := Action("launch", "--type=tab"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(term.FromEnv, "11")
	if err := Action("launch", "--type=tab"); err != nil {
		t.Fatal(err)
	}
	if err := Action("--match=id:5", "launch", "--type=window"); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"@", "action", "launch", "--type=tab"},
		{"@", "focus-window", "--match", "id:11"},
		{"@", "ls"},
		{"@", "action", "--match=id:11", "launch", "--type=tab"},
		{"@", "action", "--match=id:5", "launch", "--type=window"},
	}
	if got := calls(); !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if !Acted() {
		t.Error("actions ran, but not Acted")
	}
}

// An action in a panel kitty keeps the focus in runs nothing: it would act on the panel's OS window.
func TestActionKeptInPanel(t *testing.T) {
	forgetLeft(t)
	defer func(d time.Duration) { leaveWait = d }(leaveWait)
	leaveWait = 0
	calls := fakeKitten(t, `[{"tabs": [{"windows": [{"id": 11}]}]}, {"is_focused": true, "tabs": [{"windows": [{"id": 20}]}]}]`, "")
	t.Setenv(term.FromEnv, "11")
	if err := Action("launch", "--type=tab"); err == nil || err.Error() != "kitty did not move its focus to window 11, so this panel would have taken the session" {
		t.Errorf("kept in the panel: %v", err)
	}
	if got, want := calls(), [][]string{{"@", "focus-window", "--match", "id:11"}, {"@", "ls"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// Leaving a panel focuses the window it was opened from and returns once kitty has focused that
// window's OS window, once per process; it gives up, saying so, when kitty keeps the focus in the panel.
func TestLeavePanel(t *testing.T) {
	forgetLeft(t)
	calls := fakeKitten(t, `[{"is_focused": true, "tabs": [{"windows": [{"id": 11}]}]}, {"tabs": [{"windows": [{"id": 20}]}]}]`, "")
	if err := LeavePanel(); err != nil || calls() != nil {
		t.Fatalf("outside a panel: %v, %q", err, calls())
	}
	t.Setenv(term.FromEnv, "11")
	for range 2 {
		if err := LeavePanel(); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := calls(), [][]string{{"@", "focus-window", "--match", "id:11"}, {"@", "ls"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}

	left.Store(false)
	defer func(d time.Duration) { leaveWait = d }(leaveWait)
	leaveWait = 0
	fakeKitten(t, `[{"tabs": [{"windows": [{"id": 11}]}]}, {"is_focused": true, "tabs": [{"windows": [{"id": 20}]}]}]`, "")
	if err := LeavePanel(); err == nil || err.Error() != "kitty did not move its focus to window 11, so this panel would have taken the session" {
		t.Errorf("kept in the panel: %v", err)
	}
}
