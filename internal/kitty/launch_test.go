package kitty

import (
	"reflect"
	"testing"

	"github.com/chancez/kspaces/internal/term"
)

// A launch is kitty's launch action's words: where, what in it, quoted for kitty to pass each on as it is.
func TestLaunchArgs(t *testing.T) {
	tests := []struct {
		name string
		l    term.Launch
		want []string
	}{
		{"a tab", term.Launch{Session: "gr@a dir", Cwd: "/src/my repo", Vars: []string{"kspaces_space=gr", "kspaces_worktree=a dir"}},
			[]string{"launch", "--type=tab", "'--cwd=/src/my repo'", "--add-to-session=gr@a dir", "--var=kspaces_space=gr", "'--var=kspaces_worktree=a dir'"}},
		{"beside a pane, through a launcher", term.Launch{Place: term.PlaceSplit, Anchor: "7", Side: term.SideBelow, Size: 30, Via: []string{"kitten", "launcher"}, KeepFocus: true, TabTitle: "ignored by kitty for a split"},
			[]string{"--match=id:7", "kitten", "launcher", "--type=window", "--location=hsplit", "--next-to=id:7", "--bias=30", "--keep-focus", "'--tab-title=ignored by kitty for a split'"}},
		{"a split of kitty's choosing", term.Launch{Place: term.PlaceSplit, Anchor: "7"},
			[]string{"--match=id:7", "launch", "--type=window", "--location=split", "--next-to=id:7"}},
		{"after a pane", term.Launch{Place: term.PlaceSplit, Anchor: "7", Side: term.SideAfter},
			[]string{"--match=id:7", "launch", "--type=window", "--location=after", "--next-to=id:7"}},
		// launch expands $VAR in --env's values, and kitty in the action's words, so a $ is doubled twice.
		{"a command held", term.Launch{Place: term.PlaceOverlay, Anchor: "7", Env: []string{"PRICE=$5"}, Hold: true, Argv: []string{"sh", "-c", "echo it's $HOME"}},
			[]string{"--match=id:7", "launch", "--type=overlay", "--next-to=id:7", "--env=PRICE=$$$$5", "--hold", "sh", "-c", `'echo it'\''s $$HOME'`}},
		{"a window", term.Launch{Place: term.PlaceWindow}, []string{"launch", "--type=os-window"}},
	}
	for _, tt := range tests {
		if got := LaunchArgs(tt.l); !reflect.DeepEqual(got, tt.want) {
			t.Errorf("%s: LaunchArgs = %q\nwant %q", tt.name, got, tt.want)
		}
	}
}
