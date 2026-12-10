package rexkitty

import (
	"bufio"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// A session kitty has, open or saved, opens on Rex in cm tabs: a tab of kitty's is one of Rex's, its panes
// laid out as kitty's splits were, each attached to the cm session its window showed. kitty's windows run
// in cm sessions through its launch wrapper, and its session file names each window's, so Rex reads that
// file. A cm tab stays cm: a pane added to it is a cm session too, see Daemon. Closing a cm tab leaves its
// cm sessions running, as kitty's windows closing does, so kitty can show them again.

// sessionVar is the user variable kitty's launch wrapper keeps the cm session of a window in.
const sessionVar = "cm_session"

// cmAttach is the command kitty's launch wrapper runs a window's cm session with, which Rex runs too.
const cmAttach = "cm-attach"

// kittyTab is a tab of a kitty session file: its title, its directory, its windows, and how they are laid
// out.
type kittyTab struct {
	Title   string
	Cwd     string
	Windows []kittyWindow
	// Pairs is kitty's splits layout's tree, nil for a tab not in splits.
	Pairs any
	// Groups are each window group's windows, by group id.
	Groups map[int][]int
	// Focused is the index in Windows of the window focused last in the tab.
	Focused int
}

// kittyWindow is a launch line of a kitty session file.
type kittyWindow struct {
	// ID is the window's id when it was saved, from kitty-unserialize-data, -1 when not given.
	ID   int
	Vars map[string]string
	Env  []string
	Cwd  string
}

// readKittySession reads the tabs of the kitty session file at path, and the index of the tab focused,
// nil for a missing file.
func readKittySession(path string) ([]kittyTab, int, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, 0, nil
	} else if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	var tabs []kittyTab
	focusTab := 0
	cur := func() *kittyTab {
		if len(tabs) == 0 {
			tabs = append(tabs, kittyTab{Groups: map[int][]int{}})
		}
		return &tabs[len(tabs)-1]
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 16*1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		word, rest, _ := strings.Cut(line, " ")
		switch word {
		case "new_tab":
			tabs = append(tabs, kittyTab{Title: strings.TrimSpace(rest), Groups: map[int][]int{}})
		case "cd":
			cur().Cwd = strings.TrimSpace(rest)
		case "set_layout_state":
			var st struct {
				Pairs      json.RawMessage `json:"pairs"`
				AllWindows struct {
					WindowGroups []struct {
						ID        int   `json:"id"`
						WindowIDs []int `json:"window_ids"`
					} `json:"window_groups"`
				} `json:"all_windows"`
			}
			if json.Unmarshal([]byte(rest), &st) != nil {
				continue
			}
			t := cur()
			if len(st.Pairs) > 0 {
				var p any
				if json.Unmarshal(st.Pairs, &p) == nil {
					t.Pairs = p
				}
			}
			for _, g := range st.AllWindows.WindowGroups {
				t.Groups[g.ID] = g.WindowIDs
			}
		case "launch":
			words, err := shellWords(rest)
			if err != nil {
				return nil, 0, fmt.Errorf("%s: %w", path, err)
			}
			w := kittyWindow{ID: -1, Vars: map[string]string{}}
			for _, a := range words {
				switch {
				case strings.HasPrefix(a, "kitty-unserialize-data="):
					var d struct {
						ID int `json:"id"`
					}
					if json.Unmarshal([]byte(strings.TrimPrefix(a, "kitty-unserialize-data=")), &d) == nil {
						w.ID = d.ID
					}
				case strings.HasPrefix(a, "--var="):
					k, v, _ := strings.Cut(strings.TrimPrefix(a, "--var="), "=")
					w.Vars[k] = v
				case strings.HasPrefix(a, "--env="):
					w.Env = append(w.Env, strings.TrimPrefix(a, "--env="))
				case strings.HasPrefix(a, "--cwd="):
					w.Cwd = strings.TrimPrefix(a, "--cwd=")
				}
			}
			t := cur()
			t.Windows = append(t.Windows, w)
		case "focus":
			if t := cur(); len(t.Windows) > 0 {
				t.Focused = len(t.Windows) - 1
			}
		case "focus_tab":
			if n, err := strconv.Atoi(strings.TrimSpace(rest)); err == nil {
				focusTab = n
			}
		}
	}
	if err := sc.Err(); err != nil {
		return nil, 0, err
	}
	// A tab with no windows, such as one of only kspaces' own, is none.
	var out []kittyTab
	for i, t := range tabs {
		if len(t.Windows) == 0 {
			if i < focusTab {
				focusTab--
			}
			continue
		}
		out = append(out, t)
	}
	return out, min(max(focusTab, 0), max(len(out)-1, 0)), nil
}

