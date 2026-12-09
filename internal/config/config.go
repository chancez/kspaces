// Package config reads kspaces' config files.
package config

import (
	"cmp"
	"encoding"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/chancez/kspaces/internal/git"
	"github.com/chancez/kspaces/internal/state"
)

// Config is what ~/.config/kspaces/kspaces.toml says, with the other config files merged in, see readFiles:
//
//	spaces = ["~/projects/gr", "~/projects/kitty"]
//	groups = ["work", "personal"]
//	launch = ["launch"]
//	sessions = "~/.local/share/kitty/sessions"
//
//	[worktrees]
//	dir = ".worktrees"
//	branch_prefix = "pr/me"
//	delete_branch = false
//
//	[sidebar]
//	width = 28
//	popup = "overlay"
//
//	[sidebar.popup_size]
//	form = "90x24"
//	list = "100x32"
//	picker = "120x32"
//
//	[kitty]
//	auto_install = true
//	save_sessions = true
//
//	[git]
//	timeout = "30s"
//	fetch_timeout = "2m"
//
//	[[commands]]
//	name = "gr"
//	run = ["gr"]
type Config struct {
	// The kitty action every window kspaces opens for a session goes through, such as a worktree's first
	// tab, with kspaces' own options appended: --type, --cwd, --add-to-session and the like, then any
	// command. A kitten that passes them on to launch can stand in for it.
	Launch []string `toml:"launch"`
	// Where kitty session files are saved, named SESSION.kitty-session. A worktree whose session has no
	// windows but has a file here is restored from it rather than opened with Launch. Empty to always use
	// Launch.
	SessionsDir string `toml:"sessions"`
	// KittySessionsDir is kitty's sessions directory, on Rex, where SessionsDir is Rex's own: a session
	// kitty has open, or saved, opens on Rex from its file there, see rexkitty.TakeOver.
	KittySessionsDir string `toml:"-"`
	// The session provider: the program that owns what runs in windows and the sessions with no window, such
	// as a multiplexer's, asked in verbs; see Session providers in docs/kitty.md. Empty keeps a session's
	// layout alone, and lists no sessions with no window.
	Provider []string `toml:"provider"`
	// Keeper is provider's earlier name. Deprecated: set provider. Still read as provider and then cleared,
	// so a config written for a keeper keeps working; setting both is an error.
	Keeper    []string  `toml:"keeper"`
	Worktrees Worktrees `toml:"worktrees"`
	Sidebar   Sidebar   `toml:"sidebar"`
	Kitty     Kitty     `toml:"kitty"`
	Git       Git       `toml:"git"`
	Editor    Editor    `toml:"editor"`
	// Commands to run in a worktree, see Command.
	Commands []Command `toml:"commands"`
	// Layouts to open in a session, see Layout.
	Layouts []Layout `toml:"layouts"`
	// The layout a worktree's session opens with afresh, when the space says none; empty for a shell.
	DefaultLayout string `toml:"layout"`
	// The layout the new worktree form opens a worktree for a PR with, when the space says none; empty for
	// the worktree's default, see Config.PRLayoutFor.
	DefaultPRLayout string `toml:"pr_layout"`
	// The layout the new worktree form opens a worktree for an issue with, when the space says none; empty
	// for the worktree's default, see Config.IssueLayoutFor.
	DefaultIssueLayout string `toml:"issue_layout"`
	// What each space, by name, says of itself.
	Space map[string]SpaceSettings `toml:"space"`
	// The other machines whose copies of their spaces the hosts tab lists, by name, see docs/server.md.
	Hosts map[string]HostSettings `toml:"hosts"`
}

// HostSettings say how to reach another machine: over ssh, running kspaces there.
type HostSettings struct {
	// SSH is the ssh destination, the host's name when empty.
	SSH string `toml:"ssh"`
	// Kspaces is the kspaces to run there, kspaces on its PATH when empty.
	Kspaces string `toml:"kspaces"`
}

// Destination is where ssh goes for the host named name.
func (h HostSettings) Destination(name string) string { return cmp.Or(h.SSH, name) }

// Command is the kspaces to run on the host.
func (h HostSettings) Command() string { return cmp.Or(h.Kspaces, "kspaces") }

