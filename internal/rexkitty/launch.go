package rexkitty

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/chancez/kspaces/internal/config"
	"github.com/chancez/kspaces/internal/rex"
)

// shellFlavor is the flavor of Rex's terminal blocks.
const shellFlavor = "com.superlogical.terminal.shell"

// action runs the kitty action args, after an optional --match naming the window it runs on: goto_session,
// launch and show_error. The session saver's and clearing statuses are kitty.conf's, with nothing to do in
// Rex. kitty splits an action's arguments as a shell would, so they are split here too.
func (t *Terminal) action(ctx context.Context, args []string) ([]byte, error) {
	on := ""
	for len(args) > 0 && strings.HasPrefix(args[0], "--match") {
		if v, ok := strings.CutPrefix(args[0], "--match="); ok {
			on, args = v, args[1:]
		} else if len(args) > 1 {
			on, args = args[1], args[2:]
		} else {
			args = nil
		}
	}
	if len(args) == 0 {
		return nil, errors.New("rex: no action")
	}
	words, err := splitWords(strings.Join(args[1:], " "))
	if err != nil {
		return nil, fmt.Errorf("rex: %s: %w", args[0], err)
	}
	switch args[0] {
	case "goto_session":
		if len(words) != 1 {
			return nil, errors.New("rex: goto_session takes one session")
		}
		return nil, t.gotoSession(ctx, words[0])
	case "launch":
		return t.launch(ctx, on, words)
	case "show_error":
		return nil, t.showError(ctx, words)
	case "kspaces_save_sessions":
		dir, err := config.RexSessionsDir()
		if err != nil {
			return nil, err
		}
		return nil, t.saveSessions(ctx, dir, words)
	case "kspaces_clear_status":
		return nil, t.clearStatus(ctx, words)
	}
	return nil, fmt.Errorf("rex: the %s action is not supported", args[0])
}

// gotoSession shows the session a session file names, by its name. One with no windows opens from the
// file, see saveSessions, which then goes, with its line in the kept list, as kitty's saver drops a kept
// session once it has windows again. A file with nothing to open opens nothing, as in kitty.
func (t *Terminal) gotoSession(ctx context.Context, path string) error {
	name := strings.TrimSuffix(filepath.Base(path), ".kitty-session")
	l, err := t.list(ctx)
	if err != nil {
		return err
	}
	id := l.session(name)
	if id == "" {
		saved, ok, err := readSessionFile(path)
		if err != nil || !ok {
			return err
		}
		if id, err = t.restore(ctx, name, saved); err != nil {
			return err
		}
		t.last = nil
		if err := unkeep(filepath.Dir(path), name); err != nil {
			return err
		}
		if err := os.Remove(path); err != nil {
			return err
		}
	}
	return t.show(ctx, id)
}

// launch runs kitty's launch with args, on the window on, "" for none, and is the id of the window it
// opened. See launchSpec for what it reads of args.
func (t *Terminal) launch(ctx context.Context, on string, args []string) ([]byte, error) {
	spec, err := parseLaunch(args)
	if err != nil {
		return nil, err
	}
	if spec.Type == "background" {
		return nil, background(spec)
	}
	if on == "" {
		on = spec.Match
	}
	if spec.NextTo != "" {
		on = spec.NextTo
	}
	at := 0
	if on != "" {
		ids := matchIDs(on)
		if len(ids) != 1 {
			return nil, fmt.Errorf("rex: launch next to %s is not supported", on)
		}
		at = ids[0]
	}
	id, err := t.open(ctx, spec, at)
	if err != nil {
		return nil, err
	}
	return []byte(strconv.Itoa(id)), nil
}

