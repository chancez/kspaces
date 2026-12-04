package spaces

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"time"

	"github.com/chancez/kspaces/internal/state"
)

// Asking a provider for its capabilities runs another program, cm for cm's, and every form that closes a
// session asks before it draws. So what a provider answered is kept in the state directory, and asked
// again when its program changes or once capsTTL has passed. The poller asks afresh when it starts, see
// freshCapabilities, so a server restarted after an upgrade sees the new answer.

// capsTTL is how long a kept answer is used before the provider is asked again.
const capsTTL = time.Hour

// capsFile is the kept answer, in the state directory.
const capsFile = "provider-capabilities.json"

// keptCaps is what a provider answered, and which program, as found on PATH, answered it.
type keptCaps struct {
	Provider     []string  `json:"provider"`
	Path         string    `json:"path"`
	Size         int64     `json:"size"`
	ModTime      time.Time `json:"mtime"`
	At           time.Time `json:"at"`
	Capabilities []string  `json:"capabilities"`
}

// capsKey is provider's program as kept answers name it: the file it runs, its size and when it changed.
func capsKey(provider []string) (keptCaps, error) {
	path, err := exec.LookPath(provider[0])
	if err != nil {
		return keptCaps{}, err
	}
	if path, err = filepath.EvalSymlinks(path); err != nil {
		return keptCaps{}, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return keptCaps{}, err
	}
	return keptCaps{Provider: provider, Path: path, Size: info.Size(), ModTime: info.ModTime()}, nil
}

// cachedCapabilities are what provider answered last, if its program is the one that answered within
// capsTTL.
func cachedCapabilities(provider []string) (Capabilities, bool) {
	key, err := capsKey(provider)
	if err != nil {
		return nil, false
	}
	dir, err := state.Dir()
	if err != nil {
		return nil, false
	}
	data, err := os.ReadFile(filepath.Join(dir, capsFile))
	if err != nil {
		return nil, false
	}
	var k keptCaps
	if err := json.Unmarshal(data, &k); err != nil {
		return nil, false
	}
	if !slices.Equal(k.Provider, key.Provider) || k.Path != key.Path || k.Size != key.Size || !k.ModTime.Equal(key.ModTime) || time.Since(k.At) >= capsTTL {
		return nil, false
	}
	caps := Capabilities{}
	for _, c := range k.Capabilities {
		caps[c] = true
	}
	return caps, true
}

// keepCapabilities keeps caps as provider's answer at at, see cachedCapabilities.
func keepCapabilities(provider []string, caps []string, at time.Time) error {
	k, err := capsKey(provider)
	if err != nil {
		return err
	}
	k.At, k.Capabilities = at, caps
	data, err := json.Marshal(k)
	if err != nil {
		return err
	}
	dir, err := state.Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(dir, capsFile)
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}
