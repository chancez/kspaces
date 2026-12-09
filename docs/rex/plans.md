# Moving kspaces to Rex

Superseded: kspaces now runs on Rex as a second backend, see port.md. This is the research and the
plans that led there.

Research notes and plans for replacing kitty + cm + kspaces with Rex (server 0.1.0-preview.25, API
revision 24, app 1.0.1-preview.2). Rex already covers kitty (the terminal) and cm (persistent sessions,
hosts). The missing piece is kspaces: the spaces sidebar, worktree creation, PR status and the status
panel.

Sources: research/docs.md (Rex docs and the local API, read in full), research/awesome-rex.md (how 31
third-party Rex projects hook in), and hands-on tests against the local server.

## What Rex gives us, and what it does not

Has:

- A control API for everything in the session model: create sessions with a layout tree, split, float,
  move blocks between tabs, swap, resize, label sessions/tabs/blocks, order sessions (`rex api list`).
- An event stream of every session (`rex events --all --json`, `rex do --all` with `rex.on`, or the
  WebSocket API): tab switches, windows and blocks opening and closing, labels, pwd, title, process, and
  program status.
- `init.lua` actions: palette entries, key bindings, `rex.ui.pick`/`rex.ui.input` prompts (up to 2000
  items, 16 icons, subtitle and detail), `rex.exec` to run a program, `rex.client.queue("session.select")`.
- Program status (OSC 7501: idle/working/done/blocked/error). Rex draws it on tabs, in the session picker,
  in the Activity sidebar view, on the dock badge, and as notifications. This covers most of the kspaces
  STATUS panel natively, provided agents emit it.
- A native sidebar of sessions and their tabs, with collapse and expand.
- Remote Control: `rex -C APP do session.select` works from any process. It is on here.

Does not have:

- No custom sidebar rows, badges, colors or icons. Session labels (128 chars) are the only text we
  control there.
- No docked or pinned panes, and no HTML/web/markdown block types. Terminal is the only UI we can draw.
- No metadata on sessions, windows or blocks. Schemas are `additionalProperties: false`.
- No event or query for which session the app is showing.
- No API to set a block's program status. Only the program on its tty can.
- `move_block` only anchors on a block, not a split. `new_split` can anchor on a split.
- `rex.on` does not fire in init.lua. Event handling needs a long-running process.

## Mapping kspaces onto Rex

| kspaces | Rex |
| --- | --- |
| space (repo) | group of sessions, by label prefix and session order |
| worktree's kitty session (`SPACE@DIR`) | a Rex session labeled `SPACE@DIR ...` |
| tab | window (tab) |
| provider (cm) | gone: Rex sessions persist, and hosts are native |
| sidebar | a terminal block docked in each session (plan B) or labels alone (plan A) |
| STATUS panel | Rex's Activity view, or the sidebar's own list (both from OSC 7501) |
| new worktree / PR / issue forms | palette actions with `rex.ui` prompts, or the sidebar's forms |
| layouts (`[[layouts]]`) | `session.create` `initial_windows` layout trees (split + ratio) |
| `[[commands]]` | `rex.action`s that call kspaces |
| remote hosts | `rex -S HOST` for sessions there; the kspaces server over ssh stays as-is |

The kspaces server (internal/server, spaces.LocalHost) is terminal-neutral. It already gives spaces,
worktrees, groups, pending ops, git status and PRs (gitstate.Watcher + gh), and it creates and removes
worktrees. Every plan below keeps it.

## Plans

### A. Native only: labels and palette, no sidebar

- A daemon labels each worktree's session with its git and PR state (`kspaces@topic #812 ok *3+1`) and
  orders sessions so each space's sessions sit together in sidebar order.
- Palette actions: open worktree (pick from every space's worktrees), new worktree (pick space, type
  branch), new from PR/issue, remove worktree, refresh.