// open opens what spec launches, beside or over the block at, or kspaces' own block for 0, and is the id
// of the block it opened.
func (t *Terminal) open(ctx context.Context, spec launchSpec, at int) (int, error) {
	var ids []int
	if at != 0 {
		ids = []int{at}
	}
	l, err := t.current(ctx, ids...)
	if err != nil {
		return 0, err
	}
	var anchor *ref
	if r, ok := l.blocks[at]; ok && at != 0 {
		anchor = &r
	}
	if anchor == nil && t.self != "" {
		if r, ok := l.blocks[ID(t.self)]; ok {
			anchor = &r
		}
	}
	session := ""
	switch {
	case spec.Session != "":
		if session, err = t.sessionNamed(ctx, spec.Session); err != nil {
			return 0, err
		}
	case anchor != nil:
		session = anchor.Session
	default:
		return 0, errors.New("rex: launch with no session to open in")
	}
	block := spec.block()
	var id string
	switch spec.Type {
	case "tab", "os-window":
		// An OS window of the session is a tab of it: a Rex session shows in one window of the app.
		id, err = t.newTab(ctx, session, spec, block)
	case "window":
		if anchor == nil || anchor.Session != session {
			// A window of a session it is not next to opens as kitty would put it: in a tab of its own.
			id, err = t.newTab(ctx, session, spec, block)
			break
		}
		id, err = t.newSplit(ctx, *anchor, spec, block)
	case "overlay", "os-panel", "float-tab":
		if anchor == nil {
			return 0, fmt.Errorf("rex: a launch --type=%s needs a window to float over", spec.Type)
		}
		id, err = t.newFloat(ctx, l, *anchor, spec, block)
	default:
		return 0, fmt.Errorf("rex: launch --type=%s is not supported", spec.Type)
	}
	if err != nil {
		return 0, err
	}
	t.last = nil
	if err := update(func(s *store) {
		if len(spec.Vars) > 0 {
			s.Vars[id] = spec.Vars
		}
		if len(spec.Argv) > 0 {
			s.Cmdlines[id] = spec.Argv
		}
		if spec.Cwd != "" {
			s.Cwds[id] = spec.Cwd
		}
		if len(spec.Env) > 0 {
			s.Envs[id] = spec.Env
		}
	}); err != nil {
		return 0, err
	}
	return ID(id), nil
}

// launchSpec is what launch reads of its options.
type launchSpec struct {
	Type    string
	Cwd     string
	Env     []string
	Vars    map[string]string
	Session string
	// Match and NextTo name the window it opens next to.
	Match, NextTo string
	// Location is where a window goes: vsplit to the right, hsplit below, else beside.
	Location string
	// Bias is the share of the room the new window takes, in percent, zero for half.
	Bias      int
	KeepFocus bool
	Hold      bool
	TabTitle  string
	Title     string
	// Columns and Lines size a panel, FloatSize a float, as --float-spec's size.
	Columns, Lines int
	FloatSize      string
	Argv           []string
}

func parseLaunch(args []string) (launchSpec, error) {
	opts, argv := options(args, "type", "cwd", "env", "var", "location", "next-to", "bias", "tab-title", "title",
		"add-to-session", "match", "os-panel", "float-spec", "copy-env", "source-window")
	s := launchSpec{
		Type: last(opts, "type"), Cwd: last(opts, "cwd"), Env: opts["env"], Session: last(opts, "add-to-session"),
		Match: last(opts, "match"), NextTo: last(opts, "next-to"), Location: last(opts, "location"),
		KeepFocus: last(opts, "keep-focus") == "true", Hold: last(opts, "hold") == "true",
		TabTitle: last(opts, "tab-title"), Title: last(opts, "title"), Argv: argv,
	}
	if s.Type == "" {
		s.Type = "window"
	}
	if s.Cwd == "current" {
		s.Cwd = ""
	}
	if b := last(opts, "bias"); b != "" {
		n, err := strconv.Atoi(b)
		if err != nil {
			return s, fmt.Errorf("rex: launch --bias=%s: %w", b, err)
		}
		s.Bias = n
	}
	for _, kv := range opts["var"] {
		if s.Vars == nil {
			s.Vars = map[string]string{}
		}
		k, v, _ := strings.Cut(kv, "=")
		s.Vars[k] = v
	}
	for _, p := range opts["os-panel"] {
		k, v, _ := strings.Cut(p, "=")
		n, _ := strconv.Atoi(v)
		switch k {
		case "columns":
			s.Columns = n
		case "lines":
			s.Lines = n
		}
	}
	for _, f := range strings.Fields(last(opts, "float-spec")) {
		if v, ok := strings.CutPrefix(f, "size="); ok {
			s.FloatSize = v
		}
	}
	// launch expands $VAR in --env's values, which kitty's action words escape as $$.
	for i, e := range s.Env {
		s.Env[i] = os.Expand(strings.ReplaceAll(e, "$$", "\x00"), os.Getenv)
		s.Env[i] = strings.ReplaceAll(s.Env[i], "\x00", "$")
	}
	return s, nil
}

