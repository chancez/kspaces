package rexkitty

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/chancez/kspaces/internal/kitty"
)

// kittyFile is a kitty session file as kitty's session saver writes one: a tab of a split, the window on
// the right focused, and a tab of one window kspaces' launch wrapper left out of cm.
const kittyFile = `
new_tab
layout splits
enabled_layouts splits,stack
set_layout_state {"pairs": {"horizontal": false, "bias": 0.3, "one": 263, "two": {"one": 264, "two": 267}}, "opts": {}, "class": "Splits", "all_windows": {"active_group_idx": 1, "window_groups": [{"id": 263, "window_ids": [263]}, {"id": 264, "window_ids": [264]}, {"id": 267, "window_ids": [267]}]}}
cd /src/gr

launch 'kitty-unserialize-data={"id": 263, "cmd_at_shell_startup": "make test"}' --env=KSPACES_SPACE_ID=qz --var=kspaces_space=gr --var=cm_session=kitty.2670
launch 'kitty-unserialize-data={"id": 264}' --var=cm_session=kitty.2671
launch 'kitty-unserialize-data={"id": 267}' '--cwd=/src/gr/docs dir' --var=cm_session=kitty.2674
focus

new_tab logs
cd /src/gr
launch --var=no_cm=1

focus_tab 1
`