// Sidebar is how the sidebar's dock is laid out, and where its forms and the picker open. kitty sizes the
// dock, so kitty.conf's watcher reads Width rather than kspaces; kspaces checks it with the rest.
type Sidebar struct {
	// The dock's width in columns.
	Width int `toml:"width"`
	// Where the forms and the picker open: PopupOverlay, PopupPanel or PopupFloat.
	Popup string `toml:"popup"`
	// Where the sidebar's menus open: MenuInline or MenuFloat.
	Menu string `toml:"menu"`
	// The size of each kind of panel or float, DefaultPopupSizes' for one unset; an overlay is the size of
	// the window it is over.
	PopupSize PopupSizes `toml:"popup_size"`
	// A file bubbletea appends what the sidebar writes to its terminal to, as TEA_TRACE does, for debugging
	// how it draws; empty for none. Read when the sidebar starts.
	Trace string `toml:"trace"`
}

// PopupSizes are the panels' sizes, by what they show.
type PopupSizes struct {
	// A form of a few fields or a question.
	Form PopupSize `toml:"form"`
	// A form that lists what it acts on: the tabs a layout saves, the worktrees a clean up removes, what a
	// space's own config adds.
	List PopupSize `toml:"list"`
	// The picker, wide enough for its preview beside the list.
	Picker PopupSize `toml:"picker"`
}

// DefaultPopupSizes are the panels' sizes when none is set. A panel does not grow with what it shows, so
// each is sized for what its popup shows at its longest.
var DefaultPopupSizes = PopupSizes{
	Form:   PopupSize{Columns: 90, Lines: 24},
	List:   PopupSize{Columns: 100, Lines: 32},
	Picker: PopupSize{Columns: 120, Lines: 32},
}

// AllPopups is every kind of panel size.
func AllPopups(size PopupSize) PopupSizes { return PopupSizes{Form: size, List: size, Picker: size} }

// PopupSize is a panel's size, written COLUMNSxLINES, each in cells or as a percentage of the screen's,
// such as "90x24" or "60%x70%". A float's percentage is of its tab's.
type PopupSize struct {
	Columns int
	// ColumnsPercent makes Columns a percentage of the screen's columns.
	ColumnsPercent bool
	Lines          int
	// LinesPercent makes Lines a percentage of the screen's lines.
	LinesPercent bool
}

// The smallest panel, which leaves a form room for its fields and buttons.
const (
	MinPopupColumns = 40
	MinPopupLines   = 10
)

// Relative says whether s is sized by the screen's size.
func (s PopupSize) Relative() bool { return s.ColumnsPercent || s.LinesPercent }

// Cells is s in cells on a screen of columns by lines: a percentage no smaller than the smallest panel,
// and either no larger than the screen.
func (s PopupSize) Cells(columns, lines int) (int, int) {
	cells := func(n int, percent bool, screen, least int) int {
		if percent {
			n = max(n*screen/100, least)
		}
		return min(n, screen)
	}
	return cells(s.Columns, s.ColumnsPercent, columns, MinPopupColumns), cells(s.Lines, s.LinesPercent, lines, MinPopupLines)
}

// String is s as COLUMNSxLINES, empty for none.
func (s PopupSize) String() string {
	if s == (PopupSize{}) {
		return ""
	}
	dim := func(n int, percent bool) string {
		if percent {
			return strconv.Itoa(n) + "%"
		}
		return strconv.Itoa(n)
	}
	return dim(s.Columns, s.ColumnsPercent) + "x" + dim(s.Lines, s.LinesPercent)
}

// MarshalText writes s as COLUMNSxLINES.
func (s PopupSize) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// UnmarshalText reads COLUMNSxLINES, each in cells, no fewer than the smallest panel's, or a percentage
// from 1% to 100%; empty is none, as String writes it, so a size not set reads back as it was written.
func (s *PopupSize) UnmarshalText(text []byte) error {
	if len(text) == 0 {
		*s = PopupSize{}
		return nil
	}
	dim := func(v string, least int) (int, bool, error) {
		digits, percent := strings.CutSuffix(v, "%")
		n, err := strconv.Atoi(digits)
		switch {
		case err != nil:
			return 0, false, fmt.Errorf("popup size %q is not COLUMNSxLINES, such as \"90x24\" or \"60%%x70%%\"", text)
		case percent && (n < 1 || n > 100):
			return 0, false, fmt.Errorf("popup size %q has %s, a percentage must be from 1%% to 100%%", text, v)
		case !percent && n < least:
			return 0, false, fmt.Errorf("popup size %q is too small, it must be at least %dx%d", text, MinPopupColumns, MinPopupLines)
		}
		return n, percent, nil
	}
	cols, lines, _ := strings.Cut(string(text), "x")
	c, cp, err := dim(cols, MinPopupColumns)
	if err != nil {
		return err
	}
	l, lp, err := dim(lines, MinPopupLines)
	if err != nil {
		return err
	}
	*s = PopupSize{Columns: c, ColumnsPercent: cp, Lines: l, LinesPercent: lp}
	return nil
}