// block is the terminal block that runs what s launches: its program, else a login shell, in its
// directory, with its environment. Rex gives a block no environment of its own, so env runs the program in
// it.
func (s launchSpec) block() map[string]any {
	opts := map[string]any{}
	if s.Cwd != "" {
		opts["cwd"] = s.Cwd
	}
	argv := sshFromKitten(s.Argv)
	// kspaces' own programs, such as a form, run with this one's environment, the rest with their own.
	if exe, err := os.Executable(); err == nil && len(argv) > 0 && argv[0] == exe {
		s.Env = append(PassEnv(), s.Env...)
	}
	if len(s.Env) > 0 {
		if len(argv) == 0 {
			argv = []string{shell(), "-l"}
		}
		// Through the login shell, as Rex runs a command, so env finds the program on the PATH it sets.
		argv = append(append([]string{"/usr/bin/env"}, s.Env...), argv...)
	}
	if len(argv) > 0 {
		opts["command"] = argv
	}
	if s.Hold {
		opts["exit"] = map[string]any{"on_completion": false}
	}
	b := map[string]any{"flavor": shellFlavor, "options": opts}
	if s.Title != "" {
		b["label"] = s.Title
	}
	return b
}

// sshFromKitten is argv with kitty's ssh kitten, which another host's copy opens with, as ssh: there is no
// kitten in Rex. The kitten's cwd=DIR is a cd on the host before its login shell.
func sshFromKitten(argv []string) []string {
	if len(argv) < 2 || filepath.Base(argv[0]) != "kitten" || argv[1] != "ssh" {
		return argv
	}
	cwd, rest := "", argv[2:]
	for len(rest) > 1 && rest[0] == "--kitten" {
		if v, ok := strings.CutPrefix(rest[1], "cwd="); ok {
			cwd = v
		}
		rest = rest[2:]
	}
	if len(rest) == 0 {
		return argv
	}
	remote := `exec "$SHELL" -l`
	if cwd != "" {
		remote = "cd " + shellJoin([]string{cwd}) + " && " + remote
	}
	return append([]string{"ssh", "-t"}, append(rest, remote)...)
}

// passed are the variables kspaces' own programs it starts in Rex get from it, as kitty's float launch
// passes them: Rex starts a program in the server's environment, which has none of kspaces' own.
var passed = []string{"KSPACES_LOG", "KSPACES_ENV", "KSPACES_REX_NOSHOW", "XDG_STATE_HOME", "XDG_CONFIG_HOME", "XDG_RUNTIME_DIR"}

// PassEnv are the variables of passed this process has, as KEY=VALUE.
func PassEnv() []string {
	var env []string
	for _, name := range passed {
		if v, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+v)
		}
	}
	return env
}

func shell() string {
	if sh := os.Getenv("SHELL"); sh != "" {
		return sh
	}
	return "/bin/sh"
}

// newTab opens block in a new tab of session, and is its ID. A session with no windows yet, as one just
// made, gets it as its first.
func (t *Terminal) newTab(ctx context.Context, session string, s launchSpec, block map[string]any) (string, error) {
	in := map[string]any{"session_id": session, "focus": !s.KeepFocus, "layout": map[string]any{"block": block}}
	if s.TabTitle != "" {
		in["window_label"] = s.TabTitle
	}
	var res struct {
		BlockIDs []string `json:"block_ids"`
	}
	if err := t.c.Call(ctx, "session.new_window", in, &res); err != nil {
		return "", err
	}
	if len(res.BlockIDs) == 0 {
		return "", errors.New("rex: the new tab has no block")
	}
	return res.BlockIDs[0], nil
}

// newSplit opens block in a split beside the block at, as s's location and bias say, and is its ID.
func (t *Terminal) newSplit(ctx context.Context, at ref, s launchSpec, block map[string]any) (string, error) {
	direction := "horizontal"
	if s.Location == "hsplit" {
		direction = "vertical"
	}
	in := map[string]any{"session_id": at.Session, "anchor_id": at.Block, "direction": direction, "side": "after", "focus": !s.KeepFocus, "layout": map[string]any{"block": block}}
	if s.Bias > 0 && s.Bias < 100 {
		in["ratio"] = 1 - float64(s.Bias)/100
	}
	var res struct {
		BlockIDs []string `json:"block_ids"`
	}
	if err := t.c.Call(ctx, "session.new_split", in, &res); err != nil {
		return "", err
	}
	if len(res.BlockIDs) == 0 {
		return "", errors.New("rex: the new split has no block")
	}
	return res.BlockIDs[0], nil
}