- Status: agents emit OSC 7501 (Claude Code hooks, cm's existing status reporting). Rex's Activity view
  is the status panel.

Cost: small. Lua plus a thin kspaces CLI (`kspaces rex ls/open/new`). Robust, because it uses only public
APIs and creates no fake panes.
Loses: the tree, grouping headers, folded spaces, closed worktrees shown beside open ones (they only
show in the picker), mouse menus.

### B. A + a sidebar pane kept docked in each session (prototype built)

Same as A, plus the kspaces sidebar TUI runs as a terminal block on the left of the session's active
tab. The daemon moves it into whichever tab becomes active:

- One tab: `session.move_block` beside its only block.
- Several panes: `move_block` cannot anchor on a split, so a placeholder block is split off beside the
  root split (`new_split` with `anchor_id` = root split ID), then `swap_blocks(sidebar, placeholder)`,
  then the placeholder is closed. That closes the gap where the sidebar was. Tested: full height, the
  process survives, and focus does not move.
- When the sidebar's tab is closed, its process dies with it. The daemon sees `block_closed` and starts a
  new one in the active tab (tested).
- Width: Rex ratios are fractions, so the dock measures a block's columns and its rect width, works out
  the window's columns, and resizes to N columns.

Cost: medium. One sidebar process per session, all served by the one kspaces server.
Hacks: it is an ordinary pane, so focus movement (`cmd+h`), zoom, "close other panes" and pane balance
all see it. Moving it on every tab switch causes a visible reflow. The sidebar re-reads on events, so
each session's copy is consistent.

### C. A + a floating drawer

The sidebar is a floating layer (`session.new_layer`, bounds `[0, 0, 0.22, 1]`), toggled by a key
(`set_layer_state` minimized/normal). Layers are per tab, so a drawer is made in a tab when first
toggled there, or moved there.

Better than B: the tiled layout is untouched, focus moves are unaffected, and there is no reflow.
Worse: it covers content while shown and is not always visible, so it acts more like the kspaces picker
than a sidebar. Notes from rexuikit: pass a `size` and `disown_block`, or it starts at 80x24.

### D. Out of the app

The sidebar runs outside Rex's window: a small native macOS window docked next to Rex (rex-orb draws an
overlay this way), or a web page as a Rex WebSocket client (Settings > Developer > Web Client Origins).
It talks to the same API and selects sessions with Remote Control.
Most freedom (real UI, one process, no fake panes) and most work. A native window also has to follow
Rex's window around.

Rejected: patching the app (rexui injects a dylib into a re-signed Rex). It breaks on every update.

### Recommendation

Start with A+B. A is useful on its own, and B can be turned off (`daemon --no-dock`)
without losing A. Keep C in mind for anyone who dislikes the pane hacks. Ask upstream for the pieces
that would make B unnecessary (below).

Build it in this repo, not a new one. Everything reusable is under `internal/` (server, spaces data,
git, gh, gitstate, config, tui/look, the forms), which another module cannot import. A fork that adds
`internal/rex` + `internal/rexspaces` and drops kitty packages as they stop mattering keeps the server,
its protocol, and the remote-host support intact.

## Implementation details for a real version

- Transport: every `rex` CLI call is a new client (each shows up as `client_joined` on every event
  stream). Use the WebSocket API (`/api/control`, `rex.control.v1`, see rexuikit and ah in
  research/awesome-rex.md) for one connection per process, with `session.attach_all` for events.
- Mapping sessions to worktrees: the store, then label, then the pwd of a session's terminals
  (`pwd_changed` events, `pwd` method) to adopt sessions made by hand.
- Sidebar visuals: reuse tui/look (theme, glyphs, rows, git pieces) and tui/interact (keys, actions)
  instead of the prototype's plain lipgloss. Rows from spaces.BuildRows need a terminal-neutral State
  in place of kitty.State. kitty.State is threaded through spaces, tui and cli, and cutting it there is
  the bulk of a port.
- Forms (new worktree from branch/PR/issue, remove worktree, cleanup): either the existing bubbletea
  forms, run in a floating layer (`new_layer` with focus) as kspaces runs them in kitty overlays today,
  or `rex.ui` prompts in Lua for the simple ones. The floating layer keeps all the existing form code.
- Layouts: translate `[[layouts]]` panes (split/of/size) to a Rex layout tree for `session.create`.
- Close/suspend/remove: `session.destroy` replaces kitty close plus the cm provider's fate. Rex keeps
  sessions across app restarts on its own, and OSC 7577 records let programs resume.
- Remote hosts: a space on another host gets its session on that host's Rex server (`rex -S HOST` /
  `rex.server(label)`). The app shows hosts' sessions already. The kspaces server's ssh proxy keeps
  giving their git and PR state.
- Status: Rex's program status replaces kitty's `program_status` user vars. Clearing a done/error
  record needs the program on that tty (`state=clear`). There is no API, so "clear" in the sidebar
  can only hide a record locally.
- The daemon's lifetime: started by `open`/`sidebar` (flock'd, one per host). For production, a
  launchd agent, or `rex.exec.start{..., detach=true}` from an action.
- Hiding the sidebar: `detach_block` keeps the process, and `move_block` brings it back (rex-info does
  this). The daemon needs a "hidden" flag so it does not re-dock.

## Asks for Rex upstream

1. A docked panel API: a block pinned to a window edge with a fixed column width, outside the tiled
   layout. This would remove the whole B hack.
2. Custom sidebar content: per-session subtitle/badge/color, or user rows.
3. Key/value metadata on sessions (worktree path, space ID).
4. A read and an event for the session the app is showing.
5. `move_block` anchored on a split, the way `new_split` already allows.
6. Setting a block's program status through the API (for daemons that watch, not run, the program).
