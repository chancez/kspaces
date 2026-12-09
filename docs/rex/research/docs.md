# Rex research: docs and local install

Goal: replace kitty + kspaces (sidebar TUI of "spaces" grouped per repo/host,
tabs, git/PR status, worktree creation, status panel) with Rex.

Sources: https://www.superlogical.com/rex/docs/llms-full.txt (all pages; the
index is llms.txt), search.json, and the local install. Read-only; no config
reloaded, no sessions created or closed.




## Local install

- CLI: `/Users/chancez/Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex`
- `rex 0.1.0-preview.25`, commit b070aae, built 2026-11-25, API revision 24 (supports 0 to 24).
- App client: `Rex 1.0.1-preview.2`, label `chance-work-mbp`, kind `app`.
- Config: `~/.config/rex/init.lua` -> symlink to `~/.dotfiles/rex/.config/rex/init.lua`
  (plus `.luarc.json` declaring global `rex`, and a `themes` dir).
  Location rule: `$XDG_CONFIG_HOME/rex/init.lua`, else `~/.config/rex/init.lua`;
  `REX_CONFIG` overrides but must be in the server's environment.
- `rex config check` on disk: 42 bindings, 1 mode, 2 actions (`focus_recent`,
  `navigate_toggle`). But `rex keymap` and `rex actions` show the running
  server loaded an older version (line numbers differ, no custom actions
  listed). A `rex config reload` is pending. Rex does not watch the file.
- Sessions now: `work`, `rex-kspaces-migration`.
- The app attaches to every session (`client.inspect` -> `session_ids` lists
  both), so attachment does not reveal which session is on screen.
- Env in every Rex terminal: `REX_BLOCK`, `REX_SERVER`, `REX_BIN_DIR`, and
  `REX_SESSION` (the session a program started in). `BROWSER=rex-open`.

### Block types (`rex block types --json`)

Only four creators. There is no web, HTML, markdown, or custom-UI block.

| Creator | Flavors | Notes |
| --- | --- | --- |
| `com.superlogical.terminal` | `com.superlogical.terminal.shell` | Options: `shell`, `command`, `args`, `login`, `interactive`, `cwd`, `path_prepend`, `size`, `theme` (`foreground`, `background`, `cursor`, `palette`), `initial_input`, `exit` (`on_completion`, `quick_exit_threshold_ms`). |
| `com.superlogical.fs` | `com.superlogical.fs.fs` | Upload/download tar streams. |
| `com.superlogical.onboarding` | `com.superlogical.onboarding.onboarding` | Built-in walkthrough, drawn by the client. Not customizable. |
| `com.superlogical.tunnel` | `.dial`, `.listen` | Port forwards. |

Terminal events: `bell`, `child_exited`, `clipboard_written`,
`desktop_notification`, `ports_changed`, `process_changed`,
`program_resume_changed`, `program_status_changed`, `program_status_removed`,
`progress_report`, `pwd_changed`, `selection_copied`, `size_changed`,
`title_changed`, `url_clicked`.

Terminal methods: `blob_read`, `clear`, `clipboard_read`, `download_begin`,
`format`, `input`, `input_mode`, `list_dir`, `modes`, `ports`, `process`,
`program_resume_records`, `program_status`, `pwd`, `reset`, `resize`,
`set_theme`, `size`, `title`, `upload_begin`, `write`.

`write`/`input` type into the program's stdin. There is no method that
injects output into a terminal, and no method to set a block's program status
from outside.

### Server API (`rex api list`)

block.close, block.event, block.method, block_creator.list, client.action,
client.inspect, client.key, client.keymap, client.list, client.perform,
client.reply, client.set_label, client.set_script, client.undo_close,
data.connect, focus_history.reverse, help.all, hosts.list, hosts.put,
hosts.remove, server.apple.*, server.config_reload, server.status,
server.stop, server.tailscale.*, server.version, server.whoami,
session.attach, session.attach_all, session.bootstrap, session.close_layer,
session.close_window, session.create, session.describe_block,
session.destroy, session.detach, session.detach_block, session.disown_block,
session.float_block, session.focus_block, session.focus_direction,
session.focus_next_pane, session.focus_next_window,
session.focus_previous_pane, session.focus_previous_window,
session.focus_window, session.help, session.list, session.list_blocks,
session.list_clients, session.lower_layer, session.move, session.move_block,
session.move_window, session.new_block, session.new_layer,
session.new_split, session.new_window, session.own_block,
session.raise_layer, session.resize_layer, session.resize_pane,
session.set_block_label, session.set_label, session.set_layer_state,
session.set_window_label, session.swap_blocks, session.transfer_window,
session.view, session.zoom_block, target.complete, target.resolve.

