package rexkitty

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/chancez/kspaces/internal/kitty"
	"github.com/chancez/kspaces/internal/rex"
)

// A session file is what kitty's session saver writes, so a session kspaces keeps opens again: kspaces
// reads its launch lines, see spaces.opensWindows. Rex's has a rex line too, the session's tabs as Rex
// lays them out, with what each block runs, which restoring reads; its launch lines carry each block's
// user variables, in the same order, where kspaces renames a space in them.

// rexLine starts the line of a session file that holds its tabs.
const rexLine = "rex "

// savedSession is a session's tabs, as a session file keeps them.
type savedSession struct {
	Windows []savedWindow `json:"windows"`
	// Active is the index of the tab that was active.
	Active int `json:"active"`
}

type savedWindow struct {
	Label  string     `json:"label,omitempty"`
	Layout *savedNode `json:"layout"`
}

// savedNode is a block, or a split of two, as Rex's layouts have them.
type savedNode struct {
	Split *savedSplit `json:"split,omitempty"`
	Block *savedBlock `json:"block,omitempty"`
}

type savedSplit struct {
	Direction string     `json:"direction"`
	Ratio     float64    `json:"ratio"`
	Before    *savedNode `json:"before"`
	After     *savedNode `json:"after"`
}

// savedBlock is what a block runs: in its directory, the command it reported to start it again with (OSC
// 7577), when Rex trusts it, else that command typed for the user to run, else a shell.
type savedBlock struct {
	Cwd     string   `json:"cwd,omitempty"`
	Env     []string `json:"env,omitempty"`
	Command []string `json:"command,omitempty"`
	Input   string   `json:"input,omitempty"`
	Label   string   `json:"label,omitempty"`
	// Vars are its user variables, kept on its launch line rather than here.
	Vars map[string]string `json:"-"`
}

// resumeRecord is a program's report of how to start it again, OSC 7577.
type resumeRecord struct {
	Command []string `json:"command"`
	Cwd     string   `json:"cwd"`
	Chosen  bool     `json:"chosen"`
	Trusted bool     `json:"trusted"`
}

// saveSessions writes the files of the sessions named names in dir, as kitty's kspaces_save_sessions does.
func (t *Terminal) saveSessions(ctx context.Context, dir string, names []string) error {
	if dir == "" {
		return errors.New("rex: there is no sessions directory to save to")
	}
	l, err := t.list(ctx)
	if err != nil {
		return err
	}
	st, err := loadStore()
	if err != nil {
		return err
	}
	var errs []error
	for _, name := range names {
		id := l.session(name)
		if id == "" {
			continue
		}
		v, err := t.c.View(ctx, id)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		resume := func(block string) []resumeRecord {
			var res struct {
				Records []resumeRecord `json:"records"`
			}
			in := map[string]any{"session_id": id, "block_id": block, "method": "program_resume_records"}
			if t.c.Call(ctx, "block.method", in, &res) != nil {
				return nil
			}
			return res.Records
		}
		saved := savedOf(v, st, l, resume)
		errs = append(errs, writeSessionFile(filepath.Join(dir, name+".kitty-session"), saved))
	}
	return errors.Join(errs...)
}

// savedOf is the session v as its file keeps it: its tabs without the sidebar or anything floating, each
// block running what resume says it reported to start it again with.
func savedOf(v rex.View, st store, l listing, resume func(block string) []resumeRecord) savedSession {
	var out savedSession
	for _, w := range v.Windows {
		tiled := w.Tiled()
		if tiled == nil {
			continue
		}
		node := savedNodeOf(tiled.Layout, tiled.Blocks, st, l, resume)
		if node == nil {
			continue
		}
		if w.ID == v.ActiveWindowID {
			out.Active = len(out.Windows)
		}
		label := w.Label
		if defaultLabel(w) {
			label = ""
		}
		out.Windows = append(out.Windows, savedWindow{Label: label, Layout: node})
	}
	return out
}

