package spaces

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/git"
	"github.com/chancez/kspaces/internal/state"
)

// A space's .kspaces.toml is a repository's own file, often committed, so a clone, a pull or a branch
// checked out can bring one: it runs commands, so it is used only once trusted, for the content trusted.

// ConfigPath is where the space's file is: in its main worktree, which every linked one shares it from.
func (s Space) ConfigPath() string {
	return filepath.Join(s.Root, config.SpaceFileName)
}

// ConfigOf is the config as s sees it: its own when its file is in use, else global.
func (s Space) ConfigOf(global config.Config) config.Config {
	if s.Config != nil {
		return *s.Config
	}
	return global
}

// readConfig reads s's file, if it has one, into s: its config merged with global's when trusted and good,
// whether it is untrusted, or what is wrong with it.
func (s *Space) readConfig(global config.Config) {
	if s.Err != nil {
		return
	}
	path := s.ConfigPath()
	sf, err := readSpaceFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return
	case err != nil:
		s.ConfigErr = fmt.Errorf("%s: %w", config.Tilde(path), err)
		return
	case !Trusted(path, sf.data):
		s.Untrusted = true
		return
	case sf.err != nil:
		s.ConfigErr = fmt.Errorf("%s: %w", config.Tilde(path), sf.err)
		return
	}
	cfg, err := global.WithSpace(s.Name, sf.file)
	if err != nil {
		s.ConfigErr = fmt.Errorf("%s: %w", config.Tilde(path), err)
		return
	}
	s.Config = &cfg
}

// ReadSpace is the space at root, LoadSpace's, with its file read as cfg's, see Space.Config.
func ReadSpace(cfg config.Config, root string) Space {
	s := LoadSpace(cfg, root)
	s.readConfig(cfg)
	return s
}

// spaceFile is a space file as it was read: its content and what parsing it said.
type spaceFile struct {
	data []byte
	file config.SpaceFile
	err  error
}

// stamp is what a file's stat says of its content changing: a rewrite changes its size or its time, and
// a rename into its place, as an atomic write does, its inode too.
type stamp struct {
	size  int64
	mtime time.Time
	inode uint64
}

func stampOf(info fs.FileInfo) stamp {
	st := stamp{size: info.Size(), mtime: info.ModTime()}
	if sys, ok := info.Sys().(*syscall.Stat_t); ok {
		st.inode = sys.Ino
	}
	return st
}

// statCache keeps what was made of each file it has read, by path, so the server's loads every two seconds
// stat the space files and the trust file rather than reading and parsing them again.
type statCache[T any] struct {
	mu      sync.Mutex
	entries map[string]statEntry[T]
}

type statEntry[T any] struct {
	stamp stamp
	value T
}

// get is what read made of the file at path, again only when its stat says it changed. A missing file is
// fs.ErrNotExist, and not kept.
func (c *statCache[T]) get(path string, read func(data []byte) T) (T, error) {
	var zero T
	info, err := os.Stat(path)
	if err != nil {
		c.mu.Lock()
		delete(c.entries, path)
		c.mu.Unlock()
		return zero, err
	}
	st := stampOf(info)
	c.mu.Lock()
	e, ok := c.entries[path]
	c.mu.Unlock()
	if ok && e.stamp == st {
		return e.value, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return zero, err
	}
	v := read(data)
	c.mu.Lock()
	if c.entries == nil {
		c.entries = map[string]statEntry[T]{}
	}
	c.entries[path] = statEntry[T]{st, v}
	c.mu.Unlock()
	return v, nil
}

var spaceFiles statCache[spaceFile]

func readSpaceFile(path string) (spaceFile, error) {
	return spaceFiles.get(path, func(data []byte) spaceFile {
		f, err := config.ParseSpaceFile(string(data))
		return spaceFile{data: data, file: f, err: err}
	})
}

// loadTrust is the sha256 of the content trusted of each space file, by path.
func loadTrust() map[string]string {
	return state.Load().Trust
}