Schemas that matter:

- `session.create` input: `label` (<=128 chars), `initial_windows`
  (`[{window_label, layout}]`), `idempotency_key`. Nothing else: no
  metadata, icon, color, cwd, or host grouping field.
- `session.view` output: `session_id`, `label`, `revision`,
  `active_window_id`, `windows[]` with `window_id`, `label`,
  `focused_block_id`, `zoomed_block_id`, `tiled_zoomed_block_id`, `layers[]`
  (`layer_id`, `kind` tiled|floating, `bounds`, `state`, `layout` tree with
  `rect`, `split{split_id,direction,ratio,before,after}`, `blocks[]` with
  `block_id`, `creator_name`, `flavor`, `host_id`, `label`, `owner`).
  `additionalProperties: false` everywhere. No user metadata.
- `session.list` returns only `session_id` and `label`.
- `focus_history.reverse` MOVES focus (not a read-only query). There is no
  read-only "which session is the app showing" call.
- `hosts.put` stores unknown host fields verbatim ("including fields it
  doesn't know"), and has an `icon` field. Only hosts, not sessions.
- `client.set_script {scripts:[{name, source}]}`: a client (the app, or a
  custom client) can load its own Lua scripts that apply in every session
  it's attached to. Load must finish in 5 s.

## Configuration (init.lua)

- Lua 5.1, full stdlib incl. `io`, `os`, `require`; `io.popen` and
  `os.execute` raise. Use `rex.exec`.
- Read by the server; `rex config reload` (local only) applies it, clients
  refetch the keymap. Syntax error on reload keeps last good config.
- Load-time runs top to bottom; API calls (`rex.session.*`, `rex.call`) fail
  at load (no client). They work later inside actions and key functions.
- Module-level locals persist between action invocations until the next
  reload (the existing `focus_recent` relies on this).
- `rex.set(key, value)`: settings are only resume rules today; "a future
  version of Rex will use this same interface for all of its general
  settings". UI settings (sidebar, tabs, notifications) are client actions
  `client.setting.*`, not `rex.set`.
- `rex.on` in init.lua is a warning and never fires. Events need a
  `rex do` script.

Where each function works (from the Lua reference):

| Function | Config load | Config later | Script load | Script later |
| --- | --- | --- | --- | --- |
| `rex.bind`, `rex.unbind` | Yes | Functions only | No effect | No effect |
| `rex.action` | Yes | Error | Yes | Error |
| `rex.host`, `rex.set` | Yes | Error | No effect | Error |
| `rex.on` | Warning | Error | Yes | Error |
| `rex.call`, `rex.session.*`, `rex.block*` | Fails | Yes | Yes | Yes |
| `rex.client.queue` | Error | Actions only | Yes | Yes |
| `rex.ui.*` | Fails | Actions only | No effect | No effect |
| `rex.exec`, `rex.exec.start` | Yes | Yes | Yes | Yes |
| `rex.exec.session` | Fails | Yes | Yes | Yes |
| `rex.sleep`, `rex.wait`, `rex.stop`, `rex.after`, `rex.every` | Missing | Missing | Yes | Yes |

Rex for Mac runs every action from its bundled local server's init.lua on
the Mac, even when the focused session is on a remote host. `rex.exec` runs
on the Mac; `rex.exec.session(argv, {block=ctx.block_id})` runs on the
session's host in a hidden terminal (about 70 ms locally, default timeout
10 s, returns `{code, output, timed_out, truncated, ok}`).

## Keys, sequences, modes

```lua
rex.bind(key, action[, args])          -- "cmd+d", "ctrl+b>c", "resize/left"
rex.bind(key, function(ctx, ev) ... return true end)  -- not in a mode
rex.unbind(key[, target]); rex.unbind{ mode = "resize" }; rex.unbind(binding)
rex.mode(name, { exclusive = true })
rex.bindings{ key=, mode=, action= }; rex.modes()
```

- Modes: `client.mode.enter {name, once}`, `client.mode.exit`,
  `client.mode.exit_all`. Escape leaves a mode. Mode bindings must name an
  action (wrap Lua in `rex.action`).
- Priority: client defaults < init.lua < shortcuts set in the app.
- A function binding has no name, no palette entry, cannot prompt
  (`rex.ui.*` fails there). Use an action for anything with UI.
- Function bindings must finish in 5 s; actions get 30 s (time waiting on a
  prompt is not counted).

## Custom actions

