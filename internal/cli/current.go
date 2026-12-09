package cli

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/spaces"
	"github.com/chancez/kspaces/internal/term"
)

// currentFields are what current prints, in order.
var currentFields = []string{"id", "space", "session", "host"}

func (a *app) currentCommand() *cobra.Command {
	var field string
	cmd := &cobra.Command{
		Use:   "current",
		Short: "Print the space of the window this runs in: its ID, name, kitty session and host",
		Long: `Print the space of the kitty window this runs in, a line each, NAME and value separated by a tab:
id, the space's ID, empty for one with none; space, its name; session, the window's kitty session; and
host, empty for this machine's, else the host of the copy the window is in.

--field prints one value alone, for a script: kspaces current --field id.

The window is kitty's, by KITTY_WINDOW_ID, so it is found in the session it is in now. Outside kitty,
KSPACES_SPACE_ID is the ID of the space a window kspaces opened was in when it opened.`,
		Args: cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if field != "" && !slices.Contains(currentFields, field) {
				return fmt.Errorf("--field is one of %s", strings.Join(currentFields, ", "))
			}
			values, err := currentSpace()
			if err != nil {
				return err
			}
			if field != "" {
				fmt.Fprintln(a.stdout, values[field])
				return nil
			}
			for _, f := range currentFields {
				fmt.Fprintf(a.stdout, "%s\t%s\n", f, values[f])
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&field, "field", "", "print only this one: "+strings.Join(currentFields, ", "))
	return cmd
}

// currentSpace is what current prints of the window it runs in, by field. Its ID is the one the spaces
// file holds for its session's space, else, for a copy, the one its window was given, see placeVars.
func currentSpace() (map[string]string, error) {
	id := term.This()
	if id == 0 {
		return nil, errors.New("not in a kitty window")
	}
	data, err := kitty.ListWindows()
	if err != nil {
		return nil, err
	}
	w, ok := kitty.FindWindow(data, id)
	switch {
	case !ok:
		return nil, fmt.Errorf("kitty has no window %d", id)
	case w.SessionName == "":
		return nil, fmt.Errorf("window %d is in no session", id)
	}
	host, session := spaces.SplitCopy(w.SessionName)
	space, _, _ := strings.Cut(session, "@")
	return map[string]string{
		"id":      cmp.Or(spaces.SpaceIDOf(w.SessionName), w.UserVars["kspaces_space_id"]),
		"space":   space,
		"session": w.SessionName,
		"host":    host,
	}, nil
}
