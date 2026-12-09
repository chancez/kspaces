package kitty

import (
	"fmt"
	"strings"

	"github.com/chancez/kspaces/internal/term"
)

// LaunchArgs is l as the words of a kitty launch action: the window it runs on, l.Via, where the window
// goes, its directory and session, its variables, --keep-focus, its tab's title, its environment, --hold,
// then its program, each word quoted for kitty to pass on as it is.
func LaunchArgs(l term.Launch) []string {
	var args []string
	if l.Anchor != 0 {
		args = append(args, fmt.Sprintf("--match=id:%d", l.Anchor))
	}
	via := l.Via
	if len(via) == 0 {
		via = []string{"launch"}
	}
	args = append(args, via...)
	next := fmt.Sprintf("--next-to=id:%d", l.Anchor)
	switch l.Place {
	case term.PlaceSplit:
		args = append(args, "--type=window", "--location="+locations[l.Side], next)
		if l.Size > 0 {
			args = append(args, fmt.Sprintf("--bias=%d", l.Size))
		}
	case term.PlaceOverlay:
		args = append(args, "--type=overlay", next)
	case term.PlaceWindow:
		args = append(args, "--type=os-window")
	default:
		args = append(args, "--type=tab")
	}
	if l.Cwd != "" {
		args = append(args, Quote("--cwd="+l.Cwd))
	}
	if l.Session != "" {
		args = append(args, "--add-to-session="+l.Session)
	}
	for _, v := range l.Vars {
		args = append(args, Quote("--var="+v))
	}
	if l.KeepFocus {
		args = append(args, "--keep-focus")
	}
	if l.TabTitle != "" {
		args = append(args, Quote("--tab-title="+l.TabTitle))
	}
	for _, e := range l.Env {
		// launch expands $VAR in --env values itself, after kitty has in the action's words.
		args = append(args, Quote("--env="+strings.ReplaceAll(e, "$", "$$")))
	}
	if l.Hold {
		args = append(args, "--hold")
	}
	for _, a := range l.Argv {
		args = append(args, Quote(a))
	}
	return args
}

// locations are the launch --location of each side: kitty's splits layout puts the new window after the
// one split, to the right for vsplit and below for hsplit.
var locations = map[term.Side]string{term.SideAuto: "split", term.SideRight: "vsplit", term.SideBelow: "hsplit", term.SideAfter: "after"}

// Launch runs l's launch action. kitty says nothing back to an action, nor need a kitten that stands in
// for launch, so the pane is 0: what needs it finds it, see spaces' liveKitty.
func (Term) Launch(l term.Launch) (term.ID, error) {
	return 0, Action(LaunchArgs(l)...)
}