```lua
rex.action{
  name = "new_worktree",          -- [a-z0-9_], no dots
  title = "Space: New Worktree...",
  description = "...", category = "Spaces", keywords = "git worktree",
  args = { repo = "string?", branch = "string?" },  -- or a JSON Schema table
  repeats = false,
  run = function(ctx, args) ... return result end,
}
```

- `ctx`: `session_id`, `block_id`, `client_id`, `origin`
  (key|palette|api|script), `server`.
- Shows in the command palette (Cmd+Shift+P) under `category`, bindable,
  runnable with `rex do new_worktree repo=...` (prints JSON result).
- `rex.invoke(name, args)` calls another config action (no prompts there).
- `rex.client.queue(name, args)` makes the calling app perform its own
  action after `run` returns, e.g. `"session.select", {session_id=...}`,
  `"client.sidebar.toggle"`, `"pane.zoom"`. From the CLI the app must have
  Remote Control on.
- `rex do ~/.config/rex/init.lua --action NAME k=v` tries an action without
  reloading.

## Custom UI (the only UI hook)

Prompts open in the command palette, only from inside an action's `run`
(not key functions, not `rex.on` handlers, not `pcall`, not `rex.invoke`).

```lua
local text, why, detail = rex.ui.input{ title=, placeholder=, value=, confirm=, timeout= }
local id, why = rex.ui.pick{
  title = "Open space", placeholder = "Filter",
  items = {  -- <= 2000; strings or tables
    { id = "/src/kspaces", title = "kspaces", subtitle = "~/src/kspaces",
      icon = "branch", detail = "PR #12 open" },
  },
  multiple = false,    -- true -> list of ids, `selected` per item
  allow_other = false, -- true -> { text = "..." } when typed text is chosen
}
```

- Icons: `document`, `folder`, `branch`, `terminal`, `code`, `server`,
  `database`, `package`, `globe`, `link`, `person`, `tag`, `clock`, `star`,
  `gear`, `plus`.
- No-answer reasons: `cancelled`, `timeout`, `no_client`, `unsupported`,
  `busy`, `failed`.
- Every connected app is asked; first answer wins.
- Wire level: apps get `client_prompt_requested`, answer with `client.reply`.

## Lua scripts (`rex do`)

```sh
rex do ./script.lua k=v          # file (ends .lua or has a slash)
rex do -e 'return rex.call("session.list")'
rex do - < script.lua
rex do NAME k=v                  # config action, client action (dotted, -C), block method
flags: --args JSON|@FILE|-, -s, -b, --origin, -a/--action, --all, --for DUR, --fail-fast, --json, --timeout
```

- Values: `rex.args`, `rex.session_id`, `rex.block_id`, `rex.client_id`.
- `rex.call(method, args)` (fills nothing), `rex.session.<method>{}` (fills
  `session_id`), `rex.block(target[, creator])` handle with `b:method{}`,
  `b:close()`, `b:event(ev)`, `b.id`, `b.session_id`.
- `rex.layout.block{flavor, options}`, `rex.layout.horizontal(ratio, a, b)`,
  `rex.layout.vertical(ratio, a, b)`.
- `rex.wait(event, filter, timeout)`, `rex.sleep`, `rex.every(s, fn)`,
  `rex.after(s, fn)` (timer `t:cancel()`, `t:active()`), max 1024 timers.
- `rex.exec(argv, {cwd, env, clear_env, stdin, timeout, stdout, stderr})` ->
  `{code, signal, stdout, stderr, timed_out, ok}`;
  `rex.exec.start(argv, {stdout=fn, stdin=true, detach=true})` -> handle
  `h:wait()`, `h:write()`, `h:kill()`, `h.pid`.
- `rex.json.encode(v, {indent=true})`, `rex.json.decode(s)`, `rex.log(level, msg)`.
- `rex.servers()`, `rex.server(label)` -> same `session/block/call` API on
  another host.
- `rex.ui.*` in a script always returns `nil, "unsupported"`.

## Events

`rex.on(name, function(ctx, ev) ... end)` keeps the script alive.
Scope: the script's session by default; `--all` hears every session,
including later ones, plus server events. `rex.session.attach/detach` change
scope at runtime. Handlers run one at a time; errors are printed and the
script continues (unless `--fail-fast`).

Session events: `window_created`, `window_closed`, `window_label_changed`,
`active_window_changed {window_id}`, `block_created`, `block_closed {reason}`,
`block_owner_changed`, `session_label_changed`, `session_view_changed
{revision}`, `client_connected`, `client_disconnected`,
`client_connection_changed`, `creator_changed`.

