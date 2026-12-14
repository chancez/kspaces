package rexkitty

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/chancez/kspaces/internal/mirror"
	"github.com/chancez/kspaces/internal/rex"
	"github.com/chancez/kspaces/internal/term"
)

// shellFlavor is the flavor of Rex's terminal blocks.
const shellFlavor = "com.superlogical.terminal.shell"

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

// open opens what spec launches, beside or over the block at, or kspaces' own block for 0, and is the id
// of the block it opened.
func (t *Terminal) open(ctx context.Context, spec launchSpec, at term.ID) (term.ID, error) {
	var ids []term.ID
	if at != "" {
		ids = []term.ID{at}
	}
	l, err := t.current(ctx, ids...)
	if err != nil {
		return "", err
	}
	var anchor *ref
	if r, ok := l.blocks[at]; ok && at != "" {
		anchor = &r
	}
	if anchor == nil && t.self != "" {
		if r, ok := l.blocks[t.self]; ok {
			anchor = &r
		}
	}
	session := ""
	switch {
	case spec.Session != "":
		if session, err = t.sessionNamed(ctx, spec.Session); err != nil {
			return "", err
		}
	case anchor != nil:
		session = anchor.Session
	default:
		return "", errors.New("rex: launch with no session to open in")
	}
	// kspaces' own program, a form of the sidebar the machine you work from serves for another host's pane,
	// runs here, relayed to a block there, see docs/rex/mirror.md.
	if t.serverOf(session) != "" {
		spec = spec.relayed()
	}
	block := spec.block()
	var id string
	switch spec.Where {
	case inTab:
		id, err = t.newTab(ctx, session, spec, block)
	case inSplit:
		if anchor == nil || anchor.Session != session {
			// A split of a session it is not beside opens as kitty would put it: in a tab of its own.
			id, err = t.newTab(ctx, session, spec, block)
			break
		}
		id, err = t.newSplit(ctx, *anchor, spec, block)
	default:
		if anchor == nil {
			return "", errors.New("rex: a floating layer needs a pane to float over")
		}
		id, err = t.newFloat(ctx, l, *anchor, spec, block)
	}
	if err != nil {
		return "", err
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
		return "", err
	}
	return id, nil
}

// where is where a launch opens its pane.
type where int

const (
	// inTab is a new tab of the session; a window of its own, as kitty's OS windows are, is one too, as a
	// Rex session shows in one window of the app.
	inTab where = iota
	// inSplit is beside the anchor, on the launch's Side.
	inSplit
	// overAnchor is a floating layer over the anchor's pane, as kitty's overlay is.
	overAnchor
	// inPanel and inFloat are a floating layer in the middle of the anchor's tab: a panel Columns by
	// Lines cells, a float FloatSize big.
	inPanel
	inFloat
)

// launchSpec is a pane to open, as open reads it.
type launchSpec struct {
	Where   where
	Cwd     string
	Env     []string
	Vars    map[string]string
	Session string
	// Side is where a split goes, beside the anchor by default; Size is its share of the anchor's room,
	// in percent, zero for half.
	Side      term.Side
	Size      int
	KeepFocus bool
	Hold      bool
	TabTitle  string
	Title     string
	// Columns and Lines size a panel, FloatSize a float, as --float-spec's size.
	Columns, Lines int
	FloatSize      string
	Argv           []string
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

// relayed is s with kspaces' own program run on this machine, relayed to the block s launches on another
// host by `kspaces mirror run` there, in its directory and with its environment here.
func (s launchSpec) relayed() launchSpec {
	exe, err := os.Executable()
	if err != nil || len(s.Argv) == 0 || s.Argv[0] != exe {
		return s
	}
	argv := []string{"kspaces", "mirror", "run", "--front", mirror.Name()}
	if s.Cwd != "" {
		argv = append(argv, "--cwd", s.Cwd)
	}
	for _, kv := range append(PassEnv(), s.Env...) {
		argv = append(argv, "--env", kv)
	}
	s.Argv, s.Cwd, s.Env = append(append(argv, "--"), s.Argv[1:]...), "", nil
	return s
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
	if err := t.on(t.serverOf(session)).Call(ctx, "session.new_window", in, &res); err != nil {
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
	if s.Side == term.SideBelow {
		direction = "vertical"
	}
	in := map[string]any{"session_id": at.Session, "anchor_id": at.Block, "direction": direction, "side": "after", "focus": !s.KeepFocus, "layout": map[string]any{"block": block}}
	if s.Size > 0 && s.Size < 100 {
		in["ratio"] = 1 - float64(s.Size)/100
	}
	var res struct {
		BlockIDs []string `json:"block_ids"`
	}
	if err := t.on(at.Server).Call(ctx, "session.new_split", in, &res); err != nil {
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
	switch s.Where {
	case overAnchor:
		if r, ok := t.rectOf(ctx, at); ok {
			bounds = r
		}
	case inPanel:
		if w, h, ok := fraction(s.Columns, s.Lines, cols, rows); ok {
			bounds = []float64{(1 - w) / 2, (1 - h) / 2, w, h}
		}
	case inFloat:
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
	if err := t.on(at.Server).Call(ctx, "session.new_layer", in, &res); err != nil {
		return "", err
	}
	if len(res.BlockIDs) == 0 {
		return "", errors.New("rex: the new floating layer has no block")
	}
	// A block no app owns is sized by the size it started with; the app showing it sizes it to the layer.
	_ = t.on(at.Server).Call(ctx, "session.disown_block", map[string]any{"session_id": at.Session, "block_ids": res.BlockIDs}, nil)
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
	if err := t.on(at.Server).Call(ctx, "block.method", map[string]any{"session_id": at.Session, "block_id": at.Block, "method": "size"}, &size); err != nil || size.Owner == nil {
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
	v, err := t.on(at.Server).View(ctx, at.Session)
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
func background(argv []string) error {
	if len(argv) == 0 {
		return errors.New("rex: a background process with no program")
	}
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// showError shows title and msg in a floating layer over the tab kspaces runs in, until a key is pressed.
func (t *Terminal) showError(ctx context.Context, title, msg string) error {
	argv := []string{"/bin/sh", "-c", `printf '%s\n\n%s\n\n[press enter]' "$1" "$2"; read -r _`, "sh", title, msg}
	_, err := t.open(ctx, launchSpec{Where: overAnchor, Title: "error", Argv: argv}, "")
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
