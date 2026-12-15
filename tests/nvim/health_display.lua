-- Called by TestHealthDisplayGolden with a synthetic transcript CLI response.
vim.opt.runtimepath:prepend(vim.fn.getcwd())
local view = require("trailmix.transcript_view")
local snapshot = vim.json.decode(table.concat(vim.fn.readfile(arg[1]), "\n"))
local id = snapshot.meeting_id
assert(snapshot.schema_version == 1)
if snapshot.capture.tracks.PRIVATE then
  -- Catalog projection ignores unknown names. Raw v1 still contains them,
  -- and the editor must continue rejecting unsupported capture tracks.
  assert(not pcall(view.validate, snapshot, id))
  return
end
view.validate(snapshot, id)
local rendered = view.render(id, snapshot, false)
local found = false
for _, hl in ipairs(rendered.highlights) do
  if rendered.lines[hl.row] == arg[2] then
    assert((hl.group == "WarningMsg") == (arg[4] == "true"))
    found = true
  end
end
assert(found, vim.inspect(rendered.lines))
local details = view.details(snapshot)
assert(details[1] == arg[2] and table.concat(details, "\n"):find(arg[3], 1, true))
if arg[2]:find("microphone: audio unknown · system: audio unknown", 1, true) then
  assert(table.concat(rendered.lines, "\n"):find("Last observed audio: unknown", 1, true))
end
if snapshot.published_transcription then
  assert(snapshot.transcription.state == "degraded" and rendered.lines[1]:find("Transcript · complete"))
  assert(not table.concat(details, "\n"):find("SUPERSEDED"))
  assert(not table.concat(rendered.lines, "\n"):find("SUPERSEDED"))
end
if arg[3]:find("system: complete, last audio=unknown", 1, true) then
  assert(not table.concat(rendered.lines, "\n"):find("system last observed audio: 00:00", 1, true))
end
assert(view.render(id, snapshot, false, "timeout").lines[1]:find("stale"))
assert(view.details(snapshot, "timeout")[1]:find("^Stale"))
local gap = (view.status(snapshot).tracks.system.incomplete_ranges or {})[1]
if gap and gap.start_seconds < 0 then
  assert(rendered.passages[1].id == "kept")
  assert(table.concat(rendered.lines, "\n"):find("Retained") and arg[2]:find("unknown bounds"))
  snapshot.health_display = nil
  assert(not pcall(view.validate, snapshot, id))
  return
end
local abandoned = snapshot.capture.state == "interrupted"
if abandoned or arg[2]:find("system: short tail", 1, true) then
  -- Exercise the window, not just the line array. A new leading banner
  -- must not scroll above a paused reader looking at the old title.
  local long = vim.deepcopy(snapshot)
  for i = 1, 50 do
    long.passages[i] = { id = "p" .. i, meeting_id = id, track = "system",
      start_seconds = i, end_seconds = i + 1, text = "Statement " .. i }
  end
  local reply
  vim.system = function(_, _, callback) reply = callback; return {} end
  local transcript = require("trailmix.transcript")
  local opts = { cli = "fake", transcript_refresh_ms = 60000 }
  local panel = transcript.open(id, opts)
  reply({ code = 0, stdout = vim.json.encode(long) })
  assert(vim.wait(2000, function() return panel.snapshot ~= nil end))
  vim.api.nvim_set_current_win(panel.window)
  if abandoned then
    vim.cmd("normal G")
    vim.cmd("redraw")
    local row = vim.fn.line(".")
    assert(panel.follow and vim.api.nvim_get_current_line() == "Still here")
    assert(vim.fn.line("w0") > 6 and row - 1 >= vim.fn.line("w0"))
    assert(vim.fn.getline(row - 1) == "system · Last saved preview")
    vim.api.nvim_win_close(panel.window, true)
    return
  end
  vim.cmd("normal! ggzt")
  assert(vim.fn.line("w0") == 1 and vim.fn.line("w$") < vim.fn.line("$"))
  local title = vim.api.nvim_get_current_line()
  transcript.open(id, opts)
  reply({ code = 124, stdout = "" })
  assert(vim.wait(2000, function() return panel.failure ~= nil end))
  vim.cmd("redraw")
  assert(vim.fn.line("w0") == 1 and vim.fn.getline(1):find("stale"))
  assert(vim.api.nvim_get_current_line() == title and vim.fn.line(".") == 2)
  local function refresh(code)
    transcript.open(id, opts)
    reply({ code = code, stdout = code == 0 and vim.json.encode(long) or "" })
    assert(vim.wait(2000, function() return (panel.failure == nil) == (code == 0) end))
    vim.cmd("redraw")
  end
  refresh(0)
  local row = vim.fn.search("Capture:", "w")
  assert(row > 0)
  vim.cmd("normal! zt")
  local passage = vim.fn.search("^Statement 1$", "W")
  assert(passage > row and vim.fn.line("w0") == row)
  refresh(124)
  assert(vim.fn.line("w0") == row + 1 and vim.fn.getline(row + 1) == "Stale · " .. arg[2])
  assert(vim.fn.line(".") == passage + 1 and vim.api.nvim_get_current_line() == "Statement 1")
  refresh(0)
  assert(vim.fn.line("w0") == row and vim.fn.getline(row) == arg[2])
  assert(vim.fn.line(".") == passage and vim.api.nvim_get_current_line() == "Statement 1")
  long.transcription.state = "streaming"
  long.transcription.tracks.system.provisional = { preview = "Still here" }
  refresh(0)
  assert(vim.wait(2000, function() return panel.snapshot.transcription.state == "streaming" end))
  vim.cmd("normal G")
  local function preview(stale)
    vim.cmd("redraw")
    local row = vim.fn.line(".")
    assert(panel.follow and vim.api.nvim_get_current_line() == "Still here")
    assert(row - 1 >= vim.fn.line("w0") and vim.fn.line("w0") > 6)
    assert(vim.fn.getline(row - 1) == (stale and "Stale · " or "") .. "system · Transcribing…")
  end
  preview(false)
  refresh(124)
  preview(true)
  refresh(0)
  preview(false)
  vim.api.nvim_win_close(panel.window, true)
end
local interrupted = vim.deepcopy(snapshot)
interrupted.published_transcription = nil
interrupted.transcription = { meeting_id = id, state = "interrupted", tracks = vim.NIL }
interrupted.passages = { { meeting_id = id, id = "kept", track = "system", text = "Retained",
  start_seconds = 0, end_seconds = 1 } }
interrupted.health_display = { warning = true, summary = "interrupted · system: missing", details = {} }
view.validate(interrupted, id)
local evidence = table.concat(view.render(id, interrupted, false).lines, "\n")
assert(evidence:find("Retained") and evidence:find("system: missing"))
interrupted.transcription.tracks = { "invalid" }
assert(not pcall(view.validate, interrupted, id))
interrupted.transcription.tracks = nil
view.validate(interrupted, id)
interrupted.transcription.tracks = vim.NIL
interrupted.health_display = nil
assert(not pcall(view.validate, interrupted, id))
snapshot.health_display.details = { "bad\nline" }
assert(not pcall(view.validate, snapshot, id))
snapshot.health_display = nil
view.validate(snapshot, id)
assert(view.render(id, snapshot, false).lines and view.details(snapshot)[1])