func savedNodeOf(n *rex.Node, blocks []rex.Block, st store, l listing, resume func(string) []resumeRecord) *savedNode {
	switch {
	case n == nil:
		return nil
	case n.Split != nil:
		before := savedNodeOf(n.Split.Before, blocks, st, l, resume)
		after := savedNodeOf(n.Split.After, blocks, st, l, resume)
		switch {
		case before == nil:
			return after
		case after == nil:
			return before
		}
		return &savedNode{Split: &savedSplit{Direction: n.Split.Direction, Ratio: n.Split.Ratio, Before: before, After: after}}
	}
	var label string
	for _, b := range blocks {
		if b.ID == n.BlockID {
			label = b.Label
		}
	}
	if label == SidebarLabel {
		return nil
	}
	b := &savedBlock{Vars: map[string]string{}}
	if label != "shell" {
		b.Label = label
	}
	for k, v := range st.Vars[n.BlockID] {
		if k != kitty.KeepVar {
			b.Vars[k] = v
		}
	}
	b.Cwd, b.Env = st.Cwds[n.BlockID], st.Envs[n.BlockID]
	if osw := l.window(n.BlockID); osw != nil && osw.Cwd != "" {
		b.Cwd = osw.Cwd
	}
	for _, r := range resume(n.BlockID) {
		if !r.Chosen || len(r.Command) == 0 {
			continue
		}
		if r.Cwd != "" {
			b.Cwd = r.Cwd
		}
		if r.Trusted {
			b.Command = r.Command
		} else {
			b.Input = shellJoin(r.Command)
		}
	}
	if b.Command == nil && b.Input == "" {
		// A program kspaces launched, such as a layout's, starts again as it did.
		if c, ok := st.Cmdlines[n.BlockID]; ok {
			b.Command = c
		}
	}
	return &savedNode{Block: b}
}

// window is the kitty window of the block id in the listing, nil when it is not there.
func (l listing) window(id string) *kitty.Window {
	n := ID(id)
	for i := range l.data {
		for j := range l.data[i].Tabs {
			for k := range l.data[i].Tabs[j].Windows {
				if w := &l.data[i].Tabs[j].Windows[k]; w.ID == n {
					return w
				}
			}
		}
	}
	return nil
}

// writeSessionFile writes s to path, whole or not at all: the rex line, then a tab's new_tab line and a
// launch line for each of its blocks.
func writeSessionFile(path string, s savedSession) error {
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	var b strings.Builder
	b.WriteString("# Saved by kspaces on Rex: the rex line is what opens it again.\n")
	b.WriteString(rexLine + string(data) + "\n")
	for _, w := range s.Windows {
		b.WriteString("new_tab " + w.Label + "\n")
		for _, blk := range w.Layout.blocks() {
			line := []string{"launch"}
			for _, k := range slices.Sorted(maps.Keys(blk.Vars)) {
				line = append(line, kitty.Quote("--var="+k+"="+blk.Vars[k]))
			}
			if blk.Cwd != "" {
				line = append(line, kitty.Quote("--cwd="+blk.Cwd))
			}
			for _, a := range blk.Command {
				line = append(line, kitty.Quote(a))
			}
			b.WriteString(strings.Join(line, " ") + "\n")
		}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(b.String()), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// blocks are n's blocks in layout order, before before after.
func (n *savedNode) blocks() []*savedBlock {
	switch {
	case n == nil:
		return nil
	case n.Split != nil:
		return append(n.Split.Before.blocks(), n.Split.After.blocks()...)
	}
	return []*savedBlock{n.Block}
}

// readSessionFile reads a file writeSessionFile wrote, false for one with no rex line, such as kitty's
// own. Each block's variables are its launch line's.
func readSessionFile(path string) (savedSession, bool, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return savedSession{}, false, nil
	} else if err != nil {
		return savedSession{}, false, err
	}
	defer f.Close()
	var s savedSession
	found := false
	var launches [][]string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, rexLine):
			if err := json.Unmarshal([]byte(strings.TrimPrefix(line, rexLine)), &s); err != nil {
				return s, false, fmt.Errorf("%s: %w", path, err)
			}
			found = true
		case strings.HasPrefix(line, "launch "):
			words, err := splitWords(strings.TrimPrefix(line, "launch "))
			if err != nil {
				return s, false, fmt.Errorf("%s: %w", path, err)
			}
			launches = append(launches, words)
		}
	}
	if err := sc.Err(); err != nil {
		return s, false, err
	}
	i := 0
	for _, w := range s.Windows {
		for _, b := range w.Layout.blocks() {
			b.Vars = map[string]string{}
			if i < len(launches) {
				opts, _ := options(launches[i], "var", "cwd")
				for _, kv := range opts["var"] {
					k, v, _ := strings.Cut(kv, "=")
					b.Vars[k] = v
				}
			}
			i++
		}
	}
	return s, found, nil
}