// newFloat opens block in a floating layer over the tab of the block at, and is its ID: an overlay covers
// at's pane, a panel or float sits in the middle of the tab, sized as s says.
func (t *Terminal) newFloat(ctx context.Context, l listing, at ref, s launchSpec, block map[string]any) (string, error) {
	bounds := []float64{0.15, 0.1, 0.7, 0.8}
	cols, rows := t.tabCells(ctx, at)
	switch s.Type {
	case "overlay":
		if r, ok := t.rectOf(ctx, at); ok {
			bounds = r
		}
	case "os-panel":
		if w, h, ok := fraction(s.Columns, s.Lines, cols, rows); ok {
			bounds = []float64{(1 - w) / 2, (1 - h) / 2, w, h}
		}
	case "float-tab":
		c, ln, _ := strings.Cut(s.FloatSize, "x")
		w, okw := sizeFraction(c, cols)
		h, okh := sizeFraction(ln, rows)
		if okw && okh {
			bounds = []float64{(1 - w) / 2, (1 - h) / 2, w, h}
		}
	}
	opts := block["options"].(map[string]any)
	if cols > 0 && rows > 0 {
		opts["size"] = map[string]any{"columns": max(int(bounds[2]*float64(cols)), 1), "rows": max(int(bounds[3]*float64(rows)), 1)}
	}
	in := map[string]any{"session_id": at.Session, "window_id": at.Window, "bounds": bounds, "focus": !s.KeepFocus, "layout": map[string]any{"block": block}}
	var res struct {
		BlockIDs []string `json:"block_ids"`
	}
	if err := t.c.Call(ctx, "session.new_layer", in, &res); err != nil {
		return "", err
	}
	if len(res.BlockIDs) == 0 {
		return "", errors.New("rex: the new floating layer has no block")
	}
	// A block no app owns is sized by the size it started with; the app showing it sizes it to the layer.
	_ = t.c.Call(ctx, "session.disown_block", map[string]any{"session_id": at.Session, "block_ids": res.BlockIDs}, nil)
	return res.BlockIDs[0], nil
}

// tabCells is how many columns and rows the tab of the block at has room for, from at's size and its
// share of the tab, zeros when no app sizes it.
func (t *Terminal) tabCells(ctx context.Context, at ref) (int, int) {
	var size struct {
		Columns int `json:"columns"`
		Rows    int `json:"rows"`
		Owner   any `json:"owner"`
	}
	if err := t.c.Call(ctx, "block.method", map[string]any{"session_id": at.Session, "block_id": at.Block, "method": "size"}, &size); err != nil || size.Owner == nil {
		return 0, 0
	}
	r, ok := t.rectOf(ctx, at)
	if !ok || r[2] == 0 || r[3] == 0 {
		return size.Columns, size.Rows
	}
	return int(float64(size.Columns) / r[2]), int(float64(size.Rows) / r[3])
}

// rectOf is where the block at is in its tab, as fractions of it, false when it is not in the tiled layout.
func (t *Terminal) rectOf(ctx context.Context, at ref) ([]float64, bool) {
	v, err := t.c.View(ctx, at.Session)
	if err != nil {
		return nil, false
	}
	w := v.Window(at.Window)
	if w == nil || w.Tiled() == nil {
		return nil, false
	}
	var find func(n *rex.Node) []float64
	find = func(n *rex.Node) []float64 {
		switch {
		case n == nil:
			return nil
		case n.Split != nil:
			if r := find(n.Split.Before); r != nil {
				return r
			}
			return find(n.Split.After)
		case n.BlockID == at.Block:
			return n.Rect[:]
		}
		return nil
	}
	r := find(w.Tiled().Layout)
	return r, r != nil
}

// fraction is columns by lines as fractions of a tab cols by rows, false when either is not known or does
// not fit.
func fraction(columns, lines, cols, rows int) (float64, float64, bool) {
	if columns <= 0 || lines <= 0 || cols <= 0 || rows <= 0 {
		return 0, 0, false
	}
	return min(float64(columns)/float64(cols), 1), min(float64(lines)/float64(rows), 1), true
}

