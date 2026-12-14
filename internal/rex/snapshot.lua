---@diagnostic disable: undefined-global
-- Every session's view, and what each terminal in it reports, for kspaces' stand-in for `kitten @ ls`.
-- One script, so the server answers it all in one call.
local out = {}
local list = rex.call("session.list", {})
for _, s in ipairs((list and list.sessions) or {}) do
  rex.call("session.attach", { session_id = s.session_id })
  local view = rex.call("session.view", { session_id = s.session_id })
  local blocks = {}
  for _, w in ipairs((view and view.windows) or {}) do
    for _, l in ipairs(w.layers or {}) do
      for _, b in ipairs(l.blocks or {}) do
        if b.creator_name == "com.superlogical.terminal" then
          local function call(method)
            local ok, r = pcall(rex.call, "block.method", { session_id = s.session_id, block_id = b.block_id, method = method })
            if ok then return r end
          end
          blocks[b.block_id] = { pwd = call("pwd"), title = call("title"), process = call("process"), status = call("program_status") }
        end
      end
    end
  end
  out[#out + 1] = { view = view, blocks = blocks }
end
return out