// cmSession is a cm session as `cm list --json` lists it.
type cmSession struct {
	ID    string   `json:"id"`
	Name  string   `json:"name"`
	Names []string `json:"names"`
	State string   `json:"state"`
	Title string   `json:"title"`
}

// showsLive says whether a window of tabs shows a cm session of live that attaching to goes on with: one
// running or shelved, not one that exited or died.
func showsLive(tabs []kittyTab, live map[string]cmSession) bool {
	for _, tab := range tabs {
		for _, w := range tab.Windows {
			if s, ok := live[w.Vars[sessionVar]]; ok && (s.State == "running" || s.State == "shelved") {
				return true
			}
		}
	}
	return false
}

// listCM is cm's sessions, by each name they go by.
func listCM(ctx context.Context) (map[string]cmSession, error) {
	out, err := exec.CommandContext(ctx, "cm", "list", "--json").Output()
	if err != nil {
		return nil, fmt.Errorf("cm list: %w", err)
	}
	var list []cmSession
	if err := json.Unmarshal(out, &list); err != nil {
		return nil, fmt.Errorf("cm list: %w", err)
	}
	by := map[string]cmSession{}
	for _, s := range list {
		by[s.Name] = s
		for _, n := range s.Names {
			by[n] = s
		}
	}
	return by, nil
}

// cmBlock is the terminal block of a pane attached to the cm session name, in space and worktree, starting
// in dir: what kitty's launch wrapper runs, see its cm-attach. Labeled with the session's title. Through the
// login shell, so cm-attach is found on the PATH it sets.
func cmBlock(name, space, worktree, dir, title string) map[string]any {
	argv := []string{cmAttach}
	if space != "" {
		argv = append(argv, "--space", space)
	}
	if worktree != "" {
		argv = append(argv, "--worktree", worktree)
	}
	if dir != "" {
		argv = append(argv, "--dir", dir)
	}
	argv = append(argv, "--shell", name)
	opts := map[string]any{"command": argv}
	if dir != "" {
		opts["cwd"] = dir
	}
	return map[string]any{"flavor": shellFlavor, "label": cmp.Or(title, name), "options": opts}
}

// newCMName is a name for a cm session Rex starts, unique to the block it is for.
func newCMName(block string) string {
	id := strings.TrimPrefix(block, "block:")
	if i := strings.LastIndexByte(id, '-'); i >= 0 {
		id = id[i+1:]
	}
	return "rex." + id
}

// spaceOf is the space and worktree of a kspaces session name, SPACE or SPACE@DIR.
func spaceOf(session string) (string, string) {
	space, worktree, _ := strings.Cut(session, "@")
	return space, worktree
}

// takenTab is a tab TakeOver makes: its blocks' layout, and for each block in layout order what it shows.
type takenTab struct {
	layout map[string]any
	panes  []kittyWindow
	names  []string
}