func contentSum(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Trusted says whether data is the content trusted for the space file at path.
func Trusted(path string, data []byte) bool {
	sum, ok := loadTrust()[path]
	return ok && sum == contentSum(data)
}

// Trust trusts data as the content of the space file at path, in place of any it trusted before.
func Trust(path string, data []byte) error {
	return editTrust(func(t map[string]string) { t[path] = contentSum(data) })
}

// Revoke forgets the space file at path, so it is untrusted whatever it has.
func Revoke(path string) error {
	return editTrust(func(t map[string]string) { delete(t, path) })
}

func editTrust(edit func(map[string]string)) error {
	return state.Update(func(s *state.State) {
		if s.Trust == nil {
			s.Trust = map[string]string{}
		}
		edit(s.Trust)
	})
}

// SpaceFile is a space's own file as its host has it, for another machine's trust and save layout forms:
// where it is, whether it is there, and what it has.
type SpaceFile struct {
	Path   string `json:"path"`
	Exists bool   `json:"exists,omitempty"`
	Data   []byte `json:"data,omitempty"`
}

// ReadSpaceFileOnHost is the file of the space at root here.
func ReadSpaceFileOnHost(cfg config.Config, root string) (SpaceFile, error) {
	space, err := Find(cfg, root)
	if err != nil {
		return SpaceFile{}, err
	}
	path := space.ConfigPath()
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return SpaceFile{Path: path}, nil
	}
	if err != nil {
		return SpaceFile{}, err
	}
	return SpaceFile{Path: path, Exists: true, Data: data}, nil
}

// SaveSpaceLayoutOnHost is SaveSpaceLayout to the file of the space at root here, for another machine's
// save layout form, with this host's config.
func SaveSpaceLayoutOnHost(cfg config.Config, root string, l config.Layout, replace, exclude bool) error {
	space, err := Find(cfg, root)
	if err != nil {
		return err
	}
	return SaveSpaceLayout(cfg, space, l, replace, exclude)
}

// TrustOnHost trusts data as the content of the file of the space at root here, for another machine that
// was shown it, or with revoke forgets the file.
func TrustOnHost(cfg config.Config, root string, data []byte, revoke bool) error {
	space, err := Find(cfg, root)
	if err != nil {
		return err
	}
	if revoke {
		return Revoke(space.ConfigPath())
	}
	return Trust(space.ConfigPath(), data)
}

// ErrUntrusted is why a layout is not saved to a space's file that is not trusted: what it has would be
// trusted with the layout, unseen.
var ErrUntrusted = errors.New("it is not trusted; trust it first, to see what it has")

// SaveSpaceLayout adds l to space's own file, or replaces the one the file has called the same when
// replace says to, see config.AddSpaceLayout, with global the config it merges with. A missing file is
// created, and with exclude added to the repository's info/exclude, so git leaves it out. An untrusted
// file is refused. What is written is trusted before it is in place, as kspaces wrote it.
func SaveSpaceLayout(global config.Config, space Space, l config.Layout, replace, exclude bool) error {
	path := space.ConfigPath()
	_, err := os.Stat(path)
	created := errors.Is(err, fs.ErrNotExist)
	err = config.EditFile(path, func(text string) (string, error) {
		if !created && !Trusted(path, []byte(text)) {
			return "", ErrUntrusted
		}
		out, err := config.AddSpaceLayout(text, global, space.Name, l, replace)
		if err != nil {
			return "", err
		}
		return out, Trust(path, []byte(out))
	})
	if err != nil || !created || !exclude {
		return err
	}
	return excludeFile(space.Root, "/"+config.SpaceFileName)
}

// excludeFile adds pattern to info/exclude of the repository at root, once, making the file if it is
// missing.
func excludeFile(root, pattern string) error {
	dir, err := git.CommonDir(root)
	if err != nil {
		return err
	}
	path := filepath.Join(dir, "info", "exclude")
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for line := range strings.Lines(string(data)) {
		if strings.TrimSpace(line) == pattern {
			return nil
		}
	}
	if len(data) > 0 && !strings.HasSuffix(string(data), "\n") {
		pattern = "\n" + pattern
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(pattern + "\n"); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}
