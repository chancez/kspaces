package spaces

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/owners"
	"github.com/chancez/kspaces/internal/rexkitty"
	"github.com/chancez/kspaces/internal/term"
)

// kspaces on kitty and on Rex share a host's spaces, and a session is either's at a time, see package
// owners: opening one claims it, and the other gives up what it can of it.

// thisTerminal is the terminal this process runs on, as package owners names it.
func thisTerminal() string {
	if kitty.Kitty() {
		return owners.Kitty
	}
	return owners.Rex
}

// ElsewhereError is a session kitty does not open: Rex has tabs of it that kitty cannot show.
type ElsewhereError struct{ Session string }

func (e *ElsewhereError) Error() string {
	return fmt.Sprintf("%s is open in Rex, in tabs kitty cannot show: open it there, or close them there first", e.Session)
}

// claim claims session for this terminal before it opens it. kitty refuses one Rex has tabs of its own of.
func claim(session string) error {
	o, err := owners.Load()
	if err != nil {
		return err
	}
	if kitty.Kitty() && o.InRex(session) {
		return &ElsewhereError{Session: session}
	}
	return owners.ClaimFor(session, thisTerminal())
}

// elsewhere are the sessions the other terminal has, for the sidebar to mark: on kitty, those Rex has tabs
// of. Rex cannot tell which kitty has open.
func elsewhere() map[string]bool {
	if !kitty.Kitty() {
		return nil
	}
	o, err := owners.Load()
	if err != nil {
		logs.Error("reading which terminal has which session", err)
		return nil
	}
	return elsewhereFor(o)
}

// elsewhereFor are the sessions Rex has tabs of in o, nil for none.
func elsewhereFor(o owners.Owners) map[string]bool {
	var out map[string]bool
	for name, h := range o.Rex {
		if !h.CM && !h.Rex {
			continue
		}
		if out == nil {
			out = map[string]bool{}
		}
		out[name] = true
	}
	return out
}

// releaseClaimed has kitty give up the sessions Rex claimed after it, and has: their windows close as a
// session closed with kspaces' close does, its file kept, so kitty opens them again from it, and the cm
// sessions they show left running, for Rex's cm tabs. A claim Rex no longer holds the session of is left,
// so windows kitty restores are not closed for a claim long gone. Only the sidebar of the OS window the
// session's windows are in does it, so several sidebars do it once.
func releaseClaimed(sh Shared, self term.ID) {
	if !kitty.Kitty() || sh.Config == nil {
		return
	}
	o, err := owners.Load()
	if err != nil {
		logs.Error("reading which terminal has which session", err)
		return
	}
	mine := sh.Windows.DisplayOf(self)
	for session, c := range o.Claims {
		held := o.Rex[session]
		if c.Terminal != owners.Rex || !held.CM && !held.Rex {
			continue
		}
		ids := sh.Windows.SessionPanes(session)
		if len(ids) == 0 || mine < 0 || sh.Windows.DisplayOf(ids[0]) != mine {
			continue
		}
		if !CanKeep(*sh.Config) {
			logs.Error("giving "+session+" to Rex", errors.New("keeping a session needs [kitty] save_sessions and a sessions directory, so its windows are left open"))
			continue
		}
		if err := keepSession(*sh.Config, session, KeepClosed, false, nil); err != nil {
			logs.Error("giving "+session+" to Rex", err)
		}
	}
}

// takeOver opens wt's session on Rex from kitty's, when kitty has it open or saved, in tabs of the cm
// sessions it shows, see rexkitty.TakeOver; false when there is nothing of kitty's to take.
func takeOver(cfg config.Config, wt Worktree) (bool, error) {
	if kitty.Kitty() || cfg.KittySessionsDir == "" || wt.Host != "" {
		return false, nil
	}
	return rexkitty.FromEnv().TakeOver(wt.Session, filepath.Join(cfg.KittySessionsDir, wt.Session+".kitty-session"))
}
