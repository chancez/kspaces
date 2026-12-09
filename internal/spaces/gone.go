package spaces

import (
	"errors"
	"io/fs"
	"os"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/logs"
	"github.com/chancez/kspaces/internal/term"
)

// A space renamed or removed on its host is so for every machine showing it, the host too: each kitty's
// sidebars follow what each host says went, see SpaceGone, at each poll. A removed space's kitty session
// here closes, its windows marked kept, as its host has ended what ran in them, and its saved file goes. A
// renamed one's windows move to the new name's session, as kitty's set-session does; a kitty without it
// closes them, leaving what runs in them running, and the space opens again under its new name from the
// layout its host keeps of it. Its saved file follows the name.

// goneKitty is what following a space gone does in kitty.
type goneKitty interface {
	// Windows is how many windows the kitty session has.
	Windows(session string) int
	// Move moves the kitty session's windows to the session to, false when kitty cannot.
	Move(session, to, space string) bool
	// Close closes the kitty session's windows, marked kept.
	Close(session string) error
}

// followGone has each kitty session here of a space a host says went follow it, see SpaceGone: this
// machine's own and every other host's that loaded. A name a host lists a space of again is left alone.
func followGone(sh Shared, k goneKitty) {
	if sh.Config == nil {
		return
	}
	cfg := *sh.Config
	follow := func(host string, gone []SpaceGone, listed func(string) bool) {
		for _, g := range gone {
			if listed(g.Name) {
				continue
			}
			for _, s := range goneSessions(g) {
				session := copyOf(host, s.from)
				if err := followOne(cfg, k, session, host, g, s.to); err != nil {
					logs.Error("following "+session+" gone", err)
				}
			}
		}
	}
	follow("", sh.Gone, func(name string) bool {
		return namedIn(sh.AdHoc, name)
	})
	for host, rh := range sh.Remotes {
		if hd := rh.Data; hd != nil {
			follow(host, hd.Gone, func(name string) bool { return namedIn(hd.AdHoc, name) })
		}
	}
}

// goneSession is a session of a space gone, from, and what it is renamed to, empty when removed.
type goneSession struct{ from, to string }

// goneSessions are the sessions of the space g says went: its main one, then a repository's linked
// worktrees'.
func goneSessions(g SpaceGone) []goneSession {
	out := []goneSession{{g.Name, g.To}}
	for _, dir := range g.Linked {
		s := goneSession{from: g.Name + "@" + dir}
		if g.To != "" {
			s.to = g.To + "@" + dir
		}
		out = append(out, s)
	}
	return out
}

// namedIn says whether kept has a space called name.
func namedIn(kept []KeptSpace, name string) bool {
	for _, a := range kept {
		if a.Name == name {
			return true
		}
	}
	return false
}

// followOne has the kitty session here of host's space g says went follow it, to the session to of the
// space renamed, empty when removed: its windows, then its saved file.
func followOne(cfg config.Config, k goneKitty, session, host string, g SpaceGone, to string) error {
	renamed := ""
	if to != "" {
		renamed = copyOf(host, to)
	}
	if k.Windows(session) > 0 {
		if renamed == "" || !k.Move(session, renamed, g.To) {
			if err := k.Close(session); err != nil {
				return err
			}
		}
	}
	if cfg.SessionsDir == "" {
		return nil
	}
	if _, err := os.Stat(SessionFile(cfg, session)); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if renamed == "" {
		return endFile(cfg, session)
	}
	return renameSavedSession(cfg.SessionsDir, session, renamed, g.Name, g.To)
}

// liveGone is kitty itself, its windows as the poll listed them.
type liveGone struct{ windows []kitty.OSWindow }

func (k liveGone) Windows(session string) int { return len(windowsOf(k.windows, session)) }

func (liveGone) Move(session, to, space string) bool {
	if err := term.Current().MoveSession(session, to); err != nil {
		return false
	}
	// What a launch wrapper reads, for the windows' new tabs and splits.
	_ = term.Current().MarkSession(to, "kspaces_space", space)
	return true
}

func (liveGone) Close(session string) error {
	if err := term.Current().MarkSession(session, kitty.KeepVar, string(KeepClosed)); err != nil {
		return err
	}
	return term.Current().CloseSession(session)
}
