package spaces

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/state"
)

// withFiles is vars with the path of a file holding each value cmd has as {NAME@file}, by
// config.FileVar's name, see inputFile.
func withFiles(cmd config.Command, vars map[string]string) (map[string]string, error) {
	names := cmd.Files()
	if len(names) == 0 {
		return vars, nil
	}
	out := make(map[string]string, len(vars)+len(names))
	for k, v := range vars {
		out[k] = v
	}
	for _, name := range names {
		path, err := inputFile(vars[name])
		if err != nil {
			return nil, fmt.Errorf("writing %s to a file: %w", name, err)
		}
		out[config.FileVar(name)] = path
	}
	return out, nil
}

// inputFile is the path of a file holding value, in the state directory's inputs, named by its hash: the
// same value is the same file, which a session restored later finds again, so it is never removed.
func inputFile(value string) (string, error) {
	dir, err := state.Dir()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(value))
	path := filepath.Join(dir, "inputs", hex.EncodeToString(sum[:])+".txt")
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.WriteFile(tmp, []byte(value), 0o600); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return path, nil
}
