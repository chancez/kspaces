# awesome-rex review: techniques relevant to porting kspaces to Rex

Source list: https://github.com/beejmaxx/awesome-rex (README only; clones of
linked repos in /tmp/awesome-rex-src/<repo>, read only, nothing executed).

Projects reviewed in depth (31):
- Sidebars/panels: irfn/rex-agents, alecharmon/rex-orb, anthonymq/pokemon-rex,
  AlbertoBarrago/rex-info, almonk/rexpad, travelingflwr/rex-tree,
  nchandar/rex-agent-status, vanducng/rexboard
- Worktrees/sessions/switchers: almonk/rex-projects, jeremyhiggs/worktree-launcher,
  alde/git-wt, samuelho-dev/rex-worktrees, haxybaxy/rex-worktrunk,
  nicosuave/rex-launch, johnstegeman/rex-config, nicolaair/rex-presets,
  snipeship/rexkit, gcacoutinho/rex-hatch, rbobillot/lazyrex, alienxp03/raptor
- UI/status/API: david-crespo/ah, acoyfellow/rexweb, dphaener/rexuikit,
  Akzestia/rexui, jocades/rex-types, clnkr-ai/clnkr, vanhoof/hermes-rex,
  bayoudhi/rex-shell-progress, Ziy1-Tan/rex-auto-title,
  MarkusZoppelt/opencode-automations-rex, omenlog/notirex

## Synthesis

1. No public API extends Rex's native sidebar or docks a panel. rexui does it
   by injecting a dylib into a re-signed Rex (fragile). rex-orb draws a macOS
   overlay window. Everyone else uses one of two substitutes:
   a. Tiled split: a terminal block (`com.superlogical.terminal.shell`) running
      the TUI, `rex.session.new_split{anchor_id=ROOT, direction="horizontal",
      side="before", focus=false, layout=...}`, labelled and found again via
      `session.list_blocks`/`session.view`. Anchor on the tiled root for a
      full-height column. Re-apply width with `session.resize_pane` after
      creation because autobalance overrides the ratio. Splits are per tab, so
      a `rex do --all` daemon adds one on `window_created` (rex-agents,
      pokemon-rex, rex-info).
   b. Floating layer: `rex.session.new_layer{bounds={0,0,0.22,1}, layout=...}`,
      toggled with `session.set_layer_state` minimized/normal, pass `size` and
      `disown_block` or it stays 80x24 (rexuikit drawer, rex-worktrunk, rexkit).
   Hide/show a tiled panel without killing it: `detach_block` + `move_block`
   (rex-info).