// Set is UnmarshalText, for a command line flag.
func (s *PopupSize) Set(v string) error { return s.UnmarshalText([]byte(v)) }

// Type is what a command line flag's help calls the value.
func (s *PopupSize) Type() string { return "COLUMNSxLINES" }

// The places a form or the picker can open: an overlay over the window it is for, a kitty panel, an OS
// window of its own of a fixed size, centered on the screen, or a modal window floating over the tab of
// the window it is for.
const (
	PopupOverlay = "overlay"
	PopupPanel   = "panel"
	PopupFloat   = "float"
)

// The places the sidebar's menus can open: drawn over its rows, or in a kitty window floating over the OS
// window at the click, which can be wider than the sidebar.
const (
	MenuInline = "inline"
	MenuFloat  = "float"
)

// Kitty is what `kspaces kitty install` puts in kitty's config directory.
type Kitty struct {
	// AutoInstall makes the sidebar rewrite the installed files when they are not what this kspaces would
	// install, rather than only saying so.
	AutoInstall bool `toml:"auto_install"`
	// SaveSessions installs the session saver, which saves each kitty session to its own file in kitty's
	// sessions directory and restores them at startup.
	SaveSessions bool `toml:"save_sessions"`
}

// Editor is how the forms' text boxes edit.
type Editor struct {
	// Vim edits with vim's modes, starting in insert: esc goes to normal mode, and esc again leaves the
	// form.
	Vim bool `toml:"vim"`
}

// Git is how kspaces runs git.
type Git struct {
	// Timeout is how long git may take to answer what kspaces asks, such as the sidebar's git status, before
	// it is stopped; 0 for no limit. What changes a repository, such as adding a worktree, has none but a
	// fetch.
	Timeout time.Duration `toml:"timeout"`
	// FetchTimeout is how long a fetch may take, as when the new worktree form checks out a PR; 0 for no
	// limit.
	FetchTimeout time.Duration `toml:"fetch_timeout"`
}

// The sidebar's width when none is set, and the range a width must be in to leave room for names and for
// the window beside it.
const (
	DefaultSidebarWidth = 28
	MinSidebarWidth     = 12
	MaxSidebarWidth     = 120
)

// Worktrees are the defaults of the new worktree form and of the forms that remove worktrees.
type Worktrees struct {
	// Where new worktrees go, relative to their space's root.
	Dir string `toml:"dir"`
	// What new branch names start with, followed by a /, such as `pr/me`. Empty for nothing.
	BranchPrefix string `toml:"branch_prefix"`
	// DeleteBranch starts the remove worktree and clean up forms with deleting branches ticked, for the
	// branches that lose nothing; `kspaces remove --yes` follows its flags alone.
	DeleteBranch bool `toml:"delete_branch"`
}

var defaultLaunch = []string{"launch"}

const defaultWorktreeDir = ".worktrees"