Server events (need `--all`): `session_created {session}`,
`session_destroyed {session_id}`, `session_moved`, `client_joined`,
`client_left`, `client_changed`, `keymap_changed`, `hosts_changed`,
`tailscale_status_changed`.

Terminal events: see block types above; `pwd_changed` gives a `file://host/path`
URL, `program_status_changed {id, record, reason}`, `title_changed {title}`.

From any language: `rex events [-s S | --all] --json` (NDJSON, session
events wrapped in `session_event`, terminal events in `block_event`), or the
WebSocket API with `session.attach_all {event_scope: "all"}`.

Missing: no event for "the app switched to session X" or "client focus
changed". `active_window_changed` covers tab switches inside a session only.
`block_owner_changed` and `size_changed` are not focus signals.

## Program Status Protocol (OSC 7501)

```
ESC ] 7501 ; state=working:app=claude-code:msg=<base64> ESC \
states: idle | working | done | blocked | error | clear
keys: state (req), id (path a/b), kind (permission|question|auth, blocked only),
      progress 0-100, app [A-Za-z0-9_.+-]{1,32}, title (base64), msg (base64)
query: ESC ] 7501 ; ? ESC \
```

- Each report replaces its record. `working`/`blocked` drop at process exit
  or next OSC 133 A prompt; `done`/`error` survive.
- In Rex: tab headers of unfocused tabs show a spinner or blocked symbols;
  sessions with done/blocked work get an indicator in the session picker;
  Activity sidebar view (`client.sidebar.activity.*`, `pane.view_activity`),
  dock badge, system notifications, sounds; Lua gets
  `terminal.program_status_changed`. Read back with the terminal
  `program_status` method.
- Only a program writing to that terminal's tty can set it. No API sets it.
- The fixed state set is all it carries. Git branch or PR state cannot be
  shown through it except as `msg` text.

Shell helper from the docs:

```sh
status() {
  printf '\e]7501;state=%s:msg=%s\e\\' "$1" "$(printf '%s' "$2" | base64 | tr -d '\n')"
}
```

## Native sidebar and UI knobs (client actions, Mac)

- `client.sidebar.toggle` (cmd+/), `client.sidebar.activity.toggle` (cmd+.),
  `client.sidebar.activity.by_session`, `client.sidebar.activity.by_priority`,
  `client.sidebar.filter.focus` (alt+cmd+f, "Focus Tab Filter").
- Sessions in the sidebar: `session.collapse|expand|collapse_others
  {session_id}`, `session.select {session_id, window_id}`, `session.next`,
  `session.previous`, `session.switch` (picker), `session.new.on_host`.
  Order is server-side: `session.move` / `rex session move`.
- Tabs: `client.tab.*` incl. `client.tab.mute {muted, window_id}`,
  `client.tab.unread {block_id, unread}`.
- Settings via actions: `client.setting.interface.toolbar.layout`
  (above|left|right; left/right = vertical tabs in sidebar),
  `client.setting.interface.window.sidebar_text_size`,
  `client.setting.interface.tabs.color`, `...tabs.count`,
  `client.setting.terminal.titles.prefer_generated`,
  `client.setting.notifications.activity.*`.
- What the sidebar shows: session labels and tab titles, tab icons per
  pane, activity indicators. Content is fixed: no custom rows, badges,
  colors, icons, or text beyond labels/titles. Hosts may carry an `icon`
  (Rex does not interpret it). Whether a tab shows the window label or the
  terminal title (OSC 2) is not documented, and I did not check it.
- Developer settings: "Local API URL", "Web Client Origins" (browser
  origins allowed to open Rex WebSocket streams). A web page can therefore be
  a Rex client, but it runs in a browser, not inside Rex.

## Floating panes and layouts

- `session.new_layer {window_id?, bounds=[x,y,w,h] fractions, layout, focus}`,
  `session.float_block {block_id, bounds}`, `session.resize_layer`,
  `session.set_layer_state {state=normal|minimized, focus}`,
  `raise_layer`/`lower_layer`, `close_layer`. Layers float over the tiled
  layout (they cover content, they do not reserve space). Minimized layers
  line up in a corner as capsules.
- `session.new_split {anchor_id (block or split id), direction, side=before|after, ratio, layout, focus}`.
  Anchoring the top split of a tiled layer spans the whole window height.
- `session.move_block {block_id, anchor_block_id, direction, side, ratio}`
  works across windows in one session, and places detached blocks.
  `session.detach_block` keeps a block alive out of any window.
  `session.transfer_window` moves a window between sessions; there is no
  cross-session block move.