2. Status into Rex's own UI: OSC 7501 program status from a pane's tty
   (`ESC ] 7501 ; state=S:app=A:id=I:kind=K:msg=B64 ESC \`). Per-item `id=`
   records show in tab indicators, Activity, session picker and Dock badge.
   Tab labels via `session.set_window_label` are the other channel.
3. Commands: `rex.action{name,title,category,keywords,args,run}` gives a palette
   entry callable as `rex do NAME k=v --json`; `rex.ui.pick`/`rex.ui.input`
   chains act as forms (worktree-create wizard in opencode-automations-rex,
   rex-worktrees). Thin Lua, heavy logic in an external binary via `rex.exec`.
4. Mapping: one session per repo (label = repo), one tab per worktree
   (window_label = branch), or match by path (registry file in rex-worktrunk,
   terminal cwd via `process`/`pwd` block methods in worktree-launcher).
5. Live state: `rex do - --all` Lua script printing NDJSON from `rex.on(...)`
   events after `session.attach_all` (rexkit, raptor), or `rex events --all
   --json`, or the WebSocket `rex.control.v1` at `/api/control` on the server
   socket (rexuikit, ah). One collector writing an atomic JSON file that every
   panel watches (rex-agents).
6. Jumping: inside an action, `rex.session.focus_block` +
   `rex.client.queue("session.select", {session_id, window_id})`. From an
   external TUI, `rex -C APP do session.select ...` (needs Remote Control).
7. PR status: rex-info shells out to `gh` itself; Rex offers nothing for it.

Detailed per-project notes with source snippets follow.


---

# How third-party Rex sidebar/panel projects hook into Rex

Sources cloned (depth 1, read only, nothing executed) under /tmp/awesome-rex-src/<repo>.
Paths below are relative to that directory.

Common facts seen across all projects:

- Rex's own sidebar is not extensible. Every "sidebar" is an ordinary terminal block
  (`flavor = "com.superlogical.terminal.shell"`) running a TUI, split off the tiled
  layout, found again by its block `label`.
- Rex panes get `REX_BLOCK`, `REX_SERVER`, sometimes `REX_SESSION` (newer Rex may not
  set it), `REX_CLIENT`, and `REX_BIN_DIR`.
- Lua actions run inside the Rex server with its own env/PATH, so everyone hunts for
  binaries (`rex`, node, bun) in fixed locations. The Mac rex binary lives at
  `~/Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex`.
- Agent state comes from OSC 7501 (program status) read via `block.method program_status`,
  plus `process` (foreground name/cwd/pid) and `title`.

---

## 1. irfn/rex-agents (agent list panel on the right of every tab)

Mechanism: Lua plugin registers actions; the toggle action launches a long-running
`rex do --all collect.lua` script that listens to Rex events, inserts a labelled panel
split into every tab (including tabs created later), and writes state JSON to a file.
Each panel is a Python TUI (`bin/rex-agents`) that only watches that file's mtime.

Actions, palette, keys (lua/rex-agents/init.lua):

```lua
  rex.action{
    name        = "agents_panel",
    title       = "Toggle Agents Panel",
    description = "Show or hide the agent list on the right of every tab.",
    run         = function(ctx, args)
...
  if opts.panel_key then rex.bind(opts.panel_key, "agents_panel") end
```

Running rex CLI from inside an action (`rex.exec`, `rex.json`):

```lua
  local r, err = rex.exec(cmd, { timeout = 20 })
  ...
  return rex.json.decode(run_rex(opts, argv))
```

Finding existing panels across sessions via CLI (an action only sees attached sessions):

```lua
      for _, s in ipairs(rex_json(opts, { "ls", "--json" }).sessions or {}) do
        local view = rex_json(opts, { "session", "inspect", s.session_id, "--json" })
        for _, w in ipairs(view.windows or {}) do
          for _, layer in ipairs(w.layers or {}) do
            for _, b in ipairs(layer.blocks or {}) do
              if b.label == PANEL_LABEL or b.label == ORBIT_LABEL then
...
        for _, p in ipairs(panels) do pcall(run_rex, opts, { "block", "close", "-s", p.session_id, p.block_id }) end
```

Starting the background collector detached:

```lua
      local argv = { rex_bin, "do", "--all", COLLECTOR, "panel=" .. PANEL_BIN, "columns=" .. columns, "rex=" .. rex_bin }
      ...
      local _, err2 = rex.exec.start(argv, { detach = true, stdout = false, stderr = false })
```

Sidebar creation: split anchored on the tiled layout ROOT so it spans the full right edge
(lua/rex-agents/collect.lua):

```lua
      local root = layer.layout.split and layer.layout.split.split_id or layer.layout.block_id
      ...
      local _, err = rex.session.new_split{
        session_id = sid,
        anchor_id  = root,
        direction  = "horizontal",
        side       = "after",
        ratio      = panel_ratio(sid, layer.layout),
        focus      = false,
        layout     = layout,
      }
```

Width in columns -> ratio, measured from a neighbour pane's `size` and its `rect` share:

```lua
  local size = scan.method(rex, sid, node.block_id, "size")
  local share = node.rect and node.rect[3] or 0
  ...
  local total = size.columns / share
  return math.min(math.max(1 - PANEL_COLUMNS / total, 0.5), 0.95)
```

Nested layout (panel above a second pane in the same column):

```lua
          split = {
            direction = "vertical",
            ratio     = 1 - ORBIT_HEIGHT,
            before    = layout,
            after     = { block = { flavor = "com.superlogical.terminal.shell", label = ORBIT_LABEL, ... } },
```

Events, timers, lifecycle in a `rex do` script:

```lua
for _, name in ipairs{
  "terminal.program_status_changed", "terminal.program_status_removed",
  "terminal.process_changed", "terminal.title_changed", "session_label_changed",
  "session_created", "session_destroyed",
  "session_view_changed", -- also fires when focus moves to another pane
} do
  rex.on(name, mark)
end
...
rex.on("window_created", function(ctx, ev)   -- adds panel to new tabs
...
rex.on("block_closed", function()
  mark()
  close_lone_orbits()
  if not any_panel() then rex.stop() end
end)
rex.every(0.25, function() ... write_state(snapshot()) end)  -- coalesce bursts
rex.every(15, mark)                                           -- safety net
```

Scripts must attach to sessions before querying them (lua/rex-agents/scan.lua):

```lua
-- Every session, attached first: a script isn't attached to any, and session
-- calls fail with "stream is not attached to session".
  local list, err = api.call("session.list")
  ...
      local _, attach_err = api.session.attach{ session_id = s.session_id }
...
function M.method(api, sid, bid, name)
  return api.call("block.method", { session_id = sid, block_id = bid, method = name, args = {} })
end
```

Remote hosts: `rex.servers()` and `rex.server(label)` (only inside `rex do` scripts; empty in
init.lua), polled every 3s with a fresh `rex do remote.lua` process each time.

Panel TUI resizes itself after the app's "balance splits" (bin/rex-agents):

```python
                args = {"direction": "horizontal", "before_block_id": node["block_id"],
                        "after_block_id": SELF_BLOCK, "ratio": ratio}
                rex("api", "call", "-s", SELF_SESSION, "session.resize_pane", json.dumps(args))
```

Jump to a pane from the panel (bin/rex-agents):

```python
    commands = [["rex", "-C", client, "do", "session.select", *args] for client in clients]
    if row.get("block_id"):
        server = ["-S", row["server"]] if row.get("server") else []
        commands.append(["rex", *server, "focus", "-s", row["session_id"], row["block_id"]])
```

Clients come from `rex client ls --json`, filtered to `info.kind == "app"` showing this
session. Jump from Lua action: `rex.client.queue("session.select", { session_id = ..., window_id = ... })`.
Pane title set with OSC 2: `sys.stdout.write(f"\x1b]2;{title}\x07")`.
Floating picker: `rex.session.new_layer{ bounds = { 0.3, 0.2, 0.4, h }, focus = true, layout = {...} }`.
Refresh: panel polls state-file mtime with `select()` 0.5s; git status cached 5s; SIGWINCH -> refit.

---

## 2. alecharmon/rex-orb (native macOS overlay above Rex's sidebar)

Mechanism: not a Rex pane at all. A Swift NSPanel (`level = .floating`) positioned over the
Rex window's sidebar region using `CGWindowListCopyWindowInfo` to find the "Rex" window
bounds. State comes from a persistent `rex do --all -e <lua>` bridge whose stdout is JSON
lines; commands go in via a FIFO read by `rex.exec.start({"/bin/cat", fifo})`.
README: "an external overlay cannot push Rex's internal sidebar list downward".

Bridge launch (Sources/RexOrb/main.swift):

```swift
            if !self.config.host.isEmpty && self.config.host.lowercased() != "local" {
                args += ["-S", self.config.host]
            }
            args += ["do", "--all", "-e", luaScript]
```

Inline Lua, jump the app to a session via `client.perform`:

```lua
              local ok, err = rex.call("client.perform", {
                client_id = cid,
                action = "session.select",
                args = { session_id = sid }
              })
```

Status from the focused block of the active window:

```lua
              local bid = win.focused_block_id
              ...
              local st = rex.call("block.method", { session_id = sid, block_id = bid, method = "program_status" })
```

Commands in through a FIFO, events out via stdout:

```lua
            rex.exec.start({ "/bin/cat", fifo }, {
              detach = true,
              stdout = function(data)
...
            for _, name in ipairs({
              "terminal.process_changed",
              "terminal.program_status_changed",
              "terminal.program_status_removed",
              "terminal.bell",
              "session_created",
              "session_destroyed"
            }) do
              rex.on(name, on_event)
```

Window tracking:

```swift
        guard let rexWin = list.first(where: {
            ($0[kCGWindowOwnerName as String] as? String) == "Rex" &&
            (($0[kCGWindowLayer as String] as? Int) ?? -1) == 0
        }),
```

Also loads glyphs from Rex's `SuperBlockIcons` bundle and uses `rex ls --json`,
`rex -S HOST --timeout 8s ls --json`, `rex hosts --json`.

---

## 3. anthonymq/pokemon-rex (Pokedex sidebar, floating dialogs, tab renaming)

Mechanism: init.lua registers actions that spawn a Bun CLI detached. A long-lived daemon
follows `rex events --all --json`, keeps an always-on sidebar (optional `auto`), renames tabs
and panes, and writes agents.json. Sidebar and dialogs are Bun TUIs with mouse + kitty
graphics. All Rex access from JS is `rex api call` / `rex block call` subprocesses.

Actions with category/keywords, chorded keys, native picker (init.lua):

```lua
rex.action{
  name = "pokedex_toggle", title = "Pokedex: Toggle Sidebar", category = "Pokedex",
  keywords = "pokemon agents sidebar",
  run = function(ctx) pokedex(ctx, "toggle") end,
}
...
    local id = rex.ui.pick{ title = "Pokedex: Go to Agent", placeholder = "Filter agents", items = items }
    if id then focus_agent(targets[id]) end
...
rex.bind("ctrl+a>o", "pokedex_toggle")
...
rex.exec.start({ bun, cli, "daemon" }, { detach = true, stdout = false, stderr = false })
```

`rex.ui.pick` items: `{ id, title, subtitle, icon = "terminal", detail }`.

Jump from Lua (works without Remote Control):

```lua
local function focus_agent(target)
  if target.block then rex.session.focus_block{ session_id = target.session, block_id = target.block } end
  rex.client.queue("session.select", { session_id = target.session, window_id = target.window })
end
```

CLI wrappers (src/rex.js):

```js
export const api = (session, method, args = {}) => rex(["api", "call", "-s", session, method, JSON.stringify(args)]);
export const blockCall = (session, block, method, args) =>
  rex(["block", "call", "-s", session, "-b", block, method, ...(args ? [JSON.stringify(args)] : [])]);
```

Sidebar split on layout root, configurable side:

```js
  const anchor = tiled?.layout?.split?.split_id ?? tiled?.layout?.block_id;
  ...
  return api(session, "session.new_split", {
    anchor_id: anchor, direction: "horizontal", side: side === "left" ? "before" : "after",
    ratio: side === "left" ? width : 1 - width, focus: false, layout: { block: command("sidebar") },
  });
```

Fight Rex's "Autobalance splits" by re-fitting after creation:

```js
    for (const ms of [60, 140, 300, 700]) {
      Bun.sleepSync(ms);
      fitSidebar(session, win.window_id);
    }
...
    api(session, "session.resize_pane", {
      before_block_id: right ? neighbour.block : sb.block, after_block_id: right ? sb.block : neighbour.block,
      direction: "horizontal", ratio: right ? 1 - width : width,
    });
```

Size caveat: `block call size` returns `owner`; a pane not shown by a client reports a stale
size (`if (!size?.owner || !size.columns) return;`). Block command options:
`{ command: [...], shell: "none", cwd: ROOT }`.

Floating dialogs, animated, hide instead of close (src/dialogs.js):

```js
  const opened = api(session, "session.new_layer", { window_id, bounds: start, layout, focus });
  ...
    const resized = api(session, "session.resize_layer", {
      layer_id: opened.value.layer_id,
...
  return open ? api(session, "session.set_layer_state", { layer_id: open.layer, state: "minimized" })
```

Event stream (src/daemon.js): `Bun.spawn([REX, "events", "--all", "--json"], ...)`, events
`block_event` with `p.name` in `program_status_changed`, `program_status_removed`,
`process_changed`; also `window_label_changed`, `block_label_changed`, `session_label_changed`.

Tab and pane renaming, the only way to put content in Rex's own sidebar:

```js
  file: "labels.json", ours: named("labels.json"), method: "session.set_window_label", id: "window_id", made: /^Window [0-9a-f]{8}$/,
  ...
  file: "pane-labels.json", ours: named("pane-labels.json"), method: "session.set_block_label", id: "block_id", made: /^Block [0-9a-f]{8}$/, starts: "shell",
```

Native alerts: the sidebar emits OSC 7501 itself, so Rex shows tab indicator, Dock badge,
notification (src/views/sidebar.js):

```js
    process.stdout.write(`\x1b]7501;state=${state}:app=pokedex:title=UG9rZWRleA==:msg=${msg}\x1b\\`);
```

Jump from a pane needs Remote Control on (src/views/sidebar.js):

```js
    const r = api(a.session, "session.focus_block", { block_id: a.block });
    ...
    const r = rex(["-C", app.client_id, "do", "session.select", `session_id=${session}`, ...(window ? [`window_id=${window}`] : [])]);
    if (!r.ok) return say(/Remote Control/.test(r.error) ? "Press ctrl+a g to jump there" : r.error);
```

Fallback: write goto.json and let the user press a key whose Lua action does the jump.

---

## 4. AlbertoBarrago/rex-info (project panel: git, PR checks, worktrees, agents)

Mechanism: one Lua file with show/hide/toggle actions. Panel is an Ink TUI split beside the
FOCUSED pane (not the root). Hide detaches the block (process keeps running); show re-attaches
it with `move_block`. Repo dir from the focused pane's OSC 7 via `block.method pwd`. External
CLI `rex-info show|hide` calls the actions through `rex do -b <block>`.

Focused pane cwd (rex/rex-info.lua):

```lua
  local res = rex.call("block.method", {
    session_id = ctx.session_id,
    block_id   = block_id,
    method     = "pwd",
    args       = {},
  })
```

Find the panel by label among all blocks, with placement and window:

```lua
  local res, err = rex.session.list_blocks{}
  ...
    if b.label == LABEL then
      local here = b.placement == "placed" and window ~= nil and b.window_id == window
```

Open, with PATH fix and `rex.layout.block`:

```lua
  local res, err = rex.session.new_split{
    anchor_id = ctx.block_id,
    direction = "horizontal",
    side      = "after",
    ratio     = RATIO,
    focus     = false,
    layout    = rex.layout.block{
      flavor  = "com.superlogical.terminal.shell",
      label   = LABEL,
      options = {
        command = { "/usr/bin/env", "PATH=" .. search_path(), REX_INFO_BIN, "ui", "-C", root },
        cwd     = root,
      },
    },
  }
  ...
  for _, id in ipairs((res and res.block_ids) or {}) do
```

Hide keeps state; show brings the same process back:

```lua
  local _, err = rex.session.detach_block{ block_id = panel.block_id }
...
  local _, err = rex.session.move_block{
    block_id        = block_id,
    anchor_block_id = ctx.block_id,
    direction       = "horizontal",
    side            = "after",
    ratio           = RATIO,
  }
```

Action with typed args and toggle:

```lua
  args        = { dir = "string?" },
...
    if not hide(ctx) then show(ctx, nil) end
...
rex.bind("ctrl+b>i", "rex_info_toggle")
```

Invoking actions from outside, scoped to a pane (src/rex.ts):

```ts
  const argv = ['--autostart=false', 'do', '-b', block, action];
  if (args) argv.push('--args', JSON.stringify(args));
```

Notes: actions time out at 30s; concurrent actions do not share Lua state, so a file lock
serializes `rex do` per pane. The panel emits OSC 7 for its own dir (`\x1b]7;file://...\x07`)
so a hidden panel can be matched to a repo. Refresh: fs watch on .git (300ms debounce) + 5s
poll; `gh pr view` once a minute or on branch change; processes every 10s.

---

## 5. almonk/rexpad (todo list pane beside the agent)

Mechanism: Go CLI only, no Lua. `rexpad show` shells out to `rex split` from inside the agent's
pane (uses `REX_BLOCK`), records the block id to a state file, renders via kitty graphics.

Open beside own pane (pane.go):

```go
	args := []string{"split", "--focus=false", "--split", opt.split, "--ratio", strconv.Itoa(opt.ratio),
		"--shell=none", "--label", "Todo"}
	if b := os.Getenv("REX_BLOCK"); b != "" {
		args = append(args, "-b", b)
	}
```

Ratio workaround:

```go
	// rex split doesn't apply --ratio yet (the split lands at 50/50), but a
	// move does, so re-place the new pane beside its anchor at the ratio.
	if b := os.Getenv("REX_BLOCK"); b != "" {
		_ = exec.Command("rex", "block", "move", id, opt.split, b, "--ratio", strconv.Itoa(opt.ratio)).Run()
	}
```

Liveness and close: `rex block inspect <id>` (exit status), `rex block close <id>`.
Inside-Rex check: `os.Getenv("REX_SERVER") == ""`. The server starts the viewer with its own
env, so needed vars are passed via `/usr/bin/env K=V ...`.
Theme: queries `\x1b]10;?\x07\x1b]11;?\x07\x1b]4;4;?\x07` on a timer, since a Rex theme change
sends no 2031 report. Refresh: stat mtime+size of the list file on a 150ms ticker.

---

## 6. travelingflwr/rex-tree (file tree pane beside Claude)

Mechanism: Go binary. Opened by a Claude Code SessionStart hook (`rextree hook`), by
`! rextree open`, or by a palette action. Uses `rex split ... --json` and reads `block_ids`.

Palette action passes the focused block to the CLI (rex/rextree.lua):

```lua
    local r, err = rex.exec({ bin(), "open", "--block", ctx.block_id }, { timeout = 15 })
```

Split (main.go):

```go
	a := []string{"split", "-b", block, "--focus=false", "--ratio", strconv.Itoa(*ratio),
		"--label", "files", "-c", dir, "--json", "--"}
	out, err := rex(append(a, run...)...)
	...
		Blocks []string `json:"block_ids"`
```

Liveness via API (rex.go):

```go
	_, err := rex("api", "call", "-s", block, "session.describe_block", string(body))
```

(`-s` accepts a block id here.) Floating editor window:

```go
	body, _ := json.Marshal(map[string]any{
		"bounds": []float64{0.08, 0.06, 0.84, 0.88},
		"focus":  true,
		"layout": map[string]any{"block": map[string]any{
			"flavor": "com.superlogical.terminal.shell", "label": label, "options": opts,
		}},
	})
	_, err := rex("api", "call", "-s", anchor, "session.new_layer", string(body))
```

Type into another pane and focus it (ui.go):

```go
	if _, err := rex("send", "-b", a.claudeBlock, "@"+rel+" "); err != nil {
	...
	rex("focus", a.claudeBlock)
```

Claude hook (hooks/hooks.json): `"command": "command -v rextree >/dev/null 2>&1 && rextree hook || true"`.
Closes itself when the Claude pid dies (50ms ticker checks `alive(pid)`). Recovers
`REX_BLOCK/REX_SESSION/REX_SERVER` from parent `/proc/<pid>/environ` on Linux.

---

## 7. nchandar/rex-agent-status (agent board pane)

Mechanism: Go binary using only the rex CLI. Idempotent `open|close|toggle --pane|--tab`;
one block labelled `agent-status` per session. Lua action example passes the focused block
through env.

Lua action (docs/rex-lua.md):

```lua
	local r, err = rex.exec({ AGENT_STATUS, verb, flag }, {
		env = { REX_BLOCK = ctx.block_id },
		timeout = 10,
	})
```

Pane vs tab placement (internal/place/place.go):

```go
		args = []string{
			"split", "-s", p.cfg.Session, "-b", anchor,
			"--split=right", "--ratio", "30", "--focus=false",
			"--label", Label, "--",
		}
	case Tab:
		args = []string{"run", "-s", p.cfg.Session, "--label", Label, "--focus=false", "--"}
```

Reads: `rex ls --json`, `rex block ls -s SID --json`, `rex window ls -s SID --json`,
`rex block call -s SID --block BID program_status --timeout 3s` (also `title`, `process`).
Events: `rex events --all --json` with reconnect backoff and a poll fallback
(internal/rex/watch.go).

Jump (internal/jump/jump.go): `rex client ls --json`, pick `info.kind == "app"` clients
showing the session, then:

```go
		args := []string{"-C", client, "do", "session.select", "session_id=" + a.SessionID}
		...
	_, err := f.Runner.Output(ctx, "focus", "-s", a.SessionID, a.ID)
```

Mouse double-click on a card to jump.

---

## 8. vanducng/rexboard (attention board, popup, multi-host)

Mechanism: Rust binary; ADR 0001 "Reach Rex only through the rex CLI". Lua scripts embedded
in the binary are piped to `rex [-S HOST] do - --json --args <json>` (src/rex.rs). One
long-lived observer per host emits JSON lines; one-shots do snapshot/jump/tail/send.
UI is a popup layer on a key, not a docked pane.

Observer (src/lua/observer.lua):

```lua
rex.on("block_event", function(_, ev)
  local shape = block_events[ev.name]
...
rex.on("block_created", function(_, ev) reconcile(ev.session_id) end)
rex.on("session_view_changed", function(_, ev) reconcile(ev.session_id) end)
...
rex.every(30, function() emit({ type = "tick" }) end)
```

Comment worth keeping: "Rex sends block_created before it places the block, and no event of
its own when a block moves to another window or is detached; each changes the session view."
Block events handled: `program_status_changed`, `program_status_removed`, `title_changed`,
`process_changed`, `child_exited`. Also `window_created/closed`, `*_label_changed`,
`active_window_changed`, `session_created/destroyed`. `rex.call("server.version")`.

Jump (src/lua/jump.lua):

```lua
local _, ferr = api.call("session.focus_block", { session_id = a.session_id, block_id = a.block_id })
...
  local _, perr = api.call("client.perform", {
    client_id = app.client_id,
    action = "session.select",
    args = { session_id = a.session_id, window_id = a.window_id },
    origin = "api",
    timeout_ms = a.select_ms or 5000,
  })
```

Remote: `rex.server(a.host)`, `server.whoami` -> `principal.node` to find this machine's app
among the remote server's clients.

Popup action (examples/rex/rexboard.lua):

```lua
    local _, failed = rex.session.new_layer{
      window_id = window.window_id,
      bounds = BOUNDS,
      focus = true,
      layout = rex.layout.block{
        flavor = "com.superlogical.terminal.shell",
        options = { command = command, shell = "none" },
      },
    }
...
local KEY = "ctrl+[KeyX]>[KeyF]"
rex.bind(KEY, "rexboard")
-- rex.bind("ctrl+[KeyX]>[KeyM]", "rexboard", { variant = "marked" })
```

Re-zoom after popup: `rex api call -s "$sid" session.zoom_block "{\"block_id\":\"$zoomed\",\"zoom\":true}"`
(reads `window.zoomed_block_id`).

Reading pane text (src/lua/tail.lua): `format` method with `max_bytes`, then `blob_read`;
capabilities from `session.describe_block` -> `api.methods`. Sending input (src/lua/send.lua):

```lua
    local _, err = rex.block.call(term, "input", {
      session_id = a.session_id,
      block_id = a.block_id,
      parts = { { paste = text }, { key = "enter" } },
    })
```

fallback `rex.call("block.event", { ..., event = { type = "paste", payload = { text = text } } })`.
Hooks write OSC 7501 to the agent tty: `format!("\x1b]7501;{pairs}\x07")`, with
`msg=` base64, tmux passthrough when inside tmux.

---

## Reusable techniques for a kspaces port

1. Sidebar = terminal block running the kspaces TUI. Create with `rex.session.new_split`
   (Lua) or `rex api call -s SID session.new_split '{...}'`, `direction = "horizontal"`,
   `side = "after"|"before"`, `focus = false`, anchored on the tiled layer's ROOT
   (`layout.split.split_id` or `layout.block_id`) for a full-height edge column. Give it a
   fixed `label` and find it again by label.
2. Fixed column width: compute ratio from a neighbour's `block.method size` / its `rect[3]`;
   then re-apply with `session.resize_pane` a few times (60-700ms) because Rex's
   autobalance overrides the creation ratio. Ignore sizes when `size.owner` is absent.
3. Every-tab sidebar: one `rex do --all script.lua` daemon with `rex.on("window_created")`
   adding the panel, `rex.on("block_closed")` + `rex.stop()` when the last panel is gone,
   and an owner-token file so only one collector runs.
4. Show/hide without losing state: `rex.session.detach_block` then `rex.session.move_block`
   beside the anchor (rex-info). Floating layers: `new_layer` + `set_layer_state minimized`.
5. State fan-out: one collector listens to events and writes atomic JSON (tmp + rename);
   each panel watches mtime. Debounce with `rex.every(0.25)` and a slow safety poll.
6. Events: `terminal.program_status_changed/removed`, `terminal.process_changed`,
   `terminal.title_changed`, `session_view_changed` (focus moves, block moves/detaches),
   `window_created`, `block_closed`, `*_label_changed`, `session_created/destroyed`.
   From outside Lua: `rex events --all --json` line stream, reconnect on exit.
7. Scripts must `session.attach` each session before `session.view` / `block.method`.
8. Pane data: `block.method` `program_status` (OSC 7501 records), `process`
   (`foreground.cwd/name/argv0/pid`), `title`, `pwd` (OSC 7), `size`.
9. Jump to a tab/pane: in a Lua action, `rex.session.focus_block{...}` +
   `rex.client.queue("session.select", { session_id, window_id })`. From a pane process,
   `rex focus -s SID BID` plus `rex -C <app client> do session.select session_id=... window_id=...`
   (needs Remote Control) or `client.perform` from a `rex do` script. App clients come
   from `rex client ls --json` with `info.kind == "app"`; prefer `REX_CLIENT` if set.
10. Register commands with `rex.action{ name, title, description, category, keywords,
    args = { x = "string?" }, run = function(ctx, args) }` (shows in palette, callable via
    `rex do NAME` / `rex do -b BLOCK NAME --args JSON`), keys via `rex.bind("ctrl+a>o", ...)`.
    `rex.ui.pick{ title, placeholder, items }` gives a native fuzzy picker (good for a
    project/worktree switcher).
11. Rex's own sidebar shows tab labels only: `session.set_window_label` /
    `session.set_block_label` can surface status there (only rename default-named tabs).
    OSC 7501 from the sidebar's own tty gives native tab indicators and notifications.
12. Actions run in the server env: resolve `rex` via `REX_BIN_DIR` or the app bundle path,
    pass PATH via `/usr/bin/env PATH=...`, use `shell = "none"` for direct commands, keep
    actions short (30s limit), and push long work into `rex.exec.start{detach = true}`.
13. Remote hosts: `rex -S HOST ...` on the CLI, `rex.servers()` / `rex.server(label)` in
    `rex do` scripts; poll with fresh processes since long connections break on sleep.
14. Known quirk: `rex split --ratio` landed 50/50 in rexpad's version; `rex block move ID
    right ANCHOR --ratio N` fixes it.

---

# Rex integrations: UI, panes, status

Sources cloned to /tmp/awesome-rex-src/<repo> (read only, nothing executed).
Snippets are copied verbatim unless marked "(abridged)". Non-ASCII characters in
source were replaced with ASCII equivalents.

Rex facts that recur across projects:

- Every block's program gets `REX_BLOCK`, `REX_SESSION`, `REX_SERVER` (and
  sometimes `REX_BIN_DIR`) in its env. Block ids are `block:<uuidv7>`.
- Server: WebSocket at `/api/control`, subprotocol `rex.control.v1`, over the
  unix socket `~/Library/Application Support/rex/server.sock` (or `REX_SERVER`,
  a percent-encoded `unix://` URL).
- The `rex` CLI wraps the same API: `rex api call METHOD JSON`, `rex events
  --all --json`, `rex do SCRIPT.lua k=v`, `rex block call -s S -b B METHOD`,
  `rex split`, `rex capture`, `rex wait`.

---

## david-crespo/ah (HTML tools)

Mechanism: a Node server that follows Rex through the CLI only. A long-running
`rex events --all --json` child keeps a model of sessions/tabs/blocks; reads and
writes go through one-shot `rex api call`. Its UI is HTML in separate macOS
WKWebView windows (not inside Rex), plus glow in Rex splits/floats.

platform/rex.ts, event stream:

```ts
const child = spawn(binary, ["--autostart=false", "events", "--all", "--json"], {
```

platform/rex.ts, every call:

```ts
  const { success, stdout, stderr } = await runRex([
    "--autostart=false",
    "api",
    "call",
    ...(session ? ["--session", session] : []),
    method,
    JSON.stringify(args),
  ])
```

Event dispatch (platform/rex.ts): top-level `session_created`,
`session_destroyed`, `session_event`; inner `session_view_changed`,
`active_window_changed`, `window_label_changed`, `window_created`,
`window_closed`, `block_created`, `block_closed`, `block_event` with
`p.name === "process_changed"` (cwd from `payload.foreground.cwd`) or
`"title_changed"`. On structural events it re-reads `session.view` and
`session.list_blocks`; per block it calls `block.method` with
`method: "process"` and `"title"`.

Tab title (platform/rex.ts):

```ts
    await call("session.set_window_label", {
      session_id: session,
      window_id: tab,
      label,
    })
```

Selecting a tab in the app (needs Remote Control on in Rex settings):

```ts
    "--client",
    app.client_id,
    "do",
    "session.select",
    `session_id=${session}`,
    `window_id=${tab}`,
```

The app client is the `client.list` entry with `info.kind === "app"`.

Float over a tab (platform/rex.ts, openFloat):

```ts
  await call(
    "session.new_layer",
    {
      window_id: tab.id,
      bounds: [0.05, 0.05, 0.9, 0.9],
      focus,
      layout: {
        block: {
          flavor: "com.superlogical.terminal.shell",
          label,
          options: {
            cwd: process.cwd(),
            path_prepend: process.env.PATH?.split(":") ?? [],
            command,
          },
        },
      },
    },
    block,
  )
```

Split from CLI (skills/ah-panes/SKILL.md):

```
rex split --block "$REX_BLOCK" --split above --ratio 35 --focus=false --cwd "$PWD" --label <name> -- <cmd...>
```

Agents are keyed by the `REX_BLOCK` in hook env (cli/hook.ts). Shell hook for
custom tab labels runs only `if [[ -o interactive && -n $REX_BLOCK ]]`
(docs/setup.md) because agent subshells inherit the agent pane's REX_BLOCK.

---

## acoyfellow/rexweb (WebKit browser panes)

Mechanism: a placeholder terminal pane plus a separate native app that draws a
WKWebView window *over* the pane's body. Lua adds palette actions and a key.

lua/init.lua:

```lua
local function pane_block(url)
  return rex.layout.block{
    flavor = SHELL,
    label = "browser",
    options = { command = { "env", "REXWEB_FOCUS=true", PANE, url or "" } },
  }
end
```

```lua
  rex.action{
    name = "rexweb_open",
    title = "Open Browser Pane",
    description = "Open a WebKit browser pane beside this pane.",
    category = "Browser",
    keywords = "browser web webkit safari url page preview localhost",
    args = { url = "string?" },
    run = function(ctx, args)
      local split, err = rex.session.new_split{
        anchor_id = ctx.block_id,
        direction = where.direction,
        side = where.side,
        ratio = where.side == "after" and (1 - opts.ratio) or opts.ratio,
        focus = true,
        layout = pane_block(args.url or opts.home),
      }
```

```lua
    rex.bind(opts.key, "rexweb_open")
```

bin/rexweb-pane (the pane's process): reads `REX_BLOCK`/`REX_SESSION`, POSTs
`/register` to the app on 127.0.0.1:18802 with a token header, polls `/info`,
`trap cleanup EXIT` posts `/close`. It draws a dim placeholder line:

```bash
  printf '\033[?25l\033[2J\033[H\033[2m  %s\033[0m\n' "$1"
```

Sources/RexWeb.swift, how the overlay tracks the pane:

- `rex events --all --json` triggers `refreshAll()` on any output (contents
  ignored), restarted 2 s after exit.
- `rex api call session.view {"session_id":...}`; the block's fractional
  `rect` is found by walking `windows[].layers[].layout`.
- `rex block call -s S -b B size` gives `columns`, `rows`, `cell_width_px`,
  `cell_height_px`; `desired` non-empty means the app is displaying it.
- Rex window bounds come from `CGWindowListCopyWindowInfo` (owner bundle
  `com.superlogical.rex*`); a 60 Hz timer positions the panel window with
  `order(.above, relativeTo: rexWindow)`.
- Focus follows `focused_block_id` of `active_window_id`.

---

## dphaener/rexuikit (Go: floating layers, splits, forms, dialogs)

Mechanism: speaks the control protocol directly over the WebSocket (never the
CLI: ~76 ms per CLI call vs 0.1-3 ms on an open connection). Opens Bubble Tea
programs as modal layers, edge "drawers" that slide in, or splits.

client/client.go:

```go
	Subprotocol = "rex.control.v1"

	ControlPath = "/api/control"
```

```go
const DefaultSocketPath = "Library/Application Support/rex/server.sock"
```

Wire messages: hello `{"type":"hello","api_revision":7,"api_min_revision":7,
"client":{"kind":"cli","name":...,"version":...}}` (under 512 bytes, within 5
s), then welcome, then:

```go
	b, err := json.Marshal(request{Type: "request", ID: id, Method: method, Payload: payload})
```

Responses/events share `{type,id,seq,payload,error}`; events have a gapless
`seq`. Ping every 30 s.

Layout for a program run without a shell (surface/surface.go):

```go
	return client.BlockLayout(client.TerminalFlavor, label, client.TerminalOptions{
		Shell: "none", Command: argv, Cwd: cwd, Size: size,
	})
```

Drawer: a floating layer flush to an edge (EdgeRight/Left/Top/Bottom),
animated by repeated `session.resize_layer`, then `session.disown_block` so
the app sizes it (surface/surface.go, openLayer, abridged):

```go
	res, err := s.rex.NewLayer(ctx, client.NewLayerArgs{
		SessionID: s.session,
		WindowID:  wid,
		Bounds:    frames[0],
		Layout:    terminal(spec.Argv, spec.Cwd, spec.Label, &size),
		Focus:     spec.Focus,
	})
	...
		if _, err = s.rex.ResizeLayer(ctx, s.session, res.LayerID, b); err != nil {
	...
		err = s.disown(ctx, h.block)
```

Observed behaviors (docs/rex-behaviors.md), the most useful for a sidebar:

- A layer opened without `size` starts at 80x24; pass `size` computed from
  window cells and a pixel chrome model (`FramePxCols` 52, `BorderPxCols` 40,
  rows 110/92 at 14x28 px cells).
- "The connection that creates a block owns it ... While a non-app client
  owns the block, the app's size request is not applied.
  `session.disown_block` right after creation hands it to the app."
  Disown needs `session.attach`, not `attach_all`.
- The app only sizes blocks of the window it is displaying.
- A layer closes (with `block_closed`) when its program exits.
- Focus change emits only `session_view_changed{revision}`; DECSET 1004 focus
  reports reach the program (sometimes doubled).
- Pre-warm: `session.new_block` (detached), later `new_layer(placeholder)` +
  `move_block` beside it + `block.close(placeholder)`, about 10-15 ms.
- `rex do` Lua runs with the CLI caller's env; config-Lua `rex.exec` gets the
  server's env, whose PATH lacks `git` and `rex`.
- Rex draws a `>_` glyph before every layer title; no API controls it.
- OSC 11 background query is answered inside a layer.
- Program status arrives as `block_event` `program_status_changed` with
  `{id, record:{state,kind,app,msg}, reason}`.

---

## Akzestia/rexui (UI library: docks, drawers, panes)

Mechanism: not an API client alone. It builds "Rex UI.app", an ad-hoc re-signed
copy of Rex that loads a dylib via `DYLD_INSERT_LIBRARIES`, hooks SwiftUI
internals, and draws docks (side panels) declared in `.rui` (QML-like) files.
Data comes from backend processes over a binary stdin/stdout protocol. It also
uses the server socket (src/base/rexapi.cc hand-rolls the WebSocket upgrade
and sends `session.attach_all`).

jm/app.just (install):

```
    ditto "{{rex}}" "{{app}}"
    ...
        -c "Add :LSEnvironment:DYLD_INSERT_LIBRARIES string $build/rexui.dylib" \
    ...
    codesign --force --deep --sign - "{{app}}"
```

src/base/rexapi.cc:

```cpp
        R"({"type":"request","id":")" + id + R"(","method":"session.attach_all","payload":{"event_scope":"session"}})";
```

A dock (docs/reference/README.md):

```qml
Dock {
    side: "right"; width: 300; padding: 16; spacing: 12
    key: "cmd+shift+h"
    title: qsTr("Hello"); icon: "hand.wave.fill"
    ...
    Button { text: qsTr("Split right"); onClicked: rex.run("pane.split.right") }
}
```

`rex` global in .rui files (docs/reference/globals.md): `rex.run(action,
args)` (palette actions), `rex.api(method, args)`, `rex.openPane(widget,
{...})`, `rex.present("commandPalette"|...)`, `rex.block()`,
`rex.tabs/titles/session`. Backend protocol 2: first stdout line
`{"rexui":{"protocol":2,"features":["patch","call","credit"]}}`, then 16-byte
framed STATE_PATCH/MESSAGE/CALL/REPLY/CREDIT. This is the only project with a
true docked sidebar, and it gets one by patching the app.

---

## jocades/rex-types (LuaLS definitions; server 0.1.0-preview.25, API rev 24)

Generated from `rex api list --json`, `rex block types --json`, `rex actions
--json`, `rex do` introspection. Files: types/rex-{core,call,session,block,
events,actions,layout}.d.lua, schemas/rex-api.json.

### Lua core (types/rex-core.d.lua)

- `rex.action{name,title,run(ctx,args),description?,category?,keywords?,
  args?,repeats?}`: palette entry. Config at load only.
- `rex.bind(key, action|fn, args?)`, `rex.unbind`, `rex.bindings`,
  `rex.mode(name,{exclusive})`, `rex.modes`.
- `rex.on(event, fn(ctx, ev))`, `rex.wait(event, filter?, timeout?)`.
- `rex.call(method, args)` -> result, err (any server method).
- `rex.exec(argv, opts)` (cwd, env, stdin, timeout) and
  `rex.exec.start(argv, {stdout=fn, detach=true, ...})` -> Process with
  `wait/write/close_stdin/kill/running`.
- `rex.after(s, fn)`, `rex.every(s, fn)` (script-only), `rex.sleep`,
  `rex.stop`, `rex.log(level?, msg)`.
- `rex.set(dotted_key, value)` (config), `rex.host{...}`, `rex.server(label)`,
  `rex.servers()`.
- `rex.json.encode/decode`, `rex.match.under(dir)` (resume rules).
- Context: `ctx.session_id`, `ctx.block_id`, `ctx.client_id`, `ctx.origin`
  (`key|palette|cli|api|script|timer`).

### UI (prompts only)

```lua
---@field input fun(options: Rex.InputOptions): string|nil, Rex.PromptFailure|nil, string|nil Ask inside an action's run function or a script; cannot prompt from a key callback.
---@field pick fun(options: Rex.PickOptions): string|nil, Rex.PromptFailure|nil, string|nil A single choice returns its id; multiple returns ids; allow_other may return {text=...}.
```

PickItem: `id, title?, subtitle?, icon?, detail?, selected?`; options
`multiple`, `allow_other`, `confirm`, `placeholder`, `timeout`; at most 2000
items. Icons: document folder branch terminal code server database package
globe link person tag clock star gear plus. No custom widget/sidebar API.

### Layout (types/rex-layout.d.lua)

`rex.layout.block{flavor, label?, options?}`, `rex.layout.horizontal(ratio,
before, after)`, `rex.layout.vertical(...)`. Flavors:
`com.superlogical.terminal.shell` (options: `shell` ("none" = exec command
directly), `command`, `login`, `interactive`, `cwd`, `path_prepend`, `size
{columns,rows,cell_*_px}`, `theme {foreground,background,cursor,palette,
scheme}`, `initial_input`, `exit {on_completion, quick_exit_threshold_ms}`),
`com.superlogical.fs.fs`, `com.superlogical.tunnel.dial/listen`,
`com.superlogical.onboarding.onboarding`. No HTML/web block flavor.

### Session helpers (rex.session.*, types/rex-session.d.lua)

attach detach view list_blocks list_clients describe_block new_window
new_split new_layer new_block move_block detach_block float_block
own_block disown_block focus_block focus_direction focus_window
focus_next/previous_pane focus_next/previous_window close_window close_layer
raise_layer lower_layer resize_layer resize_pane set_layer_state
set_block_label set_window_label set_label swap_blocks zoom_block
move_window help.

Layers: `new_layer{window_id?, bounds=[x,y,w,h] or {x,y,w,h}, layout,
focus?}`; `set_layer_state{layer_id, state="normal"|"minimized", focus?}` (hide
without killing); `resize_layer`, `raise_layer`, `lower_layer`.

`session.view` result: `windows[]{window_id,label,focused_block_id,
zoomed_block_id,layers[]{layer_id,kind="tiled"|"floating",bounds,state,
layout{rect,block_id|split{split_id,direction,ratio,before,after}},
blocks[]{block_id,label,creator_name,flavor,host_id,owner}}}`,
`active_window_id`, `revision`.

### Server methods (types/rex-call.d.lua, via rex.call)

session.*: attach attach_all bootstrap create destroy list view list_blocks
list_clients new_window new_split new_layer new_block move move_block
move_window transfer_window ... (as above). block.close, block.method,
block.event, block_creator.list. client.action client.inspect client.key
client.keymap client.list client.perform client.reply client.set_label
client.set_script client.undo_close. server.status server.version
server.whoami server.config_reload. hosts.list/put/remove, target.resolve,
target.complete, focus_history.reverse, data.connect.

### Block methods (rex.block.call("com.superlogical.terminal", m, args))

format (text|html|vt, trim, unwrap) write (`data`) process pwd title size
resize modes input_mode program_status program_resume_records ports clear
reset set_theme clipboard_read blob_read list_dir upload/download_begin.

### Events (types/rex-events.d.lua)

Session/global: session_created session_destroyed session_label_changed
session_view_changed window_created window_closed window_label_changed
active_window_changed block_created block_closed client_connected
client_disconnected client_connection_changed client_joined client_left
client_changed creator_changed keymap_changed hosts_changed
tailscale_status_changed.
Terminal block events (alias `terminal.X` = `com.superlogical.terminal.X`):
bell child_exited clipboard_written desktop_notification ports_changed
process_changed program_resume_changed program_status_changed
program_status_removed progress_report pwd_changed selection_copied
size_changed title_changed url_clicked.

Program status record (OSC 7501): `id` (slash = parent/child, e.g.
`build/test`; root = ""), `state` idle|working|done|blocked|error, `kind`
permission|question|auth, `progress` 0-100, `app`, `effective_app`, `title`,
`msg`, `updated_at`, `owner{pid,name}`. Removal reasons: clear, child_exited,
reset, prompt, foreground. `progress_report` comes from OSC 9;4 (`state`
set|indeterminate|pause|error|remove, `progress`). `desktop_notification`
carries `title`, `body` ("Empty for OSC 9"). `pwd_changed` accepts OSC 7, 9,
1337.

### Client actions (rex.client.queue / rex.bind / rex.run in palette)

Relevant: `client.sidebar.toggle`, `client.sidebar.filter.focus`,
`client.sidebar.activity.toggle`, `client.sidebar.activity.by_priority`,
`client.sidebar.activity.by_session`, `client.palette.toggle`,
`client.tab.goto/new/next/previous/rename/close/unread/mute`,
`client.notice.dismiss`, `session.select/switch/new/rename`, `pane.split.*`,
`pane.float`, `pane.new_floating`, `pane.minimize_floating`,
`pane.minimize_all_floating`, `pane.zoom`, `pane.go_to_directory`,
`pane.view_activity`. 344 `client.setting.*` actions, including
`client.setting.interface.window.sidebar_text_size`, `sidebar_swipe`,
`client.setting.notifications.activity.status_{working,done,blocked,error}`,
`tab_activity`, `dock_badge`. The built-in sidebar is Rex's own (sessions,
tabs, activity); no API adds rows or panels to it.

---

## clnkr-ai/clnkr (program status from an agent)

Mechanism: OSC 7501 to stderr when it is a tty. Values for `msg` are base64.

cmd/clnkr/program_status.go:

```go
	// 512 runes fit the protocol's 2048-byte decoded message limit.
	text = base64.StdEncoding.EncodeToString([]byte(string(runes[:min(len(runes), 512)])))
	// One File.Write keeps concurrent terminal rendering out of the sequence.
	_, _ = os.Stderr.WriteString("\x1b]7501;state=" + state + ":app=clnkr:msg=" + text + "\x1b\\")
```

cmd/clnkr/main.go call sites: `writeProgramStatus("working", input)`,
`("done", "Run finished")`, `("error", err.Error())`, `("idle",
"Cancelled")`, `("blocked:kind=permission", event.Prompt)`,
`("blocked:kind=question", event.Question)`.

---

## vanhoof/hermes-rex (program status from a daemon, by tty)

Mechanism: Hermes hooks fire in a daemon with no terminal, so the plugin finds
the pane's tty and writes OSC 7501 to it directly. Also injects `rex
__internal session-start --agent hermes` output into the system prompt.

__init__.py:

```python
def osc7501(state: str, *, app: str, kind: str | None = None, msg: str | None = None,
            title: str | None = None, progress: int | None = None) -> bytes:
    """One Program Status report. Returns b"" when it would exceed the protocol's size cap."""
    pairs = [f"state={state}", f"app={app}"]
    if kind:
        pairs.append(f"kind={kind}")
    if progress is not None:
        pairs.append(f"progress={max(0, min(100, int(progress)))}")
    if title:
        pairs.append(f"title={_b64(one_line(title, 64))}")
    if msg:
        pairs.append(f"msg={_b64(one_line(msg))}")
    data = ("\x1b]7501;" + ":".join(pairs) + "\x1b\\").encode("utf-8")
    return data if len(data) <= 4000 else b""
```

```python
            fd = os.open(tty, os.O_WRONLY | os.O_NOCTTY)
```

Block to tty: `rex block call -b BLOCK process`, then `child.pid` or
`foreground.pid`, then `ps -o tty= -p PID`. CLI env: `rex -S "$REX_SERVER"`,
PATH gets `REX_BIN_DIR`. Fallback binary path:
`~/Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex`.
Reading status back (scripts/demo.sh): `rex block call -s "$REX_SESSION" -b
"$BLOCK" program_status`.

---

## bayoudhi/rex-shell-progress (status on tabs from shell hooks)

Mechanism: zsh/bash/fish preexec/precmd hooks emit OSC 7501. Rex shows it as a
working indicator on the tab, a marker in the session picker, the message in
the tab hover card and Activity, and the Dock badge.

shell/rex-shell-progress.zsh:

```zsh
[[ -n ${REX_BLOCK-} && -z ${TMUX-} && -z ${HERDR_PANE_ID-} ]] || return 0
```

```zsh
_rsp_emit() {
  print -rn -- $'\e]7501;'"$1"$'\e\\'
}
```

```zsh
  _rsp_emit "state=working:app=${2}:msg=${_rsp_reply}"
```

```zsh
  _rsp_emit "state=clear"
```

Final states: exit 0 -> `done` ("ok - 4m12s"), 1-128 -> `error`, signal ->
`idle`; commands under 2 s send `state=clear`. Default ignore list includes
editors, pagers, shells, and agents (`claude codex opencode ...`) that report
their own status.

---

## Ziy1-Tan/rex-auto-title (tab titles from a background Lua script)

Mechanism: a `rex do` script kept alive by launchd, using `rex.on` events plus
a poll, setting tab labels with `session.set_window_label`.

auto_title.lua:

```lua
  rex.every(interval, function() M.pass(true) end)
  for _, event in ipairs({ "terminal.process_changed", "terminal.pwd_changed", "terminal.title_changed",
                           "window_created", "active_window_changed" }) do
    rex.on(event, soon)
  end
```

```lua
  for _, s in ipairs(list((rex.call("session.list") or {}).sessions)) do
    rex.session.attach{ session_id = s.session_id }
    local view = rex.session.view{ session_id = s.session_id }
```

```lua
        tab.proc = rex.block.call(TERMINAL, "process", { session_id = s.session_id, block_id = focused })
```

```lua
        local ok, err = rex.session.set_window_label{ session_id = tab.session_id,
                                                      window_id = tab.window_id,
                                                      label = action == "set" and tab.desired or "" }
```

Empty label resets to Rex's default; it tracks which labels it owns so a
manual rename wins. install.sh LaunchAgent command:

```sh
  wait='i=0; while [ $i -lt 60 ]; do "$0" --autostart=false server status >/dev/null 2>&1 && break; i=$((i+1)); sleep 0.2; done; exec "$0" --autostart=false do "$1" --all mode=watch'
```

---

## MarkusZoppelt/opencode-automations-rex (dashboard pane + palette)

Mechanism: a Rust TUI in a split pane, plus a Lua module adding an
"Automations" palette group built from `rex.ui.pick`/`rex.ui.input`. The
palette talks to the running pane via the binary (`rex.exec({bin, "send",
cmd})` -> unix socket). The pane reports OSC 7501 (multiple records), OSC 777
notifications, OSC 7577 resume, OSC 2 title, and draws with Kitty graphics.

rex/automations.lua, find-or-open a singleton pane by label:

```lua
  local function find()
    local r = rex.session.list_blocks{}
    for _, b in ipairs((r and r.blocks) or {}) do
      if b.label == o.label and b.placement == "placed" then
        return b.block_id
      end
    end
  end
```

```lua
    local id = find()
    if id then
      rex.session.focus_block{ block_id = id }
      return id, false
    end
    local r, err = rex.session.new_split{
      anchor_id = ctx.block_id,
      direction = "horizontal",
      side = "after",
      ratio = 1 - o.width,
      focus = true,
      layout = block(extra),
    }
```

Floating "glance" (Esc closes, program exits, layer goes):

```lua
      local r, err = rex.session.new_layer{
        bounds = { x = 0.38, y = 0.06, w = 0.58, h = 0.66 },
        focus = true,
        layout = block({ "--glance" }, o.label .. " Glance"),
      }
```

Multi-select picker:

```lua
      local on = rex.ui.pick{ title = "Which should run? - " .. counts(s), placeholder = "Filter automations", confirm = "Apply", multiple = true, items = items }
```

Resume trust (so Rex relaunches the pane after restart):

```lua
    rex.set("resume.trust.automations-rex", {
      command = { o.bin },
      flags = {
        ["--opencode"] = { "keep", values = 1 },
        ["--model"] = { "keep", values = 1 },
        ["--dark"] = "keep",
```

src/main.rs, per-item records and clearing:

```rust
            write!(out, "\x1b]7501;state=clear:id={id}\x1b\\")?;
```

```rust
            let mut seq = format!("\x1b]7501;state={}", r.state);
            if id.is_empty() {
                seq += ":app=opencode-automations";
            } else {
                seq += &format!(":id={id}");
            }
            if let Some(k) = r.kind {
                seq += &format!(":kind={k}");
            }
            if let Some(t) = &r.title {
                seq += &format!(":title={}", b64(t));
            }
            seq += &format!(":msg={}\x1b\\", b64(&r.msg));
```

Comment: "The root first: a record without app takes it from the root."

OSC 7577 resume (src/main.rs):

```rust
    let Ok(token) = std::env::var("OSC7577_TOKEN") else { return Ok(()) };
    ...
        Some(argv) => format!("pid={}:time={time}:argv={}", std::process::id(), argv.iter().map(|a| b64(a)).collect::<Vec<_>>().join(",")),
        None => format!("pid={}:time={time}:clear=1", std::process::id()),
    };
    let mac = sys::sha256_hex(format!("{body}:{token}").as_bytes());
    write!(out, "\x1b]7577;{body}:mac={mac}\x1b\\")?;
```

Notification and title:

```rust
                    write!(term.backend_mut(), "\x1b]777;notify;{title};{}\x1b\\", clean(&body, 400))?;
```

```rust
    write!(out, "\x1b]2;Automations\x1b\\")?;
```

Theme sync: sets OSC 11/10/4 on start, resets with OSC 104/110/111 on exit.
Kitty graphics: `\x1b_Ga=t,f=32,o=z,...` transmit, `a=p` place, `a=d` delete.
Comment in Lua: launched through the login shell, not `shell = "none"`,
because Rex checks that the pane's process is the trusted binary before
accepting the resume report.

---

## omenlog/notirex (notifications)

No Rex integration in code. A standalone macOS binary (Go + MyGo GPU UI)
showing a frameless, non-focusing, click-through HUD panel in a screen corner:

```sh
./bin/notirex --kind warning --message "Tests were skipped" --duration 4s
```

Usable from Rex Lua via `rex.exec({"notirex", "--message", ...})`. For
Rex-native notifications, prefer OSC 777/9 (Rex emits
`desktop_notification` and shows a system notification when Settings >
Notifications > Terminal notifications is on).

---

## Escape sequence reference (as used above)

| Purpose | Sequence |
|---|---|
| Program status | `ESC ] 7501 ; state=S[:app=A][:id=I][:kind=K][:progress=N][:title=B64][:msg=B64] ESC \` |
| Clear status | `ESC ] 7501 ; state=clear[:id=I] ESC \` |
| Progress bar | `ESC ] 9 ; 4 ; ...` (ConEmu style; event `progress_report`) |
| Notification | `ESC ] 777 ; notify ; TITLE ; BODY ESC \` (OSC 9 body-only also works) |
| Resume command | `ESC ] 7577 ; pid=P:time=T:argv=B64,B64...:mac=SHA256(body:OSC7577_TOKEN) ESC \` |
| Window title | `ESC ] 2 ; TEXT ESC \` (event `title_changed`) |
| CWD | OSC 7 `file://` URL, or OSC 9 / OSC 1337 plain path |

Limits seen: decoded msg 2048 bytes (clnkr caps 512 runes); hermes caps the
whole sequence at 4000 bytes and title at 64 chars.

---

## Reusable techniques for a kspaces port

1. Sidebar substitute, tiled: a singleton split found by label via
   `session.list_blocks` (`label == X and placement == "placed"`), focused if
   present else `new_split{anchor_id=ctx.block_id, side="before",
   direction="horizontal", ratio=...}`. Per tab, since splits live in a window.
2. Sidebar substitute, floating: an edge-anchored `new_layer` (bounds like
   `[0,0,0.22,1]`), toggled with `session.set_layer_state` "minimized"/"normal"
   instead of killing it; pass `size` and `disown_block` so the first frame is
   right and the app resizes it (rexuikit).
3. Rex already has a native sidebar with Activity driven by OSC 7501. Emitting
   per-worktree records (`id=` per item, `title=`, `msg=`, `kind=`) puts
   kspaces status into Rex's own tab indicators, session picker, hover card,
   Activity, and Dock badge with no UI code.
4. Follow state with one event stream: `rex events --all --json` (CLI) or
   `session.attach_all` over the WebSocket; re-read `session.view` on
   structural events, update cwd/title from `process_changed`/`title_changed`
   block events (ah, rexweb). Prefer the WebSocket for latency (rexuikit).
5. Command palette: `rex.action{name,title,category,keywords,args,run}` plus
   `rex.ui.pick` (single, multiple, allow_other) and `rex.ui.input` chains as
   forms (worktree creation wizard pattern in automations_new). Bind with
   `rex.bind`.
6. Palette -> running TUI: Lua calls the binary (`rex.exec({bin,"send",...})`)
   which talks to the pane over a unix socket (automations-rex), or uses
   `com.superlogical.terminal.write` to inject keys.
7. Tab titles: `session.set_window_label` (empty label restores default);
   track owned labels so manual renames win (rex-auto-title, ah).
8. Switching the app's visible tab: `rex --client APP_ID do session.select
   session_id=... window_id=...` (needs Remote Control); find APP_ID in
   `client.list` where `info.kind == "app"`.
9. Background daemon: `rex do script.lua --all mode=watch` under launchd,
   waiting on `rex --autostart=false server status` first.
10. Resume after restart: `rex.set("resume.trust.<name>", {command={bin},
    flags=...})` plus OSC 7577 with HMAC over `OSC7577_TOKEN`.
11. Gotchas: config-Lua `rex.exec` has the server's PATH (no git/rex);
    `rex do` has the caller's env. Default terminal size 80x24 until sized.
    Shell hooks should skip when the inherited `REX_BLOCK` belongs to an
    agent (check interactive).
12. Rich UI options: Kitty graphics inside a pane (automations-rex), a native
    window tracked over a placeholder pane (rexweb), or app patching via
    DYLD_INSERT_LIBRARIES (rexui, fragile, breaks on every Rex update).

---

# Rex third-party integrations: projects, worktrees, launchers

Sources cloned with `git clone --depth 1` into /tmp/awesome-rex-src/REPO and read
only. Snippets are copied from the files named. The originals contain non-ASCII
characters (middle dot, ellipsis, arrows). Here they appear as ` - ` and `...`.

Terms: in the API a "window" is a tab in the app, a "block" is a pane, and a
"layer" is a floating pane group. `ctx` (the first argument of an action's `run`)
carries `session_id`, `block_id`, `client_id`, `origin` ("key", "palette", ...)
and `server` (set when the focused session is on another host).

---

## almonk/rex-projects

Mechanism: one Lua module (`projects.lua`) loaded from `init.lua`. It registers
palette actions with `rex.action`, binds a key with `rex.bind`, and runs every
prompt through native pickers (`rex.ui.pick`, `rex.ui.input`). Git and `find` run
through `rex.exec` with argv lists, no shell. State lives in `projects.json`,
written with `io.open` and `rex.json.encode`.

Flow: pick project -> pick checkout (current, existing worktree, "New worktree...")
-> input branch -> pick base -> `session.create` -> `session.select` on the client.
It does not look for an existing session. Every run creates a new one, labelled
`project - branch`, with a tab labelled "shell".

Feature-detect `rex.ui` (`projects.lua`):
```lua
local has_ui, ui = pcall(function() return rex.ui end)
if not has_ui or ui == nil then
  return M
end
```

Picker with typed free text (`allow_other`) returning a table (`projects.lua`):
```lua
    local picked, why = rex.ui.pick{
      title = "Add project",
      placeholder = short(dir) .. "/  (type a path to jump)",
      allow_other = true,
      items = rows,
    }
    if picked == nil then return nil, why end
    if type(picked) == "table" then
      -- The person typed a path instead of choosing a row.
      local typed = expand(picked.text or "")
```
Rows are `{ id, title, subtitle, icon = "folder"|"plus"|... }`.

Input prompt (`projects.lua`):
```lua
    branch, why = rex.ui.input{
      title = "New worktree in " .. name,
      placeholder = "Branch name",
      confirm = "Create worktree",
    }
```

Session creation and switching (`projects.lua`):
```lua
  local session, failed = rex.call("session.create", {
    label = label,
    initial_windows = { {
      window_label = "shell",
      layout = rex.layout.block{
        flavor = "com.superlogical.terminal.shell",
        options = { cwd = dir },
      },
    } },
  })
  if session == nil then error(failed, 0) end

  -- Creating a session does not show it. Ask the app to switch to it.
  rex.client.queue("session.select", { session_id = session.session_id })
```

Action registration and rebindable key (`projects.lua`):
```lua
rex.action{
  name = "new_project_session",
  title = "New Session in Project...",
  description = "Choose a project, then a checkout or a new worktree, and start a session there",
  category = "Projects",
  keywords = "worktree branch repository folder thread add project",
  run = run,
}
...
  if bound_key ~= nil then pcall(rex.unbind, bound_key) end
  ...
    rex.bind(key, "new_project_session")
```

Refuses remote sessions: `if ctx ~= nil and ctx.server ~= nil then fail(...)`.

---

## jeremyhiggs/worktree-launcher

Mechanism: Lua module `apps/rex/worktree_launcher.lua` plus a Go helper binary.
Lua owns the Rex side (actions, pickers, session lookup and creation). Git and
Worktrunk logic lives in the helper, called as a JSON-over-stdin RPC through
`rex.exec`. A "Launch Panel" action spawns a SwiftUI/Fyne desktop window
(detached `rex.exec.start`). The window calls back into Rex with
`rex --server ENDPOINT do ACTION -s SESSION --args - --json`. Remote hosts are
reached with `rex.servers()` and `rex.server(label).call("client.action", ...)`,
which runs the same action on the other server.

Helper RPC (`apps/rex/worktree_launcher.lua`):
```lua
    return { helper, "rex-api", "--request", "-" }, {
      stdin = checked(rex.json.encode(args)),
      env = env,
      timeout = timeout or 23,
    }
...
  local function request(operation, args, timeout) return response(rex.exec(request_command(operation, args, timeout))) end
```

Finding an existing session for a checkout. It does not match by label. It walks
every session's terminals, reads each foreground process cwd, then asks git for
each path's identity. If several sessions match, the focused one wins
(`apps/rex/worktree_launcher.lua`):
```lua
    local listed, err = rex.call("session.list", {})
    ...
      local view, view_err = rex.session.view({ session_id = session.session_id })
      if not view and not scoped then
        -- Scripts run from the CLI may start without a session attachment.
        local attached, attach_err = rex.call("session.attach_all", { event_scope = "session" })
```
```lua
local function terminal_directory(session_id, block_id)
  local process = rex.call(terminal .. ".process", {
    session_id = session_id,
    block_id = block_id,
    args = {},
  })
  if process and not process.last_exit and process.foreground then return process.foreground.cwd end
end
```
Terminal blocks are told apart by `block.creator_name == "com.superlogical.terminal"`
and `block.host_id == host_id`.

New tab in an existing session, else a new session (`apps/rex/worktree_launcher.lua`):
```lua
    local window = {
      window_label = program == "shell" and "Shell" or program,
      layout = rex.layout.block({ flavor = shell, options = options }),
    }
    ...
      window.session_id = session_id
      opened, err = rex.session.new_window(window)
    else
      created, err = rex.call("session.create", {
        label = session_label(plan.project, plan.name),
        initial_windows = { window },
      })
```
To run an agent instead of a shell, it sets `options.shell, options.command = "none", argv`.
Session label: `project.label .. " - " .. branch`, truncated to 128 bytes.

Select only when a human triggered it (`apps/rex/worktree_launcher.lua`):
```lua
    if opened.window_id and ctx.client_id and (ctx.origin == "palette" or ctx.origin == "key") then
      rex.client.queue("session.select", { session_id = opened.session_id, window_id = opened.window_id })
```

Actions take typed args, so the same action works from the palette and from
`rex do` (`apps/rex/worktree_launcher.lua`):
```lua
      args = {
      checkout = "string?",
      branch = "string?",
      execute = "string?",
      ...
      dry_run = "boolean?",
```
README: `rex do worktrees_create --json checkout=/projects/api branch=feature/search base=refs/heads/main dry_run=true`.

Remote host fan-out (`apps/rex/worktree_launcher.lua`):
```lua
    local ok, remote = pcall(rex.server, label)
    if not ok then return nil, remote end
    return remote.call(method, arguments)
...
      local result, err = call_remote(label, "client.action", { action = "worktrees_backend", args = parameters })
...
    for _, label in ipairs(rex.servers and rex.servers() or {}) do
```
Long Git work returns an operation ID and is polled, to fit Rex's limits (30 s per
action, 10 s per remote relay).

External window drives Rex through the CLI (`apps/rex/panel.go`):
```go
	out, err = run(args, "--server", server.Endpoint, "do", action, "-s", options.SessionID, "--args", "-", "--json")
...
	_, err = run(nil, "--server", server.Endpoint, "-C", options.ClientID, "do", "session.select",
		"session_id="+opened.Session, "window_id="+opened.Window, "--json")
```
It checks `whoami --json` (`endpoint`, `instance_id`) against what the Lua action
passed, so the window fails if the server restarted in between.

Other APIs used: `client.inspect` (whether the client is a local unix-socket app on
macos/linux), `server.status` (`host_id`, `instance_id`), and
`terminal .. ".format"` with `{format="vt", extra_palette=true}` to read the pane's
ANSI palette for theming the external window. Desktop notifications go through
`osascript` / `notify-send`.

---

## alde/git-wt

Mechanism: `rex/git-wt.lua` (symlinked by `setup.sh --rex`) plus a Python CLI
`git-wt` that emits JSON (`--list-all`). The action shows `rex.ui.pick`, then finds
or creates the session and tab by label. Cleanup runs as a split pane that runs
the CLI. The CLI reports progress with OSC 7501 and sends a notification with
OSC 777.

Mapping: one session per repository (label = repo short name), one tab per worktree
(label = branch, or the directory name when detached). Existing sessions and tabs
are found by label (`rex/git-wt.lua`):
```lua
local function find_repo_session(worktree)
  return find_by_label(assert(rex.call("session.list")).sessions, worktree.repo)
end

-- Methods on another session need this connection attached to it first;
-- attaching again is harmless and returns the session's current view.
local function session_view(session)
  return assert(rex.call("session.attach", { session_id = session.session_id })).view
end
```
```lua
  local window = find_by_label(session_view(session).windows, label) or assert(rex.call("session.new_window", {
    session_id = session.session_id,
    window_label = label,
    layout = shell_in(worktree.path),
  }))
  return session.session_id, window.window_id
...
    rex.client.queue("session.select", { session_id = session_id, window_id = window_id })
```

Split pane that runs a command and closes when it exits (`rex/git-wt.lua`):
```lua
  assert(rex.session.new_split{
    anchor_id = ctx.block_id,
    direction = "vertical",
    side = "after",
    focus = true,
    layout = rex.layout.block{
      flavor = SHELL,
      label = "git-wt clean",
      options = { command = CLEANUP_COMMAND, cwd = HOME },
    },
  })
```

Program status protocol from a child process (`git-wt`, Python):
```python
    fields = [f"state={state}", f"app={STATUS_APP}"]
    ...
        fields.append("msg=" + base64.b64encode(message.encode()).decode())
    sys.stderr.write("\033]7501;" + ":".join(fields) + "\033\\")
...
    sys.stderr.write(f"\033]777;notify;{STATUS_APP};{text}\033\\")
```

---

## samuelho-dev/rex-worktrees

Mechanism: Lua only (`lua/rex-worktrees.lua`). It is installed on every machine.
It talks to other machines through `rex.server(label).call(...)`, including
`client.action` to run a hidden data action (`worktrees_data`) that is registered
on each machine. A single looping `rex.ui.pick` acts as a form: "Project:",
"Machine:" and "Session:" rows re-open sub-pickers, and free text creates a
worktree or clones a URL. Worktree creation runs inside the new tab as a shell
script, so git output and password prompts are visible there.

Picker-as-form (`lua/rex-worktrees.lua`):
```lua
    local choice, why = rex.ui.pick{
      title = s.notice or ((s.repo and basename(s.repo.project) or "Open Worktree") .. " - " .. s.machine.label),
      placeholder = "Type a worktree name or GitHub URL",
      confirm = s.repo and "Create & open" or "Clone & open",
      allow_other = true,
      items = main_rows(s),
    }
```
```lua
  rows[#rows + 1] = { id = "project", title = "Project: " .. (s.repo and basename(s.repo.project) or "none"), icon = "folder" }
  rows[#rows + 1] = { id = "machine", title = "Machine: " .. s.machine.label, icon = "server" }
  rows[#rows + 1] = { id = "session", title = "Session: " .. (s.session or "new"), icon = "terminal" }
```
Rows can carry `detail = "current"`.

Session lookup by label, preferring the caller's session; attach before adding a
tab (`lua/rex-worktrees.lua`):
```lua
  for _, x in ipairs(sessions(ctx, s.machine)) do
    -- Prefer the session the action came from when two share a name.
    if x.label == name and (session_id == nil or x.session_id == ctx.session_id) then
      session_id = x.session_id
    end
  end
  if session_id then
    -- A connection must be attached to a session to add to it.
    pcall(api, ctx, s.machine, "session.attach", { session_id = session_id })
    window_id = api(ctx, s.machine, "session.new_window",
      { session_id = session_id, window_label = label, layout = layout, focus = true }).window_id
```

Tab running a script that stays open on failure (`lua/rex-worktrees.lua`):
```lua
    local argv = { "/bin/sh", "-c", script, "sh", ... }
    ...
    options.command, options.shell, options.exit = argv, "none", { on_completion = false }
```

The focused pane's cwd (`lua/rex-worktrees.lua`):
```lua
  local pwd = ctx.block_id and rex.block.call("com.superlogical.terminal", "pwd", { block_id = ctx.block_id })
  local dir = pwd and type(pwd.pwd) == "string" and (pwd.pwd:match("^file://[^/]*(/.*)$") or pwd.pwd:match("^/.*"))
```

When `ctx.server` is set, the action has no Lua handle on its own server and
falls back to the CLI:
`{ "rex", "api", "call", method, rex.json.encode(args) }` with `-s SESSION`.

---

## haxybaxy/rex-worktrunk

Mechanism: Lua module (`init.lua`) plus a bash/fzf picker script (`worktrunk.sh`).
It has two picker modes:
- `picker = "float"` (default): opens a floating terminal layer that runs the fzf
  script. The script calls back with `rex do worktree_go path=...`.
- `picker = "native"`: `rex.ui.pick`, falling back to the float when the app cannot
  prompt.

Sessions are tracked by worktree path in a registry file, never by label. Group
mode is `session` (one session per worktree) or `tab` (one session per repository,
one tab per worktree).

Floating layer running a TUI (`init.lua`):
```lua
  local layer, err = rex.session.new_layer{
    bounds = M.options.bounds,
    focus  = true,
    layout = {
      block = {
        flavor  = SHELL_FLAVOR,
        label   = label,
        options = { command = command, cwd = cwd },
      },
    },
  }
  if err ~= nil then raise(tostring(err)) end
  picker.layer_id = layer.layer_id
```
Bounds are fractions of the window: `{ 0.15, 0.1, 0.7, 0.8 }` (x, y, w, h). The
previous float closes with `rex.session.close_layer{ layer_id = ... }`.

The float hands results back through actions with args (`init.lua`, `worktrunk.sh`):
```lua
    args        = { path = "string", from = "string?", branch = "string?", main = "string?" },
    run = function(ctx, args) return M.go(ctx, args.path, args) end,
```
```bash
    if ! rex do worktree_go "${goargs[@]}" >/dev/null; then
```

Selecting a session when the action did not come from the app (`init.lua`).
This needs the app's "Remote Control" setting:
```lua
  if ctx.origin == "key" or ctx.origin == "palette" then
    -- The app ran this action, so it accepts the request as is.
    rex.client.queue("session.select", target)
    return
  end
  -- Run from the CLI or a script: ask the app(s) viewing this session, else
  -- any app. The app accepts this only with Remote Control on.
  local apps = rex.call("client.list", { kinds = { "app" }, session_id = ctx.session_id })
  ...
    local _, err = rex.call("client.perform", {
      client_id = client.client_id,
      action    = "session.select",
      args      = target,
      origin    = ctx.origin,
    })
```

Registry rationale and format (`init.lua`):
```lua
-- Which session belongs to which worktree. Rex keeps no data of its own on a
-- session, and a key-bound action runs in the app while `rex do` runs on the
-- server, so the plugin keeps it in a file both can read:
--
--   $XDG_STATE_HOME/rex-worktrunk/sessions        (~/.local/state by default)
```
Each line holds path, session_id, origin session, then `adopted`/`repo`, and the
window_ids in tab mode. Stale entries are pruned against `session.list`. The
session a picker runs from is "adopted" for its worktree and never closed.

Native prompt failure reasons (`init.lua`):
```lua
  local answer, why, detail = rex.ui.pick(prompt)
  if answer ~= nil then return answer end
  if why == "cancelled" or why == "timeout" then return nil end
  if why == "unsupported" or why == "no_client" then
  ...
  if why == "busy" then raise("Rex is already asking something") end
```
It also says not to call `rex.ui.*` inside `pcall`, because Rex can only pause an
action outside one.

Other APIs used: `rex.block.call(TERMINAL_CREATOR, "process", {block_id})`
(`foreground.cwd`), `session.destroy`, `session.close_window`, and the
`label`/`layout`/`on_created` hooks, which return `rex.layout.horizontal(0.6, a, b)`.

---

## nicosuave/rex-launch

Mechanism: a small Lua module (`lua/rex-launch.lua`) registers `new_task`. The
action opens a floating layer that runs a Rust TUI binary, passing `ctx.client_id`.
The TUI does everything else with the `rex` CLI: `ls --json`, `new`,
`window new`, `-C CLIENT do session.select`, `hosts --json`, `-S HOST`. Remote
project discovery runs a throwaway session on the host and reads its output with
`rex wait` and `rex capture`.

Popup sized in cells, converted to window fractions from the focused pane
(`lua/rex-launch.lua`):
```lua
  local view = rex.session.view{}
  local rect = view and find_rect(view.windows, ctx.block_id)
  local size = rect and rex.block.call(TERMINAL, "size", { block_id = ctx.block_id })
  if size == nil then return fallback end
  local window_columns = size.columns / rect[3]
  local window_rows = size.rows / rect[4]
```
```lua
      -- No window_id: a layer created with one was placed but not drawn by
      -- the Rex app, while one in the active window was.
      local _, err = rex.session.new_layer{
        bounds = popup_bounds(ctx, opts),
        focus  = true,
        layout = {
          block = {
            flavor  = TERMINAL .. ".shell",
            label   = "new task",
            options = {
              command = { opts.bin, "--client", ctx.client_id or "" },
```
The popup closes when the program exits.

Session per project (matched by label, case-insensitive), tab per branch
(`src/launch.rs`):
```rust
            Some(id) => vec![
                "window".into(),
                "new".into(),
                "-s".into(),
                id.into(),
                self.branch.clone(),
            ],
            None => vec![
                "new".into(),
                self.session.clone(),
                "--window".into(),
                self.branch.clone(),
            ],
        };
        args.extend(["-c".into(), self.repo.clone(), "--json".into(), "--".into()]);
```
```rust
        let sessions = rex_json(host, &["ls", "--json"])?;
```
```rust
    run(rex(None).args(["-C", client, "do", "session.select", &session, &window])).map(drop)
```
Output fields used: `session_id`, `initial_windows[0].window_id`,
`initial_windows[0].block_ids[0]`, `window_id`. Host labels come from
`rex hosts --json` -> `hosts[].host.label`. The CLI is found through `$REX_BIN_DIR/rex`.

Remote scan in a throwaway session (`src/discover.rs`):
```rust
        "new",
        "rex-launch-scan",
        "--keep-open",
        "--shell=none",
        "--json",
        "--",
...
        launch::run(launch::rex(Some(host)).args(["wait", "-s", session, block, "--for", "60s"]))
...
                        .args(["capture", "-s", session, "-b", block, "--unwrap"]),
...
    let _ = launch::run(launch::rex(Some(host)).args(["kill", session]));
```

---

## johnstegeman/rex-config

Mechanism: Lua (`init.lua`, about 2200 lines) with one action, `work_new`. It
asks six sequential `rex.ui.pick` / `rex.ui.input` questions (bead, branch,
worktree, base, agent, prompt). Each answer can also come in as an action arg, so
`rex do work_new bead=<id> ...` skips that prompt. Worktree creation runs in the
new tab through a generated shell wrapper (`new-work.sh`).

Mapping: one session per project, labelled with the project name. When the
plugin creates it, it gets a first tab "main" in the main checkout. Then one tab
per branch, labelled with the branch. If a tab with that label exists, it is
selected and nothing is created.

Args as JSON schema (`init.lua`):
```lua
    args = {
      type = "object",
      properties = {
        -- An id, or the empty string for "no bead".
        bead = { type = "string" },
        title = { type = "string" },
        branch = { type = "string" },
```

Label matching (`init.lua`):
```lua
function M.session_for(sessions, project)
  for _, session in ipairs(type(sessions) == "table" and sessions or {}) do
    if type(session) == "table" and session.label == project
      and type(session.session_id) == "string" then
      return session.session_id
```
`M.find_tab(windows, label)` matches `window.label` exactly on the view returned
by `session.attach`.

Attach-view quirk (`init.lua`):
```lua
  -- A view without windows is a session with none: the server leaves an empty
  -- list out (measured: a session created with no windows answers attach with
  -- label, revision and session_id only), so this is where the first tab comes
  -- from.
```

Select logic: `rex.client.queue("session.select", args)` when
`ctx.origin == "key" or "palette"`, else `client.list {kinds={"app"}}` plus
`client.perform`, the same as rex-worktrunk.

---

## nicolaair/rex-presets

Mechanism: a Lua preset library (`rex_presets/*.lua`), enabled with
`require("rex_presets").setup{...}`, plus an optional event tracker. The tracker is
a long-running Lua script started as `rex do --autostart=false SCRIPT --all k=v`.
It subscribes with `rex.on`, keeps state, and writes a snapshot file. Actions read
that file later.

Long-running event script (`rex_presets/scripts/attention_tracker.lua`):
```lua
local root = rex.args.root
...
rex.on("terminal.program_status_changed", function(ctx, ev)
  local payload = ev.payload or {}
  local record = ev.record or payload.record
...
rex.on("block_closed", function(ctx, ev)
...
rex.on("active_window_changed", function(ctx, ev)
...
rex.every(30, function()
  local connected, err = call.try("session.list", {})
  if not connected then
    rex.log("error", "attention_tracker: session.list failed: " .. tostring(err))
    rex.stop(1)
```
It debounces writes with `rex.after(0.2, fn)` and `handle:cancel()`. Script args
are passed as `key=value` and read from `rex.args`.

Launcher loop (`bin/rex-presets-tracker`):
```sh
set -- do --autostart=false "$root/$script" --all "root=$root" "state_dir=$dir"
...
while :; do
  run_child "$rex" "$@" || true
  run_child sleep 15
done
```
It finds the CLI through `REX_BIN`, then `PATH`, then
`~/Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex`.

Program status scan across all sessions (`rex_presets/lib/status.lua`):
```lua
      if block.creator_name == "com.superlogical.terminal" then
        local status = call.try("block.method", {
          session_id = session_id,
          block_id = block.block_id,
          method = "program_status",
        })
```
pwd uses the same pattern: `block.method` with `method = "pwd"` returns a
`file://` URL.

Tab after the current one (`rex_presets/lib/tabs.lua`):
```lua
  local created = call.must(label, "session.new_window", {
    session_id = session_id,
    focus = false,
    window_label = spec.window_label,
    layout = rex.layout.block({
      flavor = "com.superlogical.terminal.shell",
      options = { cwd = spec.cwd, initial_input = spec.initial_input },
    }),
  })
  if follower then
    call.must(label, "session.move_window", {
      session_id = session_id,
      window_id = created.window_id,
      before_window_id = follower,
    })
  end
```
`initial_input` types the agent command into the new shell.

Select race workaround (`rex_presets/lib/client.lua`):
```lua
-- Ask the client to show a window. The server-side focus change always works; the client's own
-- select sometimes ran before it had applied the new view and was skipped, so hold the action back
-- briefly (queued client actions start after run returns) to let the view events reach it first.
```
It runs `sleep 0.15` through `rex.exec`, then `rex.client.queue("session.select", ...)`.

---

## snipeship/rexkit

Mechanism: a large Lua layer (`lua/`) plus one Go binary. Each tool (Go to,
Files, Hints, Keys, Rename, ...) runs as the Go binary in a floating layer that
Lua opens. Lua passes the tool `--session`, `--origin-block`, `--origin-window`,
`--client` and a state dir. Keys go through custom modes (`rex.mode`, bindings
`mode/key`). While a tool is open, a "picker" mode routes Enter and Esc to Lua
actions. Those actions write key bytes to the tool and read its JSON result from
the state dir (a "handshake"). Lua then applies the result: focus a block, run
`session.select`, or invoke an action. The Go side reaches Rex through the CLI
(`rex api call METHOD -`, `rex do - --json`) and streams events through a
long-running `rex do - --all` Lua script.

Float with a program and auto-close (`lua/tools.lua`):
```lua
  local function terminal_layout(label, command, cwd, exit)
    return rex.layout.block { flavor = app.SHELL, label = label,
      options = { shell = "none", login = false, command = command, cwd = cwd or app.home,
        exit = exit or { on_completion = true } } }
  end
...
    local created = app.call("session.new_layer", { session_id = ctx.session_id, window_id = origin.window.window_id,
      bounds = spec.bounds, focus = not spec.unfocused, layout = terminal_layout(spec.label, spec.command, spec.cwd) })
    return { block_id = created.block_ids[1], layer_id = created.layer_id }
```
Floats are labelled `rexkit:<tool>`. After a config reload it finds its own
floats again by `layer.kind == "floating"` plus the label prefix.

Modes and mode-scoped binds (`lua/modes.lua`, `lua/core.lua`, `lua/tools.lua`):
```lua
    rex.mode(mode.name, { exclusive = mode.once == true })
    local enter = { name = mode.name, once = mode.once }
    app.bind(nil, mode.key, "client.mode.enter", enter)
```
```lua
    rex.bind(mode and (mode .. "/" .. key) or key, action, args)
```
```lua
    rex.mode("picker", { exclusive = false })
    app.bind("picker", "enter", "rexkit_commit", { key = "enter" })
    app.bind("picker", "escape", "rexkit_dismiss", { key = "escape" })
```
`rex.bindings()` lists the current bindings. Client actions queued from Lua
include `client.mode.enter`, `client.mode.exit_all`, `pane.send_key`, and
`session.select`. `rex.invoke(name, args)` runs another action in-process. Its
comment notes that `rex.invoke` drops client actions queued by the invoked action.

Applying a tool's result (`lua/tools.lua`):
```lua
        rex.call("session.focus_block", { session_id = result.session_id, block_id = result.block_id })
      end
      app.queue(ctx, "session.select", { session_id = result.session_id, window_id = result.window_id })
```

Toast: a small unfocused float in the top-right corner that runs `rexkit toast`
and exits on completion (`lua/tools.lua`):
```lua
    local bounds = { round(1 - w), 0, w, h }
    rex.call("session.new_layer", { session_id = sid, window_id = window.window_id, bounds = bounds, focus = false,
      layout = terminal_layout("rexkit:toast", argv, nil, { on_completion = true, quick_exit_threshold_ms = 0 }) })
```

Event stream for an external program (`internal/rex/lua/watch.lua`, fed on stdin to
`rex do - --all`):
```lua
local events = {
  "session_created", "session_destroyed", "session_label_changed", "session_view_changed",
  "window_created", "window_closed", "window_label_changed", "active_window_changed",
  "block_created", "block_closed",
  "terminal.program_status_changed", "terminal.program_status_removed",
  "terminal.pwd_changed", "terminal.process_changed", "terminal.child_exited",
  "keymap_changed",
}
for _, name in ipairs(events) do
  rex.on(name, function(ev)
    print(rex.json.encode({type = name, session_id = ev.session_id, block_id = ev.block_id}))
  end)
end
-- A tick now and then: once the reader is gone, printing it fails and the
-- script ends, so a watcher that was killed leaves no script behind.
rex.every(30, function() print(rex.json.encode({type = "tick"})) end)
```
The comment skips `terminal.title_changed` because programs that animate their
title would flood it.

One-shot inventory script (`internal/rex/lua/collect.lua`). In one CLI process it
runs `session.list`, `session.attach` for each session, then `block.method`
`process`, `program_status` and `title` for each terminal block.

Go client (`internal/rex/client.go`, `methods.go`):
```go
	stdout, err := c.exec(ctx, method, in, "api", "call", method, "-")
...
	req := object{"client_id": client, "action": action, "origin": "api"}
	...
	return c.Call(ctx, "client.perform", req, nil)
```

---

## gcacoutinho/rex-hatch

Mechanism: a palette action opens a floating layer that runs a zsh+fzf script. The
script lists projects, finds the session by label with `rex ls --json | jq`,
selects it with `rex do session.select`, or builds a new one. The builder runs as
a Lua script under `rex do hatch.lua dir=...`, reads a per-repo `.rex-egg.lua`
layout, and builds it by shelling out to the `rex` CLI from inside Lua.

Action -> float (`init-snippet.lua`):
```lua
    local result, err = rex.session.new_layer({
      bounds = { 0.15, 0.15, 0.7, 0.7 },
      focus = true,
      layout = rex.layout.block({
        flavor = "com.superlogical.terminal.shell",
        options = {
          command = { "/bin/zsh", os.getenv("HOME") .. "/.config/rex/pick-project.sh" },
        },
      }),
    })
```

Find or create from the shell (`pick-project.sh`, `select-session.sh`):
```sh
session=$(rex ls --json | jq -r --arg label "$label" '[.sessions[] | select(.label == $label)][0].session_id // empty')
if [[ -z "$session" ]]; then
    # Hatch, rather than rex new, preserves the project's .rex-egg.lua layout.
    rex do "${0:A:h}/hatch.lua" dir="$dir" name="$label"
else
    "${0:A:h}/select-session.sh" "$session" "$label"
fi
```
```sh
rex do session.select session_id="$1"
```

Building tabs and splits with CLI subcommands (`hatch.lua`):
```lua
  local res = rexj(cat({
    "split", "-s", sid, "-b", block, "--split", node.split or "right",
    "--ratio", tostring(node.ratio or 50), "--focus=false",
  }, term_args(first_leaf(kids[2]), root)))
...
  local s = rexj(cat({ "new", name, "--window", w.name or "main" }, term_args(first_leaf(w), root)))
...
      { "window", "new", w2.name or "window", "-s", sid, "--focus=false" },
...
rex_cli({ "focus", "-s", sid, "1" })
rex_cli({ "do", "session.select", "session_id=" .. sid })
```
`term_args` builds `-c CWD -- sh -c CMD`. A comment says `--json` must come before
`--`. The layout file is loaded as data with `setfenv(chunk, {})`.

---

## rbobillot/lazyrex

Mechanism: a standalone Go TUI (lazygit style). It does not use Lua at all.
Everything goes through the `rex` CLI with `--json`, against the local server,
`-S HOST`, or SSH targets. Live updates come from a supervised
`rex events --all --json` stream. It is the most complete catalogue of read-only
CLI commands among these projects.

Commands (`pkg/rex/commands.go`):
```go
func (Commands) Whoami() Cmd       { return Cmd{Args: []string{"whoami", "--json"}} }
func (Commands) ServerStatus() Cmd { return Cmd{Args: []string{"server", "status", "--json"}} }
func (Commands) Ls() Cmd           { return Cmd{Args: []string{"ls", "--json"}} }
func (Commands) ClientLs() Cmd     { return Cmd{Args: []string{"client", "ls", "--all", "--json"}} }
func (Commands) HostsList() Cmd    { return Cmd{Args: []string{"hosts", "list", "--json"}} }
...
	return Cmd{Args: []string{"events", "--all", "--json"}, Kind: KindStream}
...
	return Cmd{Args: []string{"block", "ls", "-s", string(s), "--json"}}
	return Cmd{Args: []string{"window", "focus", "-s", string(s), string(w)}, Kind: KindMutate}
	return Cmd{Args: []string{"capture", "-s", string(s), "-b", string(b), "--format=" + format}}
	return Cmd{Args: []string{"-C", string(cl), "actions", "--json"}}
	return Cmd{Args: []string{"api", "describe", method, "--json"}}
```
`new NAME --cwd=DIR --json`, `kill SESSION`, `window new|rename|close -s S`,
`block rename|close|focus|call|inspect`, `session inspect S --json`,
`keymap --json`, and `actions --json` are there too.

Event line shape (`testdata/events.ndjson`):
```
{"type":"session_created","payload":{"session_id":"session:03cccc"}}
{"type":"session_event","payload":{"session_id":"session:01aaaa","event":{"type":"window_created","window_id":"window:01w3"}}}
{"type":"session_event","payload":{"session_id":"session:01aaaa","event":{"type":"block_event","payload":{"block_id":"block:01b1","creator_name":"terminal","name":"child_exited","payload":{"exit_code":3,"error":""}}}}}
```
Session-level events are wrapped in `session_event`. Block events nest
`block_event{creator_name, name}`. `rex ls --json` gives
`{"sessions":[{"session_id","label"}]}`. `client ls --all --json` gives clients
with `info.kind` ("app" or "cli"). Labels can contain escape sequences, so lazyrex
sanitizes them before display.

Switching the app: `ClientDo(id, "session.select", "session_id="+s)`, which is
`rex -C CLIENT do session.select session_id=...`. It runs only after checking
that the client offers that action (`-C CLIENT actions --json`).

---

## alienxp03/raptor

Mechanism: Lua plugin (`init.lua`) plus a Swift backend and native macOS panel.
The main action builds a `rex.ui.pick` from a catalog that the backend returns.
The backend is called as JSON-RPC through `rex.exec({bin, "api"}, {stdin=...})`.
A "Full picker" row and the rich forms (worktree, PR) launch a native Mac panel
process instead. Live activity comes from a persistent `rex do --all` Lua script
that the Swift side starts. The docs list which data Rex does not expose
(see below).

Catalog -> native picker (`init.lua`):
```lua
		local catalog = api_request(ctx, "sessions", { query = "" })
		...
			-- Reserve one of Rex's 2,000 rows for access to the richer UI.
			if index > 1999 then break end
		...
			items[#items + 1] = {
				id = id, title = entry.label, subtitle = subtitle,
				icon = entry.is_pinned and "star" or (entry.kind == "dir" and "folder" or "terminal"),
				detail = table.concat(details, " - "),
			}
```
```lua
			if entry.is_local then
				-- A nested CLI client action deadlocks while this action is running.
				rex.client.queue("session.select", { session_id = entry.session_id })
```

Resolving the client when a key binding omits it (`init.lua`):
```lua
		if ctx.client_id == nil and ctx.block_id then
			local origin = rex.session.describe_block({ block_id = ctx.block_id })
			if origin and origin.block and origin.block.owner then
				...
				resolved.client_id = origin.block.owner
```

Event subscription with a readiness ack (`Sources/RaptorRex/EventsScript.swift`, an
embedded Lua string):
```lua
for _, name in ipairs({
 "program_status_changed", "program_status_removed", "pwd_changed",
 "process_changed", "child_exited", "title_changed"
}) do
 rex.on("terminal." .. name, function()
  publish("activity_changed")
 end)
end
for _, name in ipairs({
 "session_created", "session_destroyed", "session_moved",
 "session_label_changed", "session_view_changed", "active_window_changed",
 "window_created", "window_closed", "window_label_changed", "block_closed",
 "hosts_changed", "tailscale_status_changed"
}) do
 rex.on(name, function() publish(name) end)
end
local attached, err = rex.call("session.attach_all", {event_scope="all"})
if not attached then error(tostring(err), 0) end
publish("raptor_ready")
```
`publish` writes to `io.stdout` and calls `rex.stop(0)` when the write fails,
which happens once the reader has gone. Each event only triggers a fresh snapshot.
Payloads are not trusted.

Documented API gaps (`docs/rex-api.md`):
```
- **UI theme:** no active UI-palette getter.
- **Last-session/pane history:** no equivalent MRU-toggle API.
- **Session recent-use order:** no last-used timestamp or selected-session event.
- **Completion seen state:** no public receipt getter/event.
- **Native panel lifecycle, geometry, and IPC:** platform integration outside the Rex server API.
```
Raptor reads the app's private `com.superlogical.rex` defaults
(`Workspace.programActivitySeen`) for the unread state, and does not fall back
when that read fails. Pins are actions `raptor_pin_1`..`raptor_pin_9` bound to
`ctrl+cmd+1..9`.

---

## Reusable techniques

1. Integration shape. A thin Lua module registers `rex.action{name,title,category,
   keywords,args,run}` and binds keys with `rex.bind(key, action[, args])`. Heavy
   logic lives in an external binary, called with
   `rex.exec(argv, {stdin=json, timeout=N, env=...})` and returning JSON. Seen in
   worktree-launcher, raptor, git-wt, rexkit.
2. No sidebar? Use a floating layer:
   `rex.session.new_layer{bounds={x,y,w,h fractions}, focus=true,
   layout=rex.layout.block{flavor="com.superlogical.terminal.shell",
   options={command=argv, shell="none", exit={on_completion=true}}}}`. A full TUI
   runs inside it and the layer closes when the program exits. Size it in cells
   with `rex.block.call(TERMINAL,"size")` plus the block rect from
   `rex.session.view{}`. Omit `window_id` so the app draws it. Keep `layer_id` to
   `close_layer` or replace it. Label floats (`rexkit:goto`) to find them after a
   reload. Seen in rex-worktrunk, rex-launch, rex-hatch, rexkit.
3. A side pane is also possible:
   `rex.session.new_split{anchor_id=ctx.block_id, direction, side, focus, layout}`
   (git-wt), or the CLI form `rex split -s S -b B --split right --ratio 30`
   (hatch).
4. Native pickers: `rex.ui.pick{title, placeholder, items={id,title,subtitle,
   detail,icon}, allow_other=true, confirm}` returns an id, `{text=...}` for typed
   input, or `nil, why` (cancelled, timeout, unsupported, no_client, busy).
   `rex.ui.input{title, placeholder, confirm}`. There is a 2000-row cap. Do not
   call these inside `pcall`. Feature-detect `rex.ui`. A looping pick with
   "Field: value" rows can act as a form (rex-worktrees).
5. Mapping. The common choice is one session per project/repo (label = repo name)
   and one tab per worktree (`window_label` = branch). Find sessions with
   `session.list` -> `sessions[].label`. Find tabs with `session.attach` ->
   `view.windows[].label` (attach first, or calls on another session fail; an
   empty session has no `windows` key). For robustness, match by path instead:
   either a registry file of path -> session_id/window_id (rex-worktrunk) or the
   terminals' cwd (`com.superlogical.terminal.process` -> `foreground.cwd`, or
   `block.method pwd` -> file:// URL) (worktree-launcher).
6. Create: `rex.call("session.create", {label, initial_windows={{window_label,
   layout}}})` returns `session_id`, `initial_windows[1].window_id`,
   `.block_ids[1]`. Add a tab with `session.new_window{session_id, window_label,
   layout, focus}`. Reorder with `session.move_window{before_window_id}` and focus
   with `session.focus_window`. `options.initial_input` types a command into a
   new shell.
7. Switch the app: from a key or palette action
   (`ctx.origin == "key"|"palette"`), use `rex.client.queue("session.select",
   {session_id, window_id})`. It runs after `run` returns, and a short sleep first
   avoids a race. From the CLI or an external TUI, use
   `rex -C CLIENT do session.select session_id=... window_id=...`, or
   `client.list{kinds={"app"}}` + `client.perform`. Both need the app's Remote
   Control setting. Pass `ctx.client_id` to the popup program so it can target
   the right app.
8. CLI subcommands seen: `whoami --json`, `ls --json`, `new NAME --window TAB -c
   DIR --json -- CMD...`, `window new -s S NAME -c DIR --json -- CMD`,
   `window focus|rename|close`, `split`, `focus -s S N`, `kill S`,
   `capture -s S -b B --unwrap`, `wait -s S B --for 60s`, `hosts --json`, `-S HOST`,
   `--server ENDPOINT`, `--autostart=false`, `-C CLIENT`,
   `api call METHOD - [-s S]`, `api describe M --json`, `do ACTION k=v --json`,
   `do ACTION --args - --json`, `do SCRIPT.lua k=v`, `do - --all`,
   `events --all --json`, `client ls --all --json`, `actions --json`,
   `config check|reload`.
9. Live updates for an external TUI: start `rex do - --all` with a Lua script that
   calls `rex.on(event, fn)` for session/window/block/terminal events and prints
   NDJSON. Call `session.attach_all{event_scope="all"}` before printing "ready".
   Print a periodic tick through `rex.every` so the script dies once the reader
   is gone. Treat events as invalidations and re-snapshot with one batched Lua
   script (rexkit collect.lua, raptor). The alternative is `rex events --all --json`,
   which has no ready ack.
10. Agent and status data: `block.method` with `program_status`, `title`, and
    `process`, read per terminal block. Programs report state with OSC 7501
    (`state=...:app=...:msg=base64`) and notifications with OSC 777.
11. Make actions scriptable: declare `args` (`"string?"` shorthand or a JSON
    schema), and prompt only for the missing ones. External UIs then call
    `rex do ACTION k=v --json` and read the returned table.
12. Multi-host: `rex.servers()` lists labels. `rex.server(label).call(method,args)`
    runs API calls there. `client.action` with a hidden data action
    (`args={request="string"}`) runs logic on the remote host. `ctx.server`
    tells you the focused session is remote. Budgets are 30 s per action and
    10 s per relay, so poll long operations.
13. Gaps others hit: no theme getter, no MRU or last-selected-session event, no
    session metadata store (use your own state file), no seen/unread receipt API,
    and no docked panel API.
