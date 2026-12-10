---@diagnostic disable: undefined-global
-- kspaces on Rex: the daemon, and actions for what kitty.conf maps to kspaces. Load it from
-- ~/.config/rex/init.lua with
--
--   dofile(os.getenv("HOME") .. "/projects/kspaces/docs/rex/init.lua")
--
-- then `rex config reload`. It binds no keys: bind the actions there, after the dofile. See
-- docs/rex/port.md.

-- kspaces runs through the login shell, from the PATH it sets, such as ~/.local/bin where `mise run install`
-- puts it: Rex's server has launchd's PATH, and runs what init.lua runs with it. KSPACES_BIN in the
-- server's environment names another kspaces.
local SHELL = os.getenv("SHELL") or "/bin/zsh"
local KSPACES = os.getenv("KSPACES_BIN") or "kspaces"
-- KSPACES_FILE is the file kspaces runs from, as the sidebar reports it to resume, see below.
local KSPACES_FILE = KSPACES:sub(1, 1) == "/" and KSPACES or (os.getenv("HOME") .. "/.local/bin/kspaces")

-- kspaces is the command line that runs kspaces with args.
local function kspaces(args)
  local argv = { SHELL, "-lc", 'exec "$0" "$@"', KSPACES }
  for _, a in ipairs(args) do argv[#argv + 1] = a end
  return argv
end

-- The daemon docks the sidebar in every session, as kitty docks it in every OS window, and records focus.
-- It starts with the config; another one exits at once.
rex.exec.start(kspaces({ "rex", "daemon", "--all" }), { detach = true })

-- run runs `kspaces ARGS...` for the focused pane, as kitty.conf's mappings run it --from the active
-- window, without waiting for it: a form or the picker opens in a floating layer of its own.
local function run(ctx, args)
  local argv = { "rex", "run" }
  if ctx.block_id then
    argv[#argv + 1] = "--from"
    argv[#argv + 1] = ctx.block_id
  end
  argv[#argv + 1] = "--"
  for _, a in ipairs(args) do argv[#argv + 1] = a end
  rex.exec.start(kspaces(argv), { detach = true })
end

-- Each of kitty.conf's kspaces_* actions, by the same name, and what it runs.
local commands = {
  { "kspaces_pick",           "Spaces: Pick...",                    { "pick", "--size=80%x70%" } },
  { "kspaces_pick_windows",   "Spaces: Pick a Window...",           { "pick", "--scope=windows", "--size=80%x70%" } },
  { "kspaces_next",           "Spaces: Next Session",               { "next" } },
  { "kspaces_prev",           "Spaces: Previous Session",           { "prev" } },
  { "kspaces_recent",         "Spaces: Recent Session",             { "recent" } },
  { "kspaces_attention_next", "Spaces: Next Needing Attention",     { "next", "--attention" } },
  { "kspaces_attention_prev", "Spaces: Previous Needing Attention", { "prev", "--attention" } },
  { "kspaces_new",            "Spaces: New Worktree...",            { "new" } },
  { "kspaces_new_pr",         "Spaces: New Worktree from PR...",    { "new", "--from-pr" } },
  { "kspaces_new_issue",      "Spaces: New Worktree from Issue...", { "new", "--from-issue" } },
  { "kspaces_remove",         "Spaces: Remove Worktree...",         { "remove" } },
  { "kspaces_cleanup",        "Spaces: Clean Up Worktrees...",      { "cleanup" } },
  { "kspaces_close",          "Spaces: Close Session...",           { "close" } },
  { "kspaces_suspend",        "Spaces: Suspend Session...",         { "suspend" } },
  { "kspaces_layout",         "Spaces: Open Layout...",             { "layout" } },
  { "kspaces_save_layout",    "Spaces: Save Layout...",             { "layout", "save" } },
  { "kspaces_run",            "Spaces: Run Command...",             { "run" } },
  { "kspaces_trust",          "Spaces: Trust Space Config...",      { "trust" } },
  { "kspaces_add",            "Spaces: Add Space...",               { "add" } },
}
for _, c in ipairs(commands) do
  local args = c[3]
  rex.action {
    name = c[1],
    title = c[2],
    category = "Spaces",
    run = function(ctx) run(ctx, args) end,
  }
end

rex.action {
  name = "kspaces_toggle",
  title = "Spaces: Toggle Sidebar",
  category = "Spaces",
  run = function() rex.exec.start(kspaces({ "rex", "toggle", "--all" }), { detach = true }) end,
}

rex.action {
  name = "kspaces_focus",
  title = "Spaces: Focus Sidebar",
  category = "Spaces",
  run = function(ctx)
    if ctx.block_id then rex.exec(kspaces({ "rex", "focus", ctx.block_id })) end
  end,
}

-- kspaces_key types a key into the sidebar of the focused tab without focusing it, as kitty.conf's does.
local keys = { enter = "\r", esc = "\27", up = "\27[A", down = "\27[B" }
rex.action {
  name = "kspaces_key",
  title = "Spaces: Send Key to Sidebar",
  category = "Spaces",
  args = { key = "string" },
  run = function(ctx, args)
    local view = rex.session.view { session_id = ctx.session_id }
    for _, w in ipairs((view and view.windows) or {}) do
      if w.window_id == view.active_window_id then
        for _, l in ipairs(w.layers or {}) do
          for _, b in ipairs(l.blocks or {}) do
            if b.label == "kspaces" then
              rex.call("block.method",
                { session_id = ctx.session_id, block_id = b.block_id, method = "write", args = { data = keys[args.key] or args.key } })
              return
            end
          end
        end
      end
    end
  end,
}

-- What comes back after Rex's server restarts, in the panes it restores (see Rex's resume rules). The
-- sidebar runs kspaces again, rather than the shell Rex starts in a pane by default: it reports its own
-- file, which a rule naming the program does not trust, so the rule names the file; one that does not
-- report is detected. A report wins over detection, so a kspaces installed elsewhere needs KSPACES_BIN
-- to name its file. A cm tab's panes attach to their cm sessions again, which outlive the server; cm tabs
-- are those kitty handed over.
rex.set("resume.trust.kspaces-sidebar", { command = { KSPACES_FILE, "sidebar" } })
rex.set("resume.trust.kspaces-sidebar-detected", { command = { "kspaces", "sidebar" }, detect = true })
rex.set("resume.trust.cm-attach", {
  command = { "cm", "attach", rex.match.name },
  flags = {
    ["--if-running"] = { "keep", values = 1 },
    ["--on-restore"] = { "keep", values = 1 },
    ["--in-shell"] = "keep",
    ["--tag"] = { "keep", values = 1 },
    ["--dir"] = { "keep", values = 1 },
  },
  detect = true,
})
