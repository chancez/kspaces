# A terminal interface for kspaces

kspaces drives kitty directly: spaces, tui and cli read `kitty.State`, built from `kitten @ ls`, and act
by building `kitten @` command lines, `launch --type=tab --cwd=... --add-to-session=...` and the like.
Rex runs kspaces today by answering those command lines as kitty would (internal/rexkitty), so Rex is
parsed back out of kitty's words. This replaces that with an interface both implement:
internal/term, with internal/kitty and internal/rex behind it.

## What kspaces asks of a terminal

From an inventory of every use of internal/kitty in spaces, tui and cli:

- Read: which sessions are open and the pane to act beside (`State.Sessions`, 20 reads), how many panes
  each has (`Windows`, 28), the session and pane the caller is in (`Current`, 29; `Home`, 20), program
  status (`Statuses`, 36), each session's tabs (`Tabs`), when each session had focus (`Focused`), and
  for capturing layouts, each tab's split tree and what runs in each pane.
- Open: switch to a session, restoring it if it has no panes (`goto_session`, 7 sites); open a tab,
  a split beside a pane, an overlay or a window, with a directory, an environment, variables, a
  command, hold, keep-focus, a tab title, a split side and size (about 15 sites building `launch`).
- Popups: a form or the picker over a pane, as an overlay, a panel or a float (about 25 `Ask*`
  wrappers through one launcher); kitty's menu float; a background kspaces; an error notice.
- Act: focus a pane; close a session, a tab or a pane; mark panes (the kept mark, the space they are
  in); move a session's panes to another session, or a pane to a tab of its own; send and read text;
  clear statuses.
- Persist: save a session to open again (kept and suspended sessions), whether one is saved, which are,
  remove and rename a saved one.

## The model

```go
package term

// ID names a pane or a tab, as its terminal does: kitty's are numbers, Rex's UUIDs. An int until step 6,
// so the steps before it change no types.
type ID string

// Snapshot is all a terminal has: its displays, each with tabs, each with panes, in order. A kitty OS
// window is a display; on Rex a session is.
type Snapshot struct {
	Displays []Display
}

type Display struct {
	Focused     bool // has the keyboard, or had it last
	Tabs        []Tab
}

type Tab struct {
	ID       ID
	Title    string
	TitleSet bool  // set rather than taken from a pane
	Active   bool
	Layout   *Split // nil but for a split layout
	Panes    []Pane
}

type Pane struct {
	ID        ID
	Session   string            // the kspaces session it is in, "" for none
	Title     string
	Cwd       string
	Program   []string          // what it was started with
	Running   []string          // what runs in its foreground
	PID       int
	Vars      map[string]string // kspaces' own: its space, the kept mark, cm's session
	Own       bool              // kspaces' own: the sidebar, a form, the picker
	Dock      bool              // the sidebar
	Active    bool              // the pane its tab would focus
	FocusedAt time.Time
	Statuses  []status.Record
}
```

`State` stays what spaces and tui read today, computed from a Snapshot by `term.StateOf(snap, self)`:
kitty's `stateFrom`, moved, reading panes rather than kitty's windows.

## The interface

```go
type Terminal interface {
	Snapshot() (Snapshot, error)
	Self() ID // the pane kspaces runs in, "" for none
	From() ID // the pane a popup is for, else Self

	Switch(session, file string) error       // show it, restoring it from file when it has no panes
	Save(sessions ...string) error           // save them to their files now
	Focus(pane ID) error
	Launch(l Launch) (ID, error)             // the new pane
	Popup(p Popup, from ID, mark string, args ...string) error // this kspaces with args
	ScreenSize(pane ID) (columns, lines int, err error)
	Background(args ...string) error
	ShowError(title, msg string) error

	CloseSession(session string) error
	CloseTab(tab ID) error
	ClosePane(pane ID) error
	MarkSession(session, key, value string) error
	MarkPane(pane ID, vars ...string) error  // KEY=VALUE, or KEY to unset
	MoveSession(from, to string) error
	MovePane(pane ID, session string) error
	DetachPane(pane ID, keepFocus bool) error

	SendText(pane ID, text string, enter bool) error
	ScreenText(pane ID) (string, error)
	ClearStatus(panes []ID, states ...string) error

	Supports(f Feature) bool                 // FloatMenu, SetLayout, ...
}

// Launch is a pane to open: in a new tab of Session, beside Anchor, over it, or on its own.
type Launch struct {
	Place     Place    // PlaceTab, PlaceSplit, PlaceOverlay, PlaceWindow
	Session   string
	Anchor    ID
	Side      Side     // SideAuto, SideRight, SideBelow, SideAfter
	Size      int      // percent of Anchor's room, 0 for half
	Cwd       string
	Vars      []string // KEY=VALUE, in order: where it is filed
	Env       []string // KEY=VALUE
	Argv      []string // nil for a shell
	Hold      bool
	KeepFocus bool
	TabTitle  string
	Via       []string // kitty's launch action, the config's launch; others ignore it
}
```