// FilePath is kspaces.toml's path, in $XDG_CONFIG_HOME/kspaces, else ~/.config/kspaces.
func FilePath() (string, error) {
	if dir := os.Getenv("XDG_CONFIG_HOME"); dir != "" {
		return filepath.Join(dir, "kspaces", "kspaces.toml"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("finding the home directory: %w", err)
	}
	return filepath.Join(home, ".config", "kspaces", "kspaces.toml"), nil
}

// Load reads the config files, see readFiles, merged as parse merges them. Without any, the error is
// kspaces.toml's, fs.ErrNotExist.
func Load() (Config, error) {
	files, err := readFiles()
	if err != nil {
		return Config{}, err
	}
	if files.missing != nil && len(files.paths) == 1 {
		return Config{}, fmt.Errorf("reading the config: %w", files.missing)
	}
	cfg, err := parse(files.paths, files.texts)
	cfg = cfg.ForTerminal()
	// This machine among the hosts, as one config shared by every host lists them all, is not another.
	if host, herr := shortHostname(); herr == nil {
		maps.DeleteFunc(cfg.Hosts, func(name string, _ HostSettings) bool { return strings.EqualFold(name, host) })
	}
	return cfg, err
}

// TerminalEnv names the terminal kspaces runs on, kitty or rex, when set; see rexkitty.Active.
const TerminalEnv = "KSPACES_TERMINAL"

// TerminalRex is TerminalEnv's value for Rex.
const TerminalRex = "rex"

// ForTerminal is cfg as kspaces uses it on the terminal TerminalEnv names: ForRex's on Rex, else cfg. A
// config another process loaded, such as the server's in its host data, is one to read so too.
func (cfg Config) ForTerminal() Config {
	if os.Getenv(TerminalEnv) == TerminalRex {
		return cfg.ForRex()
	}
	return cfg
}

// ForRex is cfg as kspaces uses it on Rex, which keeps sessions itself: no session provider, session files
// of its own, see RexSessionsDir, kitty's launch action, and menus in the sidebar, as Rex has no window to
// float one in.
func (cfg Config) ForRex() Config {
	cfg.Provider = nil
	if cfg.KittySessionsDir == "" {
		cfg.KittySessionsDir = cfg.SessionsDir
	}
	// Sessions kspaces keeps, closing or suspending them, are saved here, as kitty's session saver saves them
	// in its sessions directory; see rexkitty's session files.
	cfg.SessionsDir, _ = RexSessionsDir()
	cfg.Kitty.SaveSessions = cfg.SessionsDir != ""
	cfg.Launch = defaultLaunch
	cfg.Sidebar.Menu = MenuInline
	return cfg
}

// RexSessionsDir is where kspaces on Rex saves the sessions it keeps, in its state directory.
func RexSessionsDir() (string, error) {
	dir, err := state.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "rex", "sessions"), nil
}

// Parse reads the config, filling in defaults and expanding a leading ~/ in paths. A key it does not
// know is an error, so a typo is not silently ignored.
func Parse(data string) (Config, error) {
	return parse([]string{""}, []string{data})
}

// parse reads the config the texts of the files at paths make, in order, see merge. Each error names the
// file it is in: one file's own the file, and one of them merged the directory, or kspaces.toml when it is
// the only file. A path "" names nothing, as for Parse.
func parse(paths, texts []string) (Config, error) {
	in := func(path string, err error) error {
		if path == "" {
			return err
		}
		return fmt.Errorf("%s: %w", path, err)
	}
	parts := make([]decoded, len(texts))
	for i, text := range texts {
		p, err := decode(text)
		if err != nil {
			return Config{}, in(paths[i], err)
		}
		parts[i] = p
	}
	names := make([]string, len(paths))
	overlays := make([]bool, len(paths))
	for i, path := range paths {
		names[i] = cmp.Or(FileName(path), "kspaces.toml")
		overlays[i] = isOverlay(names[i])
	}
	cfg, err := merge(names, overlays, parts)
	if err != nil {
		if len(paths) > 1 && paths[0] != "" {
			return Config{}, in(filepath.Dir(paths[0]), err)
		}
		return Config{}, in(paths[0], err)
	}
	return cfg, nil
}

// decoded is one config file as decode reads it, before it is merged with the others: what it says, with
// none of the defaults, and which keys it sets.
type decoded struct {
	cfg Config
	md  toml.MetaData
	// The [space.NAME] keys the file sets, by the space's name, its spaces entries' included.
	spaceKeys map[string][]string
}

