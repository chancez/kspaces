package spaces

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// A host's server keeps the layouts of its copies, see docs/server.md: it is the only writer of each, so
// whichever machine shows a copy saves its changes there, at the revision it last had.

// CopyLayout is a copy's layout as its host keeps it: by Key, the copy's kitty session as the host names
// it, at Revision, 0 for none, with Layout, nil for none.
type CopyLayout struct {
	Key      string        `json:"key"`
	Revision int64         `json:"revision"`
	Layout   *SharedLayout `json:"layout,omitempty"`
}

// ErrLayoutConflict is a save at a revision the layout is no longer at: another machine saved since.
var ErrLayoutConflict = errors.New("the layout was saved by another machine since")

// layoutStore is the layouts a host keeps, in a file, "" for none, as in tests.
type layoutStore struct {
	mu      sync.Mutex
	path    string
	layouts map[string]CopyLayout
	// stamp is the file's when it was read, see stamp.
	stamp stamp
}

// read is the store's file, read the first time and whenever it changed since.
func (s *layoutStore) read() {
	if s.path == "" {
		if s.layouts == nil {
			s.layouts = map[string]CopyLayout{}
		}
		return
	}
	now := fileStamp(s.path)
	if s.layouts != nil && now == s.stamp {
		return
	}
	s.layouts, s.stamp = map[string]CopyLayout{}, now
	if b, err := os.ReadFile(s.path); err == nil {
		_ = json.Unmarshal(b, &s.layouts)
	}
}

// locked runs f under the file's lock, the layouts read afresh, see storefile.go.
func (s *layoutStore) locked(f func() error) error {
	if s.path != "" {
		unlock, err := lockFile(s.path)
		if err != nil {
			return err
		}
		defer unlock()
	}
	s.read()
	err := f()
	if s.path != "" {
		s.stamp = fileStamp(s.path)
	}
	return err
}

// changed are the layouts of known the store has at another revision than known gives: one saved since,
// or one there is none of, at revision 0.
func (s *layoutStore) changed(known []CopyLayout) []CopyLayout {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.read()
	var out []CopyLayout
	for _, k := range known {
		have := s.layouts[k.Key]
		have.Key = k.Key
		if have.Revision != k.Revision {
			out = append(out, have)
		}
	}
	return out
}

// KeptTab is a tab of a layout a host keeps of a copy, see KeptLayouts: its title, when set, and the
// sessions its panes show, as the host names them, in their order.
type KeptTab struct {
	Title    string   `json:"title,omitempty"`
	Sessions []string `json:"sessions,omitempty"`
}

// tabs are the store's layouts' tabs, by key, see KeptTab: what another machine shows of a copy it has no
// windows of.
func (s *layoutStore) tabs() map[string][]KeptTab {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.read()
	var out map[string][]KeptTab
	for key, c := range s.layouts {
		if c.Layout == nil || len(c.Layout.Tabs) == 0 {
			continue
		}
		var tabs []KeptTab
		for _, t := range c.Layout.Tabs {
			k := KeptTab{Title: t.Title}
			for _, p := range t.Panes {
				if id := c.Layout.session(p); id != "" {
					k.Sessions = append(k.Sessions, id)
				}
			}
			tabs = append(tabs, k)
		}
		if out == nil {
			out = map[string][]KeptTab{}
		}
		out[key] = tabs
	}
	return out
}

// save makes l the layout of key, if it is still at revision, and is its new revision. ErrLayoutConflict
// when it is not.
func (s *layoutStore) save(key string, revision int64, l SharedLayout) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var rev int64
	err := s.locked(func() error {
		have := s.layouts[key]
		if have.Revision != revision {
			return ErrLayoutConflict
		}
		next := CopyLayout{Key: key, Revision: have.Revision + 1, Layout: &l}
		s.layouts[key] = next
		if err := s.write(); err != nil {
			s.layouts[key] = have
			return err
		}
		rev = next.Revision
		return nil
	})
	return rev, err
}

// rename moves the layout of old to new, as a space renamed takes its layout along, at the first
// revision, so a machine that knew new's has it afresh.
func (s *layoutStore) rename(old, new string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.locked(func() error {
		have, ok := s.layouts[old]
		if !ok {
			return nil
		}
		delete(s.layouts, old)
		s.layouts[new] = CopyLayout{Key: new, Revision: s.layouts[new].Revision + 1, Layout: have.Layout}
		return s.write()
	})
}

// write replaces the file with the layouts, by a rename.
func (s *layoutStore) write() error {
	if s.path == "" {
		return nil
	}
	b, err := json.Marshal(s.layouts)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", s.path, os.Getpid())
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, s.path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
