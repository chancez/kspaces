package spaces

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
)

// RenameSpace renames host's ad hoc space old, "" for this machine's, to new: its host renames it, moves
// the provider's sessions in it and the layout it keeps of it, see SpaceEdit, and its kitty session's
// saved file here follows, the space in it renamed, as does what the session saver kept of it. A space
// with windows open here is refused: kitty cannot rename a session.
func RenameSpace(cfg config.Config, host, old, new string) error {
	if new == old {
		return nil
	}
	session, renamed := copyOf(host, old), copyOf(host, new)
	st, err := kitty.LoadState(kitty.FocusedWindow)
	if err != nil {
		return err
	}
	if st.Windows[session] > 0 {
		return fmt.Errorf("close %s first: kitty cannot rename a session with windows open", session)
	}
	if err := EditOn(cfg, host, SpaceEdit{Op: EditRename, Key: old, Name: new}); err != nil {
		return err
	}
	return renameSavedSession(cfg.SessionsDir, session, renamed, old, new)
}

// EditSpace changes host's ad hoc space name, "" for this machine's, that starts in dir: to newDir when it
// differs, which its host checks, then to the name to when it differs, see RenameSpace.
func EditSpace(cfg config.Config, host, name, to, dir, newDir string) error {
	if newDir != dir {
		if err := EditOn(cfg, host, SpaceEdit{Op: EditSetDir, Key: name, Dir: newDir}); err != nil {
			return err
		}
	}
	if to != name {
		return RenameSpace(cfg, host, name, to)
	}
	return nil
}

// AskEditSpace opens the form that changes the ad hoc space whose kitty session is session, another
// host's copy's too, in a popup as NewWorktree's.
func AskEditSpace(cfg config.Config, st kitty.State, session string) error {
	return launchForm(cfg, st, formPanel, "edit-space", session)
}

// renameSavedSession moves the saved file of the kitty session from to to, in dir, each window's space
// in it, kspaces_space, renamed from old to new, so a window it opens is filed under the new name, and
// the kept list's line of it along.
func renameSavedSession(dir, from, to, old, new string) error {
	if dir == "" {
		return nil
	}
	cfg := config.Config{SessionsDir: dir}
	data, err := os.ReadFile(SessionFile(cfg, from))
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return err
	default:
		text := strings.ReplaceAll(string(data), "--var=kspaces_space="+old+" ", "--var=kspaces_space="+new+" ")
		text = strings.ReplaceAll(text, "--var=kspaces_space="+old+"\n", "--var=kspaces_space="+new+"\n")
		if err := os.WriteFile(SessionFile(cfg, to), []byte(text), 0o644); err != nil {
			return err
		}
		if err := os.Remove(SessionFile(cfg, from)); err != nil {
			return err
		}
	}
	kept := LoadKept(dir)
	if k, ok := kept[from]; ok {
		delete(kept, from)
		kept[to] = k
		return saveKept(dir, kept)
	}
	return nil
}