kitty's implementation is today's internal/kitty: `Launch` renders the `launch` command line that the
spaces code builds now, `cfg.Launch` and `Quote` included, and finds the new window as `liveKitty`
does. Rex's is today's internal/rexkitty without the kitty in it: `Launch` is `session.new_window`,
`new_split` or `new_layer`, `Switch` is `session.select`, `Snapshot` the Lua snapshot. The cm provider
stays as it is, kitty's concern; on Rex a cm tab is panes whose `Vars` name a cm session.

## Where Rex's state lives

Rex's server has the sessions, tabs, panes and what runs in them, whichever client made them: the Mac
app, another Mac, a phone running RexPocket, or `rex` itself. kspaces keeps no copy of them. A Snapshot
is read from the server when it is asked for, one Lua script over every session, and the daemon and the
sidebars hear of changes from the server's events (`rex events --all`), so a split made on a phone is in
the next Snapshot, and what the daemon does on a change, docking the sidebar, recording focus, a cm tab's
new pane, closing a tab left with only the sidebar, happens whichever client made it.

What Rex does not keep, kspaces keeps beside it, by block ID, in its state directory: a pane's variables
(its space and worktree, cm's session), what it was started with, its directory and environment, the cm
tabs, the session names. kspaces writes those for the panes it starts. A pane another client started has
none, and everything that reads them falls back to what Rex says: its directory from its pwd or its
process, its program from its foreground process or what it reported to start it again with. The daemon
also adopts it: a pane that appears in a session kspaces knows gets that session's space and worktree, as
one kspaces started there would.

## Order

Each step builds, passes the tests and can merge on its own.

1. Model. Add internal/term with Snapshot, State and StateOf. kitty turns `ls` into a Snapshot.
   `kitty.State` becomes an alias of `term.State`, so nothing else changes. Rex goes on answering `ls`
   until it builds its own Snapshot in step 5.
2. Acting. Add the Terminal interface, without Launch and Popup. Move the close, focus, mark, move,
   text, status and error calls in spaces, tui and cli onto it. kitty is the terminal unless one is set.
3. Launching. buildLayout, RunCommand, OpenShell, the first tab, another host's tab, follow, adopt and
   layout sync build Launch values, which kitty renders as its launch action, in one order. The tests
   that faked kitty go on asserting its words, through kitty's rendering, which has tests of its own;
   a test of what kspaces asks asserts Launch values. Switching to a session stays kitty's goto_session
   until step 4.
4. Popups and saved sessions: Popup, ScreenSize, Background, Switch and Save. A saved session is a
   file in the sessions directory on either terminal, kitty's session saver's or Rex's own, so the
   files stay spaces' to read, rename and remove, and the terminal only saves and restores them.
   kitty's menu float stays kitty's: on Rex menus are inline.
5. Rex directly. Rex implements Terminal itself, and rexkitty's kitten emulation goes, with
   kitty.UseTerminal. Done; rexkitty has since joined internal/rex, as rex.Terminal and rex.Daemon.
6. String IDs everywhere: statuses, the sidebar's zones and menus, the provider's window list. Done:
   kitty's ids are their numbers, Rex's its blocks' and windows' IDs, and Rex builds its Snapshot
   itself. The provider protocol keeps numbers for kitty's windows, see spaces.PaneID.
7. `kitty.State` callers say `term.State`, and the alias goes. Done.

## Tests

About 39 test files in spaces, tui and cli use kitty's types, 34 fake the kitten binary, and about 33
assert launch strings. Steps 2 and 3 replace the fake kitten with a fake Terminal that records what it
is asked, so a test says what kspaces asked for, not how kitty would be told.