- `session.resize_pane {direction, before_block_id, after_block_id, ratio}`.
- No pinned/docked pane concept. Ratios are fractions, so a "narrow" split
  scales with window width rather than staying N columns.
- Quick Terminal (`client.quick_terminal.toggle`) is a global dropdown
  terminal, host configurable.

## Labels and metadata

- Session label: `session.set_label`, <=128 chars, no control chars, event
  `session_label_changed`. Empty restores the server's random label.
- Window label: `session.set_window_label` (<=128). Block label:
  `session.set_block_label` (<=128). Client label: `client.set_label` (<=64).
- No key/value metadata on sessions, windows, or blocks. Every schema is
  `additionalProperties: false`.
- Workarounds: encode data in labels; keep a side file keyed by `session_id`
  (IDs never change or get reused); module-level Lua tables in init.lua
  (lost on reload); `REX_SESSION`/`REX_BLOCK` env in programs; `--env NAME`
  on `rex new/run/split` saves env with the terminal.

## Hosts

```lua
rex.host{ label = "studio", endpoints = { "ssh://me@studio", "https://studio.tailnet.ts.net" }, id = "...", icon = "server" }
```

CLI `rex hosts add|edit|remove|check|list`; `-S label` targets a host;
`rex.server(label)` in Lua. Addresses: `ssh://[USER@]HOST[:PORT][/SOCKET]`,
https (Tailscale), unix sockets. `rex hosts` is CLI-only today and does not
sync to the GUI.

## Assessment for the kspaces use cases

(a) Persistent narrow sidebar pane on the left of every tab.
Possible as a hack, not native. A long-running `rex do --all sidebar.lua`
can handle `window_created` and call
`rex.session.new_split{anchor_id=<top split or sole block>, direction="horizontal", side="before", ratio=0.15, focus=false, layout=rex.layout.block{flavor="com.superlogical.terminal.shell", options={command={"kspaces","sidebar"}}}}`.
Alternative: one sidebar block per session, moved into the active window
on `active_window_changed` with `session.move_block` (works across windows,
not across sessions). Downsides: it is an ordinary pane. Focus navigation,
`pane.balance`, autobalance, zoom, close-other-panes, and pane counts all see
it. The ratio is a fraction, not a fixed width. A floating layer
(`new_layer`, bounds `[0,0,0.18,1]`) covers content instead of reserving
space. No dock or pin API.

(b) Per-session status in the native sidebar.
Partly possible. Rex draws program status (OSC 7501) on tabs and in the
session picker. Only a program writing to its own terminal can set it, with
the fixed states idle/working/done/blocked/error. That covers agent
busy/idle if the agent or a hook emits OSC 7501 to the tty. Git branch and
PR state can only go in label text: a daemon rewrites
`session.set_label` / `session.set_window_label` (128 chars). No custom
badges, colors, or icons per session or tab.

(c) Custom picker or palette entry to create a worktree session.
Fully possible. A `rex.action` with `category`, then
`rex.ui.pick` (repos, icon `folder`/`branch`, `detail` text) and
`rex.ui.input` (branch name), then `rex.exec{"git","worktree","add",...}`
(or `rex.exec.session` for remote hosts), then
`rex.call("session.create", {label=..., initial_windows={{window_label=..., layout={block={flavor="com.superlogical.terminal.shell", options={cwd=path}}}}}})`,
then `rex.client.queue("session.select", {session_id=id})`. It shows in the
palette and can be bound to a key. Limits: 30 s per action outside prompt
time, `rex.ui` is unavailable from key functions and handlers, and items are
capped at 2000.

(d) Reacting to events.
Possible from an external process: `rex do --all script.lua` with `rex.on`,
`rex events --all --json`, or the WebSocket API
(`session.attach_all{event_scope="all"}`). Covers session created and
destroyed, window and block lifecycle, label changes, active tab within a
session, pwd/title/process/program status. Not possible in init.lua, so a
daemon must be started somehow (launchd, a pane, or an action using
`rex.exec.start{..., detach=true}`). Gap: no event or query for which
session the app is showing; `focus_history.reverse` moves focus, so it is
not a read.

(e) Custom metadata on sessions.
Not supported. There are only labels. Use a side store keyed by the
immutable `session_id` (JSON file via Lua `io` or the kspaces daemon), or
encode it in labels.

Other gaps: no custom UI beyond palette prompts; no HTML/web/markdown
blocks; no custom sidebar rows; `rex.set` covers only resume rules today;
config needs a manual `rex config reload` (the running server is behind the
on-disk init.lua right now).
