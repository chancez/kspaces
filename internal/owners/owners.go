// Package owners is which terminal has which session, when kspaces runs on kitty and Rex on one host at
// once: both share the host's spaces, and a session is either terminal's at a time. See
// docs/rex/port.md.
//
// Opening a session claims it for the terminal that opens it. The other one gives up what it has of it, if
// it can: kitty closes its windows, keeping the session's file and the cm sessions they show, and Rex
// closes its cm tabs, which show cm sessions too. Rex's own tabs, which run nothing kitty could show, Rex
// keeps, and kitty does not open a session Rex has any of.
package owners

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	"github.com/chancez/kspaces/internal/state"
)

// The terminals.
const (
	Kitty = "kitty"
	Rex   = "rex"
)

// Claim is that a terminal opened a session, and when.
type Claim struct {
	Terminal string    `json:"terminal"`
	At       time.Time `json:"at"`
}

// Held is what Rex has of a session: cm tabs, whose panes show cm sessions kitty can show again, and its
// own tabs, which it cannot.
type Held struct {
	CM  bool `json:"cm,omitempty"`
	Rex bool `json:"rex,omitempty"`
}

// Owners is the host's file of them.
type Owners struct {
	// Claims are the latest claim of each session, by name.
	Claims map[string]Claim `json:"claims,omitempty"`
	// Rex is what Rex has of each session it has open, by name, as its daemon last said.
	Rex map[string]Held `json:"rex,omitempty"`
}

// InRex reports whether Rex has a tab of session's that kitty cannot show.
func (o Owners) InRex(session string) bool { return o.Rex[session].Rex }

// ClaimedBy reports whether session's latest claim is the terminal's.
func (o Owners) ClaimedBy(session, terminal string) bool {
	return o.Claims[session].Terminal == terminal
}

func path() (string, error) {
	dir, err := state.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "owners.json"), nil
}

// Load reads the file, empty when there is none.
func Load() (Owners, error) {
	o := Owners{Claims: map[string]Claim{}, Rex: map[string]Held{}}
	p, err := path()
	if err != nil {
		return o, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return o, nil
	} else if err != nil {
		return o, err
	}
	if err := json.Unmarshal(data, &o); err != nil {
		return o, err
	}
	if o.Claims == nil {
		o.Claims = map[string]Claim{}
	}
	if o.Rex == nil {
		o.Rex = map[string]Held{}
	}
	return o, nil
}

// Update changes the file with f, holding a lock so no other process's change is lost.
func Update(f func(*Owners)) error {
	p, err := path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(p+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		return err
	}
	o, err := Load()
	if err != nil {
		return err
	}
	f(&o)
	data, err := json.Marshal(o)
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, p)
}

// ClaimFor claims session for terminal, now.
func ClaimFor(session, terminal string) error {
	return Update(func(o *Owners) { o.Claims[session] = Claim{Terminal: terminal, At: time.Now()} })
}

// PublishRex replaces what Rex has, as its daemon sees it.
func PublishRex(held map[string]Held) error {
	return Update(func(o *Owners) { o.Rex = held })
}