// restore opens the session name again from s, its file, and is its ID.
func (t *Terminal) restore(ctx context.Context, name string, s savedSession) (string, error) {
	var windows []any
	for _, w := range s.Windows {
		win := map[string]any{"layout": w.Layout.layout()}
		if w.Label != "" {
			win["window_label"] = w.Label
		}
		windows = append(windows, win)
	}
	if len(windows) == 0 {
		return "", fmt.Errorf("rex: %s's file has no tabs", name)
	}
	var res struct {
		SessionID string `json:"session_id"`
		Windows   []struct {
			WindowID string   `json:"window_id"`
			BlockIDs []string `json:"block_ids"`
		} `json:"initial_windows"`
	}
	if err := t.c.Call(ctx, "session.create", map[string]any{"label": name, "initial_windows": windows}, &res); err != nil {
		return "", err
	}
	if s.Active >= 0 && s.Active < len(res.Windows) {
		if err := t.c.Call(ctx, "session.focus_window", map[string]any{"session_id": res.SessionID, "window_id": res.Windows[s.Active].WindowID}, nil); err != nil {
			return "", err
		}
	}
	order := s.Windows
	err := update(func(st *store) {
		st.Names[res.SessionID] = name
		for i, w := range order {
			if i >= len(res.Windows) {
				break
			}
			for j, b := range w.Layout.blocks() {
				if j >= len(res.Windows[i].BlockIDs) {
					break
				}
				id := res.Windows[i].BlockIDs[j]
				if len(b.Vars) > 0 {
					st.Vars[id] = b.Vars
				}
				if len(b.Command) > 0 {
					st.Cmdlines[id] = b.Command
				}
				if b.Cwd != "" {
					st.Cwds[id] = b.Cwd
				}
				if len(b.Env) > 0 {
					st.Envs[id] = b.Env
				}
			}
		}
	})
	return res.SessionID, err
}

// layout is n as a layout session.create makes: each block a terminal, in its directory, running its
// command or typing its input, with kspaces' variables in its environment.
func (n *savedNode) layout() map[string]any {
	if n.Split != nil {
		return map[string]any{"split": map[string]any{"direction": n.Split.Direction, "ratio": n.Split.Ratio, "before": n.Split.Before.layout(), "after": n.Split.After.layout()}}
	}
	b := n.Block
	spec := launchSpec{Cwd: b.Cwd, Env: b.Env, Argv: b.Command, Title: b.Label}
	block := spec.block()
	if b.Input != "" {
		block["options"].(map[string]any)["initial_input"] = b.Input
	}
	return map[string]any{"block": block}
}

// shellJoin is argv as a shell command line, each word quoted when it needs to be.
func shellJoin(argv []string) string {
	words := make([]string, len(argv))
	for i, a := range argv {
		if a != "" && !strings.ContainsAny(a, " \t\n'\"\\$`;&|<>()*?[]{}~#!") {
			words[i] = a
		} else {
			words[i] = "'" + strings.ReplaceAll(a, "'", `'\''`) + "'"
		}
	}
	return strings.Join(words, " ")
}

// unkeep drops the session name from the kept list in dir, as kitty's session saver does once a kept
// session has windows again.
func unkeep(dir, name string) error {
	path := filepath.Join(dir, ".kept-sessions")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	var keep []string
	for line := range strings.Lines(string(data)) {
		f := strings.Split(strings.TrimRight(line, "\n"), "\t")
		if len(f) >= 2 && f[1] == name {
			continue
		}
		keep = append(keep, line)
	}
	if len(keep) == 0 {
		return os.Remove(path)
	}
	return os.WriteFile(path, []byte(strings.Join(keep, "")), 0o600)
}

// options splits a launch line's arguments into its options, by name, each value in order, and
// the words after them. Options in values take the next word unless given as --name=value; bools take
// none. -- ends the options.
func options(args []string, values ...string) (map[string][]string, []string) {
	opts := map[string][]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return opts, args[i+1:]
		}
		if !strings.HasPrefix(a, "--") {
			return opts, args[i:]
		}
		name, value, eq := strings.Cut(strings.TrimPrefix(a, "--"), "=")
		switch {
		case eq:
		case contains(values, name) && i+1 < len(args):
			i++
			value = args[i]
		default:
			value = "true"
		}
		opts[name] = append(opts[name], value)
	}
	return opts, nil
}

func contains(list []string, s string) bool {
	for _, e := range list {
		if e == s {
			return true
		}
	}
	return false
}