// TakeOver opens the session name from kitty's session file at path, its tabs cm tabs, and is whether it
// did: false when the file shows no cm session cm still has, as for a session kitty never had, which opens
// as any other. A window the file has no cm session of gets a new one: a cm tab's panes are all cm.
func (t *Terminal) TakeOver(name, path string) (bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	tabs, focusTab, err := readKittySession(path)
	if err != nil || len(tabs) == 0 {
		return false, err
	}
	info, err := os.Stat(path)
	if err != nil {
		return false, err
	}
	saved, err := loadStore()
	if err != nil {
		return false, err
	}
	tabs, focusTab = withoutClosed(tabs, focusTab, saved.Closed, info.ModTime())
	if len(tabs) == 0 {
		return false, nil
	}
	live, err := listCM(ctx)
	if err != nil {
		return false, err
	}
	if !showsLive(tabs, live) {
		return false, nil
	}
	space, worktree := spaceOf(name)
	var made []takenTab
	for ti, tab := range tabs {
		blockOf := func(w kittyWindow, i int) (map[string]any, string) {
			cm := w.Vars[sessionVar]
			if cm == "" {
				cm = fmt.Sprintf("rex.%s.%d.%d", strconv.FormatInt(time.Now().Unix(), 36), ti, i)
			}
			sp, wt := cmp.Or(w.Vars["kspaces_space"], space), cmp.Or(w.Vars["kspaces_worktree"], worktree)
			return cmBlock(cm, sp, wt, cmp.Or(w.Cwd, tab.Cwd), live[cm].Title), cm
		}
		tt := takenTab{}
		tt.layout = tabLayout(tab, func(i int) map[string]any {
			b, cm := blockOf(tab.Windows[i], i)
			tt.panes = append(tt.panes, tab.Windows[i])
			tt.names = append(tt.names, cm)
			return b
		})
		made = append(made, tt)
	}
	var windows []any
	for i, tt := range made {
		win := map[string]any{"layout": tt.layout}
		if tabs[i].Title != "" {
			win["window_label"] = tabs[i].Title
		}
		windows = append(windows, win)
	}
	var res struct {
		SessionID string `json:"session_id"`
		Windows   []struct {
			WindowID string   `json:"window_id"`
			BlockIDs []string `json:"block_ids"`
		} `json:"initial_windows"`
	}
	if err := t.c.Call(ctx, "session.create", map[string]any{"label": name, "initial_windows": windows}, &res); err != nil {
		return false, err
	}
	now := time.Now()
	err = update(func(st *store) {
		st.Names[res.SessionID] = name
		for i, w := range res.Windows {
			if i >= len(made) {
				break
			}
			st.CMTabs[w.WindowID] = now
			for j, id := range w.BlockIDs {
				if j >= len(made[i].panes) {
					break
				}
				vars := map[string]string{sessionVar: made[i].names[j]}
				for k, v := range made[i].panes[j].Vars {
					if strings.HasPrefix(k, "kspaces_") {
						vars[k] = v
					}
				}
				st.Vars[id] = vars
				delete(st.Closed, made[i].names[j])
				st.Cmdlines[id] = []string{"cm", "attach", made[i].names[j]}
				if c := cmp.Or(made[i].panes[j].Cwd, tabs[i].Cwd); c != "" {
					st.Cwds[id] = c
				}
			}
		}
	})
	if err != nil {
		return true, err
	}
	if focusTab < len(res.Windows) {
		_ = t.c.Call(ctx, "session.focus_window", map[string]any{"session_id": res.SessionID, "window_id": res.Windows[focusTab].WindowID}, nil)
	}
	t.last = nil
	return true, t.show(ctx, res.SessionID)
}

// withoutClosed are tabs without the windows of cm sessions that closed on Rex since kitty saved them, at
// saved, and without the tabs that leaves empty, with the index of focus among them, 0 when it went.
func withoutClosed(tabs []kittyTab, focus int, closed map[string]time.Time, saved time.Time) ([]kittyTab, int) {
	var out []kittyTab
	newFocus := 0
	for i, tab := range tabs {
		tab.Windows = slices.DeleteFunc(slices.Clone(tab.Windows), func(w kittyWindow) bool {
			at, ok := closed[w.Vars[sessionVar]]
			return ok && at.After(saved)
		})
		if len(tab.Windows) == 0 {
			continue
		}
		if i == focus {
			newFocus = len(out)
		}
		out = append(out, tab)
	}
	return out, newFocus
}

// tabLayout is tab's windows as a Rex layout, block giving each window's block by its index in Windows,
// called in layout order: kitty's splits tree when the tab has one, else the windows side by side.
func tabLayout(tab kittyTab, block func(int) map[string]any) map[string]any {
	index := map[int]int{}
	for i, w := range tab.Windows {
		if w.ID >= 0 {
			index[w.ID] = i
		}
	}
	used := map[int]bool{}
	var node func(p any) map[string]any
	node = func(p any) map[string]any {
		switch p := p.(type) {
		case float64:
			// A window group, its first window, whose id is the group's in a file kitty saved.
			id := int(p)
			if ws := tab.Groups[id]; len(ws) > 0 {
				id = ws[0]
			}
			i, ok := index[id]
			if !ok || used[i] {
				return nil
			}
			used[i] = true
			return map[string]any{"block": block(i)}
		case map[string]any:
			// kitty leaves out horizontal when true and bias when even.
			horizontal := true
			if h, ok := p["horizontal"].(bool); ok {
				horizontal = h
			}
			bias := 0.5
			if b, ok := p["bias"].(float64); ok {
				bias = b
			}
			one, two := node(p["one"]), node(p["two"])
			switch {
			case one == nil:
				return two
			case two == nil:
				return one
			}
			direction := "vertical"
			if horizontal {
				direction = "horizontal"
			}
			return map[string]any{"split": map[string]any{"direction": direction, "ratio": bias, "before": one, "after": two}}
		}
		return nil
	}
	root := node(tab.Pairs)
	// Windows the tree did not place, as in a tab not in splits, go beside it, in order.
	for i := range tab.Windows {
		if used[i] {
			continue
		}
		used[i] = true
		b := map[string]any{"block": block(i)}
		if root == nil {
			root = b
			continue
		}
		root = map[string]any{"split": map[string]any{"direction": "horizontal", "ratio": 0.5, "before": root, "after": b}}
	}
	return root
}
