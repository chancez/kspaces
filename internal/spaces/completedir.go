package spaces

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// dirsShown is how many directories CompleteDir gives at most.
const dirsShown = 20

// CompleteDir are the directories on this machine that prefix, as typed, ~/ for the home directory, can be
// completed to, each as typed and ending in /, in name order, at most dirsShown: those in prefix's
// directory whose names start with what follows its last /. Hidden ones only when that starts with a dot.
func CompleteDir(prefix string) []string {
	dir, base := filepath.Split(prefix)
	if dir == "" {
		return nil
	}
	entries, err := os.ReadDir(expandHome(dir))
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, base) || strings.HasPrefix(name, ".") && !strings.HasPrefix(base, ".") {
			continue
		}
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			if info, err := os.Stat(filepath.Join(expandHome(dir), name)); err == nil {
				isDir = info.IsDir()
			}
		}
		if isDir {
			out = append(out, dir+name+"/")
		}
	}
	slices.Sort(out)
	if len(out) > dirsShown {
		out = out[:dirsShown]
	}
	return out
}

// commonPrefix is what every one of s starts with.
func commonPrefix(s []string) string {
	if len(s) == 0 {
		return ""
	}
	p := s[0]
	for _, x := range s[1:] {
		for !strings.HasPrefix(x, p) {
			p = p[:len(p)-1]
		}
	}
	return p
}

// CompletedDir is what prefix completes to among dirs, CompleteDir's: as far as they all agree.
func CompletedDir(prefix string, dirs []string) string {
	if p := commonPrefix(dirs); len(p) > len(prefix) {
		return p
	}
	return prefix
}