// decode reads one config file, with what can be checked of it alone: its keys. A leading ~/ in a path is expanded.
func decode(data string) (decoded, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return decoded{}, fmt.Errorf("finding the home directory: %w", err)
	}
	var cfg Config
	md, err := toml.Decode(data, &cfg)
	if err != nil {
		return decoded{}, err
	}
	var names []string
	for _, k := range md.Undecoded() {
		names = append(names, k.String())
	}
	if len(names) > 0 {
		return decoded{}, fmt.Errorf("unknown keys: %s", strings.Join(names, ", "))
	}
	// The toml package skips a value of the wrong type for a map rather than failing.
	if typ := md.Type("space"); typ != "" && typ != "Hash" {
		return decoded{}, fmt.Errorf("space must be [space.NAME] tables")
	}
	expand := func(p string) string {
		if rest, ok := strings.CutPrefix(p, "~/"); ok {
			return filepath.Join(home, rest)
		}
		return p
	}
	keys := map[string][]string{}
	for name, s := range cfg.Space {
		v := reflect.ValueOf(s)
		for i := range v.NumField() {
			if key := v.Type().Field(i).Tag.Get("toml"); md.IsDefined("space", name, key) {
				keys[name] = append(keys[name], key)
			}
		}
	}
	cfg.SessionsDir = expand(cfg.SessionsDir)
	cfg.Sidebar.Trace = expand(cfg.Sidebar.Trace)
	return decoded{cfg: cfg, md: md, spaceKeys: keys}, nil
}

