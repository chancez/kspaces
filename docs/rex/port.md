# Porting kspaces to Rex

kspaces runs on both kitty and Rex. The terminal is picked at start: Rex when the process runs in a Rex
terminal (`REX_BLOCK`) or `KSPACES_TERMINAL=rex`, else kitty.

## The seam

Everything kspaces asks of kitty goes through `kitty.kitten`, a `kitten @` command line: `ls`, `action
launch ...`, `action goto_session FILE`, `focus-window`, `close-window`, `set-user-vars`, `get-text`,
`send-text`, and so on. The rest of kspaces (spaces, tui, cli) reads `kitty.State`, worked out from
`ls`, and builds `launch` command lines.

So Rex stands in for kitty at that one call. `internal/rexkitty` answers the `kitten @` commands kspaces
sends, in kitty's terms, from Rex's sessions:

| kitty | Rex |
| --- | --- |
| OS window | session |
| tab | window (tab) |
| window, by int id | block, its id a hash of the block's UUID |
| session name | the session's kspaces name, from a store of session ID to name, else its label |
| user variables | a store of block ID to variables; a block labeled kspaces is the sidebar's dock |
| `last_focused_at` | focus times the daemon records from Rex's events |
| `program_status` | the terminal's program status (the same OSC 7501 records) |
| splits layout | Rex's split tree, as kitty's `layout_state.pairs` |
| dock (sidebar) | a block the daemon keeps on the left of each tab |
| overlay, os-panel, float | a floating layer over the tab |
| background process | a detached process |

`ls` is one `rex do` Lua script that reads every session's view and each terminal's pwd, title, process
and program status inside the server: one call, tens of milliseconds.

What the rest of kspaces needs to know of Rex is small: the sidebar listens to Rex's events rather than
kitty's watcher, kitty's glue (kitty.conf, kittens) is not installed or checked, and the float menu and
session files are kitty's alone.

## Trying it

```sh
mise run install     # the same binary runs on kitty; init.lua runs kspaces from PATH
```

Add to `~/.config/rex/init.lua`, then `rex config reload`:

```lua
dofile(os.getenv("HOME") .. "/projects/kspaces/docs/rex/init.lua")
```

That starts `kspaces rex daemon --all`, which docks the sidebar in every session, and defines an action
for each of kitty.conf's kspaces_* actions, by the same name. Bind them in your own init.lua, after the
dofile, as kitty.conf's maps do:

```lua
rex.bind("f3", "kspaces_focus")
rex.bind("f4", "kspaces_toggle")
rex.bind("cmd+shift+p", "kspaces_pick")
rex.bind("cmd+alt+j", "kspaces_key", { key = "j" })
```

Switching the app to a session needs Remote Control on in Rex's settings. Open a worktree from the
sidebar, the picker, or `kspaces open PATH` in any Rex pane.

Installing kspaces again is all an update takes: the daemon sees its binary replaced, closes the
sidebars, which run the old one, and runs the new one in its place, which docks new sidebars.

`KSPACES_REX_NOSHOW=1` keeps kspaces from switching the app, for trying it beside your own sessions.

## What runs on Rex

Checked end to end against a live server, with a config and state of their own:

- The sidebar, docked in each tab, started again when it is closed, hidden and shown with toggle; its
  STATUS panel from Rex's program status. Each tab has its own, so switching tabs moves nothing, which
  would have Rex's Autobalance Splits even the tab out each time; a new tab's is evened out once, then
  sized.
- Opening a worktree: a session with the default layout's tabs and splits, titles, each pane's
  command and KSPACES_* environment.
- The forms and the picker, in a floating layer over the pane they are for: a new worktree from the
  form creates it through the kspaces server and opens its session with its layout.
- Commands opening in a tab, a split, an overlay or a window (a tab on Rex).
- Suspend and resume: the session's layout, each pane's directory, environment and program, and what a
  program reported to start it again with (OSC 7577), such as `claude --resume ID`.
- Removing a worktree, which closes its session first.

## Not like kitty

- Rex does not say which session the app shows. The session of the process asking (`REX_BLOCK`) stands
  in for kitty's focused OS window: the sidebar's own, the pane a command runs in, or for an init.lua
  action the focused pane (`kspaces rex run --from`).
- Switching the app to a session needs Remote Control on in the app.
- No environment for a block: `--env` wraps the program in `env K=V`.
- Session files only exist for sessions kspaces keeps (close, suspend), not for every open session:
  Rex keeps its sessions itself.
- The cm provider is not used. Rex keeps sessions running, and suspend keeps programs through OSC 7577.
- A program that reports a resume command Rex does not trust is typed at the prompt on resume, not run.
- The sidebar is an ordinary pane: focus moves, zoom and balancing see it. Its width is set in columns
  from the window's size when a tab is first docked, as Rex lays out by fractions.
- Clearing a program status from the sidebar does nothing: only the program can clear it.
- The float menu ([sidebar] menu = float) is kitty's; on Rex menus are inline.
- Another host's copy runs `ssh -t HOST` in a local tab, not a session on the host's Rex server. Splits
  in it are local shells, where kitty's ssh kitten made them on the host too.

## kitty and Rex at once

Both can run kspaces on one host at the same time. They share the kspaces server, its spaces, git and
PR state, pending marks and the sidebar's settings. The server is neither's: it starts without either's
variables and reads the config as kitty's config file says, and each terminal's kspaces reads what it
serves for itself. Rex's kspaces never asks the provider anything.

A session is either's at a time, see internal/owners:

- Opening a session claims it for the terminal that opens it, in owners.json in kspaces' state
  directory. Rex's daemon says there what Rex has of each session.
- A tab in Rex is a cm tab or a Rex tab. Opening on Rex a session kitty has open, or saved with cm
  sessions cm still has, opens kitty's tabs as cm tabs: laid out as kitty's splits, each pane running
  `cm-attach` on the cm session its window showed, labeled with that session's title. A pane added to a
  cm tab is a new cm session. Any other tab is a Rex tab.
- kitty gives up a session Rex claimed and holds: its windows close as kspaces' close does, keeping its
  file and the cm sessions. Closing a cm tab in Rex leaves its cm sessions running too.
- Opening in kitty a session Rex has only cm tabs of claims it back: Rex closes those tabs, and kitty
  opens its file, its windows attaching to the cm sessions again.
- kitty does not open a session Rex has a Rex tab of, and its sidebar marks the sessions Rex has.

## Next

- Talk to Rex over its WebSocket API rather than a `rex` process per call: every call is a client
  joining and leaving, which every event stream sees.
- Another host's copy as a session on that host's Rex server, which the app shows beside this one's.
- Label sessions in Rex's own sidebar with what git and gh say of their worktrees.