// sizeFraction is a --float-spec size, cells or a percentage, as a fraction of total cells.
func sizeFraction(v string, total int) (float64, bool) {
	if p, ok := strings.CutSuffix(v, "%"); ok {
		n, err := strconv.ParseFloat(p, 64)
		return min(n/100, 1), err == nil && n > 0
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 || total <= 0 {
		return 0, false
	}
	return min(float64(n)/float64(total), 1), true
}

// background runs what s launches as a process of its own, with no window, which outlives this one.
func background(s launchSpec) error {
	if len(s.Argv) == 0 {
		return errors.New("rex: launch --type=background with no program")
	}
	cmd := exec.Command(s.Argv[0], s.Argv[1:]...)
	cmd.Dir = s.Cwd
	cmd.Env = append(os.Environ(), s.Env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// showError shows title and msg in a floating layer over the tab kspaces runs in, until a key is pressed.
func (t *Terminal) showError(ctx context.Context, words []string) error {
	title, msg := "", ""
	if len(words) > 0 {
		title = words[0]
	}
	if len(words) > 1 {
		msg = strings.Join(words[1:], " ")
	}
	argv := []string{"/bin/sh", "-c", `printf '%s\n\n%s\n\n[press enter]' "$1" "$2"; read -r _`, "sh", title, msg}
	_, err := t.launch(ctx, "", append([]string{"--type=overlay", "--title=error"}, argv...))
	return err
}

// splitWords splits s as kitty splits an action's arguments: as a shell would, see shellWords, then
// reading kitty's $$ as $. $VAR is left as it is: kspaces passes none.
func splitWords(s string) ([]string, error) {
	words, err := shellWords(s)
	for i, w := range words {
		words[i] = strings.ReplaceAll(w, "$$", "$")
	}
	return words, err
}

// shellWords splits s into words as a shell would: single and double quotes, backslashes, and $'...',
// which kitty's session files quote a word with a newline or a quote in.
func shellWords(s string) ([]string, error) {
	var words []string
	var cur strings.Builder
	in, quote := false, byte(0)
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case quote == '$':
			switch {
			case c == '\'':
				quote = 0
			case c == '\\' && i+1 < len(s):
				i += ansiEscape(s[i+1:], &cur)
			default:
				cur.WriteByte(c)
			}
		case quote == '\'':
			if c == '\'' {
				quote = 0
			} else {
				cur.WriteByte(c)
			}
		case quote == '"':
			switch {
			case c == '"':
				quote = 0
			case c == '\\' && i+1 < len(s) && strings.IndexByte(`"\$`+"`", s[i+1]) >= 0:
				i++
				cur.WriteByte(s[i])
			default:
				cur.WriteByte(c)
			}
		case c == '$' && i+1 < len(s) && s[i+1] == '\'':
			quote, in = '$', true
			i++
		case c == '\'' || c == '"':
			quote, in = c, true
		case c == '\\' && i+1 < len(s):
			i++
			cur.WriteByte(s[i])
			in = true
		case c == ' ' || c == '\t' || c == '\n':
			if in {
				words = append(words, cur.String())
				cur.Reset()
				in = false
			}
		default:
			cur.WriteByte(c)
			in = true
		}
	}
	if quote != 0 {
		return nil, errors.New("unterminated quote")
	}
	if in {
		words = append(words, cur.String())
	}
	return words, nil
}

// ansiEscape writes what the escape at the start of s, after its backslash, stands for in $'...', and is
// how many bytes of s it took: \n and the other C escapes, \xHH, octal \NNN, and a quote or backslash.
func ansiEscape(s string, b *strings.Builder) int {
	simple := map[byte]byte{'n': '\n', 't': '\t', 'r': '\r', 'a': '\a', 'b': '\b', 'f': '\f', 'v': '\v', 'e': 0x1b, 'E': 0x1b, '\\': '\\', '\'': '\'', '"': '"', '?': '?'}
	if r, ok := simple[s[0]]; ok {
		b.WriteByte(r)
		return 1
	}
	digits := func(from, most int, base int, ok func(byte) bool) (int, int) {
		n, v := 0, 0
		for n < most && from+n < len(s) && ok(s[from+n]) {
			d, _ := strconv.ParseInt(s[from+n:from+n+1], base, 0)
			v = v*base + int(d)
			n++
		}
		return n, v
	}
	hex := func(c byte) bool { return strings.IndexByte("0123456789abcdefABCDEF", c) >= 0 }
	oct := func(c byte) bool { return c >= '0' && c <= '7' }
	switch {
	case s[0] == 'x':
		if n, v := digits(1, 2, 16, hex); n > 0 {
			b.WriteByte(byte(v))
			return 1 + n
		}
	case oct(s[0]):
		n, v := digits(0, 3, 8, oct)
		b.WriteByte(byte(v))
		return n
	}
	// An escape that stands for nothing else is itself, backslash and all.
	b.WriteByte('\\')
	b.WriteByte(s[0])
	return 1
}