func TestReadKittySession(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gr.kitty-session")
	if err := os.WriteFile(path, []byte(kittyFile), 0o600); err != nil {
		t.Fatal(err)
	}
	tabs, focus, err := readKittySession(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []kittyTab{
		{
			Cwd: "/src/gr",
			Windows: []kittyWindow{
				{ID: 263, Vars: map[string]string{"kspaces_space": "gr", "cm_session": "kitty.2670"}, Env: []string{"KSPACES_SPACE_ID=qz"}},
				{ID: 264, Vars: map[string]string{"cm_session": "kitty.2671"}},
				{ID: 267, Vars: map[string]string{"cm_session": "kitty.2674"}, Cwd: "/src/gr/docs dir"},
			},
			Pairs:   map[string]any{"horizontal": false, "bias": 0.3, "one": 263.0, "two": map[string]any{"one": 264.0, "two": 267.0}},
			Groups:  map[int][]int{263: {263}, 264: {264}, 267: {267}},
			Focused: 2,
		},
		{Title: "logs", Cwd: "/src/gr", Windows: []kittyWindow{{ID: -1, Vars: map[string]string{"no_cm": "1"}}}, Groups: map[int][]int{}},
	}
	if !reflect.DeepEqual(tabs, want) || focus != 1 {
		t.Errorf("readKittySession = %+v, %d\nwant %+v, 1", tabs, focus, want)
	}
	if tabs, _, err := readKittySession(filepath.Join(t.TempDir(), "none")); tabs != nil || err != nil {
		t.Errorf("a missing file read as %v, %v", tabs, err)
	}
}

func TestTabLayout(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gr.kitty-session")
	if err := os.WriteFile(path, []byte(kittyFile), 0o600); err != nil {
		t.Fatal(err)
	}
	tabs, _, err := readKittySession(path)
	if err != nil {
		t.Fatal(err)
	}
	var order []int
	block := func(i int) map[string]any {
		order = append(order, i)
		return map[string]any{"i": i}
	}
	got := tabLayout(tabs[0], block)
	// kitty's horizontal false is one above the other; its nested pair leaves out horizontal, side by side.
	want := map[string]any{"split": map[string]any{"direction": "vertical", "ratio": 0.3,
		"before": map[string]any{"block": map[string]any{"i": 0}},
		"after": map[string]any{"split": map[string]any{"direction": "horizontal", "ratio": 0.5,
			"before": map[string]any{"block": map[string]any{"i": 1}},
			"after":  map[string]any{"block": map[string]any{"i": 2}},
		}},
	}}
	if !reflect.DeepEqual(got, want) || !reflect.DeepEqual(order, []int{0, 1, 2}) {
		t.Errorf("tabLayout = %+v, order %v\nwant %+v", got, order, want)
	}
	// A tab not in splits has its windows side by side, in order.
	order = nil
	two := kittyTab{Windows: []kittyWindow{{ID: -1}, {ID: -1}}}
	got = tabLayout(two, block)
	want = map[string]any{"split": map[string]any{"direction": "horizontal", "ratio": 0.5,
		"before": map[string]any{"block": map[string]any{"i": 0}}, "after": map[string]any{"block": map[string]any{"i": 1}}}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tabLayout of two = %+v, want %+v", got, want)
	}
}

func TestCMBlock(t *testing.T) {
	got := cmBlock("kitty.2670", "gr", "dev", "/src/gr/dev", "make test")
	want := map[string]any{"flavor": shellFlavor, "label": "make test", "options": map[string]any{
		"command": []string{"cm-attach", "--space", "gr", "--worktree", "dev", "--dir", "/src/gr/dev", "--shell", "kitty.2670"},
		"cwd":     "/src/gr/dev",
	}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("cmBlock = %+v, want %+v", got, want)
	}
	if got := cmBlock("rex.1", "", "", "", ""); !reflect.DeepEqual(got, map[string]any{"flavor": shellFlavor, "label": "rex.1", "options": map[string]any{"command": []string{"cm-attach", "--shell", "rex.1"}}}) {
		t.Errorf("cmBlock with nothing else = %+v", got)
	}
	if got := newCMName("block:01a25bd1-8233-754b-8d97-31a5a6bd9ec2"); got != "rex.31a5a6bd9ec2" {
		t.Errorf("newCMName = %q", got)
	}
}

// kitty quotes a word with a newline or a quote in it as $'...', as a layout pane's prompt input.
func TestReadKittySessionANSIQuotes(t *testing.T) {
	file := "new_tab\ncd /src/gr\n" +
		`launch 'kitty-unserialize-data={"id": 242}' --env=KSPACES_PR= $'--env=KSPACES_INPUT_PROMPT=Goal: the ` + "`" + `oidc` + "`" + ` provider\'s\nsecond line\ttab \\ \x41 \101' --var=cm_session=kitty.2695 $$HOME` + "\n"
	path := filepath.Join(t.TempDir(), "gr.kitty-session")
	if err := os.WriteFile(path, []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	tabs, _, err := readKittySession(path)
	if err != nil {
		t.Fatal(err)
	}
	want := []kittyTab{{
		Cwd: "/src/gr",
		Windows: []kittyWindow{{
			ID:   242,
			Vars: map[string]string{"cm_session": "kitty.2695"},
			Env:  []string{"KSPACES_PR=", "KSPACES_INPUT_PROMPT=Goal: the `oidc` provider's\nsecond line\ttab \\ A A"},
		}},
		Groups: map[int][]int{},
	}}
	if !reflect.DeepEqual(tabs, want) {
		t.Errorf("readKittySession = %#v\nwant %#v", tabs, want)
	}
}

func TestShellWords(t *testing.T) {
	got, err := shellWords(`a $'b\nc' $'it\'s' 'x$$y' "q\"r" s\ t $'\q'`)
	want := []string{"a", "b\nc", "it's", "x$$y", `q"r`, "s t", `\q`}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("shellWords = %q, %v; want %q", got, err, want)
	}
	if _, err := shellWords(`$'open`); err == nil {
		t.Error("an unterminated $' did not fail")
	}
}

// A cm pane closed on Rex since kitty saved its session stays closed: its window goes, and a tab left with
// none goes too; one closed before kitty saved the file again is back.
func TestWithoutClosed(t *testing.T) {
	saved := time.Unix(100, 0)
	win := func(cm string) kittyWindow { return kittyWindow{ID: -1, Vars: map[string]string{sessionVar: cm}} }
	tabs := []kittyTab{
		{Title: "one", Windows: []kittyWindow{win("a"), win("b")}},
		{Title: "two", Windows: []kittyWindow{win("c")}},
		{Title: "three", Windows: []kittyWindow{win("d")}},
	}
	closed := map[string]time.Time{"a": time.Unix(200, 0), "c": time.Unix(200, 0), "d": time.Unix(50, 0)}
	tabs2, focus := withoutClosed(tabs, 2, closed, saved)
	want := []kittyTab{
		{Title: "one", Windows: []kittyWindow{win("b")}},
		{Title: "three", Windows: []kittyWindow{win("d")}},
	}
	if !reflect.DeepEqual(tabs2, want) || focus != 1 {
		t.Errorf("got %+v focus %d\nwant %+v focus 1", tabs2, focus, want)
	}
	// The focused tab gone, the first is.
	if _, focus := withoutClosed(tabs, 1, closed, saved); focus != 0 {
		t.Errorf("focus %d, want 0", focus)
	}
	if !reflect.DeepEqual(tabs[0].Windows, []kittyWindow{win("a"), win("b")}) {
		t.Errorf("tabs changed: %+v", tabs)
	}
}

// A closed block's cm session is recorded closed, unless kspaces kept it, or it showed none.
func TestClosedCM(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	if err := update(func(st *store) {
		st.Vars["b1"] = map[string]string{sessionVar: "kitty.1"}
		st.Vars["b2"] = map[string]string{sessionVar: "kitty.2", kitty.KeepVar: "closed"}
		st.Vars["b3"] = map[string]string{"kspaces": "1"}
	}); err != nil {
		t.Fatal(err)
	}
	now := time.Unix(100, 0)
	for _, b := range []string{"b1", "b2", "b3", "gone"} {
		if err := closedCM(b, now); err != nil {
			t.Fatal(err)
		}
	}
	st, err := loadStore()
	if err != nil {
		t.Fatal(err)
	}
	if want := map[string]time.Time{"kitty.1": now}; !reflect.DeepEqual(st.Closed, want) {
		t.Errorf("closed %v, want %v", st.Closed, want)
	}
}

// A kitty session is taken over only for a cm session still running or shelved: one whose shell exited
// opens the session afresh.
func TestShowsLive(t *testing.T) {
	tabs := []kittyTab{{Windows: []kittyWindow{{Vars: map[string]string{sessionVar: "a"}}, {Vars: map[string]string{sessionVar: "b"}}}}}
	var got []bool
	for _, states := range [][2]string{{"exited", "dead"}, {"exited", "running"}, {"shelved", ""}, {"", ""}} {
		live := map[string]cmSession{}
		for i, st := range states {
			if st != "" {
				live[string(rune('a'+i))] = cmSession{State: st}
			}
		}
		got = append(got, showsLive(tabs, live))
	}
	if want := []bool{false, true, true, false}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
