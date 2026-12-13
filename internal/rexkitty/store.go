package rexkitty

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"

	"github.com/chancez/kspaces/internal/state"
)

// store is what kitty keeps of its windows and Rex does not: each session's kspaces name, each block's
// user variables and the program it was started with. It is a file in kspaces' state directory, shared by
// every kspaces process on the host, see update.
type store struct {
	// Names are the kspaces session names of Rex sessions, by session ID.
	Names map[string]string `json:"names,omitempty"`
	// Vars are the user variables of blocks, by block ID.
	Vars map[string]map[string]string `json:"vars,omitempty"`
	// Cmdlines are the programs blocks were started with, by block ID, as kitty's cmdline.
	Cmdlines map[string][]string `json:"cmdlines,omitempty"`
	// Cwds and Envs are the directories and environments blocks were started with, by block ID, which a
	// session file keeps: Rex sees no further than login into a program it started.
	Cwds map[string]string   `json:"cwds,omitempty"`
	Envs map[string][]string `json:"envs,omitempty"`
	// CMTabs are the cm tabs, by window ID, see TakeOver, with when each was taken from kitty.
	CMTabs map[string]time.Time `json:"cm_tabs,omitempty"`
	// Cleared are the program status records kspaces was told to clear, by block ID, then record ID, with
	// when each was reported: only the program can clear what it reported in Rex, so kspaces leaves out a
	// record cleared until it is reported again, see Terminal.clearStatus.
	Cleared map[string]map[string]time.Time `json:"cleared,omitempty"`
	// Closed are the cm sessions whose panes closed on Rex, by name, with when: a session kitty saved opens
	// on Rex without them, see TakeOver, as kitty's would once kitty saved it again.
	Closed map[string]time.Time `json:"closed,omitempty"`
	// Hidden is the sidebar hidden everywhere, so the daemon docks none, see Toggle.
	Hidden bool `json:"hidden,omitempty"`
}

// focusTimes are when each block last had focus, in seconds, as kitty's last_focused_at, by block ID. The
// daemon writes them as Rex's events say, see Watch.
type focusTimes map[string]float64

func storeDir() (string, error) {
	dir, err := state.Dir()
	if err != nil {
		return "", err
	}
	dir = filepath.Join(dir, "rex")
	return dir, os.MkdirAll(dir, 0o700)
}

// readJSON reads the file name in the store's directory into v, leaving v as it is when there is none.
func readJSON(name string, v any) error {
	dir, err := storeDir()
	if err != nil {
		return err
	}
	data, err := os.ReadFile(filepath.Join(dir, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

// writeJSON writes v to the file name in the store's directory, whole or not at all.
func writeJSON(name string, v any) error {
	dir, err := storeDir()
	if err != nil {
		return err
	}
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, name+".*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name))
}

func loadStore() (store, error) {
	var s store
	err := readJSON("store.json", &s)
	return s, err
}

// lockFile takes the lock file name in the store's directory, and is what lets go of it.
func lockFile(name string) (func(), error) {
	dir, err := storeDir()
	if err != nil {
		return nil, err
	}
	lock, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		lock.Close()
		return nil, err
	}
	return func() { lock.Close() }, nil
}

// update changes the store with f, holding a lock so no other process's change is lost.
func update(f func(*store)) error {
	unlock, err := lockFile("store.lock")
	if err != nil {
		return err
	}
	defer unlock()
	s, err := loadStore()
	if err != nil {
		return err
	}
	if s.Names == nil {
		s.Names = map[string]string{}
	}
	if s.Vars == nil {
		s.Vars = map[string]map[string]string{}
	}
	if s.Cmdlines == nil {
		s.Cmdlines = map[string][]string{}
	}
	if s.Cwds == nil {
		s.Cwds = map[string]string{}
	}
	if s.Envs == nil {
		s.Envs = map[string][]string{}
	}
	if s.CMTabs == nil {
		s.CMTabs = map[string]time.Time{}
	}
	if s.Cleared == nil {
		s.Cleared = map[string]map[string]time.Time{}
	}
	if s.Closed == nil {
		s.Closed = map[string]time.Time{}
	}
	f(&s)
	return writeJSON("store.json", s)
}

func loadFocus() (focusTimes, error) {
	t := focusTimes{}
	err := readJSON("focus.json", &t)
	return t, err
}

// updateFocus changes the focus times with f, holding a lock, as update does the store.
func updateFocus(f func(focusTimes)) error {
	unlock, err := lockFile("focus.lock")
	if err != nil {
		return err
	}
	defer unlock()
	t, err := loadFocus()
	if err != nil {
		return err
	}
	f(t)
	return writeJSON("focus.json", t)
}

// Touch records that the block has focus now. Rex says nothing when the app switches sessions, so what
// shows the block, such as an init.lua action run for it, says so instead.
func Touch(block string) error {
	if block == "" {
		return nil
	}
	return updateFocus(func(t focusTimes) { t[block] = now() })
}

// now is the time as kitty's last_focused_at has it, in seconds.
func now() float64 { return float64(time.Now().UnixNano()) / 1e9 }

// SessionNames are the kspaces names of this machine's Rex sessions, by session ID: a session keeps its
// name when its label changes, as `rex session rename` changes it.
func SessionNames() (map[string]string, error) {
	st, err := loadStore()
	return st.Names, err
}