// merge is the config the decoded files make, called names, in order, with the defaults for what none
// sets, checked as a whole. Their spaces, groups, commands and layouts are listed one file's after
// another's, and their [space.NAME] tables merged by key. Every other setting, and each key of a space,
// is one file's to set: set in two, or a command, layout or group in two, it is an error naming both,
// rather than one silently winning. An overlay, see isOverlay, comes after the others and is the
// exception: what it sets takes the place of what the files before it set, a command or layout the
// place of the one called the same, and a group listed before stays where it was.
func merge(names []string, overlays []bool, parts []decoded) (Config, error) {
	cfg := Config{Launch: defaultLaunch, Worktrees: Worktrees{Dir: defaultWorktreeDir}, Sidebar: Sidebar{Width: DefaultSidebarWidth, Popup: PopupOverlay, Menu: MenuInline}, Git: Git{Timeout: git.DefaultTimeout, FetchTimeout: git.DefaultFetchTimeout}}
	// The file that set each setting, a space's by "space.NAME.KEY", and each command, layout and group.
	setBy := map[string]int{}
	// once records file i setting key, what is called name, or says it is done twice: done is how, as in
	// "is set", and do as in "set it".
	once := func(key, name string, i int, done, do string) error {
		if j, ok := setBy[key]; ok && j != i && !overlays[i] {
			return fmt.Errorf("%s is %s both in %s and in %s; %s it in one", name, done, names[j], names[i], do)
		}
		setBy[key] = i
		return nil
	}
	for i, p := range parts {
		for _, c := range p.cfg.Commands {
			if err := once("commands."+c.Name, c.Name, i, "defined", "define"); err != nil {
				return Config{}, fmt.Errorf("commands: %w", err)
			}
		}
		for _, l := range p.cfg.Layouts {
			if err := once("layouts."+l.Name, l.Name, i, "defined", "define"); err != nil {
				return Config{}, fmt.Errorf("layouts: %w", err)
			}
		}
		if overlays[i] {
			cfg.Commands = upsert(cfg.Commands, p.cfg.Commands, func(c Command) string { return c.Name })
			cfg.Layouts = upsert(cfg.Layouts, p.cfg.Layouts, func(l Layout) string { return l.Name })
		} else {
			cfg.Commands = append(cfg.Commands, p.cfg.Commands...)
			cfg.Layouts = append(cfg.Layouts, p.cfg.Layouts...)
		}
		err := mergeSettings(reflect.ValueOf(&cfg).Elem(), reflect.ValueOf(p.cfg), nil, p.md, func(key string) error {
			return once(key, key, i, "set", "set")
		})
		if err != nil {
			return Config{}, err
		}
		for _, name := range slices.Sorted(maps.Keys(p.cfg.Hosts)) {
			if err := once("hosts."+name, name, i, "defined", "define"); err != nil {
				return Config{}, fmt.Errorf("hosts: %w", err)
			}
			if cfg.Hosts == nil {
				cfg.Hosts = map[string]HostSettings{}
			}
			cfg.Hosts[name] = p.cfg.Hosts[name]
		}
		for _, name := range slices.Sorted(maps.Keys(p.cfg.Space)) {
			s, from := cfg.Space[name], p.cfg.Space[name]
			for _, key := range p.spaceKeys[name] {
				if err := once("space."+name+"."+key, name+"'s "+key, i, "set", "set"); err != nil {
					return Config{}, err
				}
				dst, _ := spaceField(&s, key)
				src, _ := spaceField(&from, key)
				dst.Set(src)
			}
			if cfg.Space == nil {
				cfg.Space = map[string]SpaceSettings{}
			}
			cfg.Space[name] = s
		}
	}
	if len(cfg.Launch) == 0 {
		return Config{}, fmt.Errorf("launch cannot be empty")
	}
	if len(cfg.Keeper) > 0 {
		if len(cfg.Provider) > 0 {
			return Config{}, fmt.Errorf("keeper is provider's earlier name; set provider alone")
		}
		cfg.Provider, cfg.Keeper = cfg.Keeper, nil
	}
	if w := cfg.Sidebar.Width; w < MinSidebarWidth || w > MaxSidebarWidth {
		return Config{}, fmt.Errorf("sidebar.width is %d, it must be from %d to %d", w, MinSidebarWidth, MaxSidebarWidth)
	}
	if p := cfg.Sidebar.Popup; p != PopupOverlay && p != PopupPanel && p != PopupFloat {
		return Config{}, fmt.Errorf("sidebar.popup is %q, it must be %q, %q or %q", p, PopupOverlay, PopupPanel, PopupFloat)
	}
	if m := cfg.Sidebar.Menu; m != MenuInline && m != MenuFloat {
		return Config{}, fmt.Errorf("sidebar.menu is %q, it must be %q or %q", m, MenuInline, MenuFloat)
	}
	if err := checkTimeout("git.timeout", cfg.Git.Timeout); err != nil {
		return Config{}, err
	}
	if err := checkTimeout("git.fetch_timeout", cfg.Git.FetchTimeout); err != nil {
		return Config{}, err
	}
	if err := checkCommands(cfg.Commands); err != nil {
		return Config{}, err
	}
	if err := checkLayouts(&cfg); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

// upsert is have with each of add appended, or in place of the one in have with the same key. An
// overlay's own twice is still listed twice, for the checks to find.
func upsert[T any](have, add []T, key func(T) string) []T {
	before := have[:len(have):len(have)]
	for _, x := range add {
		if i := slices.IndexFunc(before, func(y T) bool { return key(y) == key(x) }); i >= 0 {
			have[i] = x
			continue
		}
		have = append(have, x)
	}
	return have
}

// listed are Config's keys merge lists one file's after another's, or merges by key, rather than sets.
var listed = []string{"commands", "layouts", "groups", "space", "hosts"}

// mergeSettings sets each setting of dst, a Config or a table of it at key, that md says src sets, after
// set says it can be: the keys of tables, such as sidebar.width, each a setting.
var textUnmarshaler = reflect.TypeFor[encoding.TextUnmarshaler]()

func mergeSettings(dst, src reflect.Value, key []string, md toml.MetaData, set func(key string) error) error {
	for i := range dst.NumField() {
		f := dst.Type().Field(i)
		tag := f.Tag.Get("toml")
		if tag == "" || tag == "-" || len(key) == 0 && slices.Contains(listed, tag) {
			continue
		}
		k := append(slices.Clone(key), tag)
		// A struct read from text, such as a popup size, is one setting.
		if f.Type.Kind() == reflect.Struct && !reflect.PointerTo(f.Type).Implements(textUnmarshaler) {
			if err := mergeSettings(dst.Field(i), src.Field(i), k, md, set); err != nil {
				return err
			}
			continue
		}
		if !md.IsDefined(k...) {
			continue
		}
		if err := set(strings.Join(k, ".")); err != nil {
			return err
		}
		dst.Field(i).Set(src.Field(i))
	}
	return nil
}

// checkTimeout says what is wrong with the timeout key is set to: one under a second, as a bare number,
// read as nanoseconds, gives.
func checkTimeout(key string, t time.Duration) error {
	if t < 0 || t > 0 && t < time.Second {
		return fmt.Errorf("%s is %s, it must be 0 or a second or more, written with its unit, such as \"30s\"", key, t)
	}
	return nil
}

// Tilde is path with the home directory written as ~/, the way the config can say it, or path as it is
// outside the home directory.
func Tilde(path string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return path
	}
	if rest, ok := strings.CutPrefix(path, strings.TrimSuffix(home, "/")+"/"); ok && rest != "" {
		return "~/" + rest
	}
	return path
}
