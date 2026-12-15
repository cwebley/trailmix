local M = {}
local views = {}
local display = require("trailmix.transcript_view")
local note = require("trailmix.note")
local anchors = require("trailmix.anchors")
local namespace = vim.api.nvim_create_namespace("trailmix-transcript")

local function notify(message)
  vim.notify("TrailMix: " .. message, vim.log.levels.WARN)
end

local function valid(view)
  if view.closed or not vim.api.nvim_buf_is_valid(view.buffer) then return false end
  local windows = vim.fn.win_findbuf(view.buffer)
  if #windows == 0 then return false end
  local previous = view.window
  if vim.api.nvim_get_current_buf() == view.buffer then
    view.window = vim.api.nvim_get_current_win()
  elseif not vim.api.nvim_win_is_valid(view.window) or vim.api.nvim_win_get_buf(view.window) ~= view.buffer then
    view.window = windows[1]
  end
  for _, window in ipairs(windows) do
    if vim.api.nvim_win_get_tabpage(view.window) ~= vim.api.nvim_get_current_tabpage()
      and vim.api.nvim_win_get_tabpage(window) == vim.api.nvim_get_current_tabpage() then
      view.window = window
    end
  end
  if previous ~= view.window then
    view.navigation = nil
  end
  view.tab = vim.api.nvim_win_get_tabpage(view.window)
  return true
end

local function close(view)
  view.closed = true
  views[view.buffer] = nil
  if view.process then view.process:kill(15) end
  if view.timer then view.timer:stop(); view.timer:close(); view.timer = nil end
  if view.group then vim.api.nvim_del_augroup_by_id(view.group) end
end

local function position(view, window)
  return vim.api.nvim_win_call(window or view.window, vim.fn.winsaveview)
end

local function remember_positions(view)
  view.positions = {}
  for _, window in ipairs(vim.fn.win_findbuf(view.buffer)) do view.positions[window] = position(view, window) end
end

local function moved(view)
  for window, previous in pairs(view.positions or {}) do
    if vim.api.nvim_win_is_valid(window) and vim.api.nvim_win_get_buf(window) == view.buffer
      and not vim.deep_equal(position(view, window), previous) then
      view.follow = false
      vim.b[view.buffer].trailmix_follow = false
      view.navigation = nil
    end
  end
end

-- The passage a transcript row belongs to: its header, text, or trailing blank.
local function passage_at(view, row)
  local key = (view.keys or {})[row] or ""
  local id = key:match("^passage:(.+):%d+$") or key:match("^text:(.+):%d+$") or key:match("^gap:(.+):%d+$")
  for _, passage in ipairs(id and view.passages or {}) do
    if passage.id == id then return passage end
  end
end

-- The meeting's note in the current tab. A panel showing its answers does not count.
local function note_window(id)
  for _, window in ipairs(vim.api.nvim_tabpage_list_wins(0)) do
    local buffer = vim.api.nvim_win_get_buf(window)
    if note.is_note(buffer, id) then return window, buffer end
  end
end

local function current_view()
  local view = views[vim.api.nvim_get_current_buf()]
  if view and valid(view) then return view end
end

-- Snapshot finalized text before leaving visual mode or opening an async prompt.
-- Display headers and provisional provider text are never quoted as evidence.
function M.ask_context(lines)
  local view = current_view()
  if not view then return nil, "ask from the meeting note or its transcript" end
  view.follow, view.navigation = false, nil
  vim.b[view.buffer].trailmix_follow = false
  local result = { selection_source = "transcript", selection_passage_ids = {} }
  local quoted, seen, previous = {}, {}, nil
  if not lines then
    local passage = passage_at(view, vim.api.nvim_win_get_cursor(0)[1])
    if passage then
      lines = {}
      for row, key in ipairs(view.keys or {}) do
        if key:match("^text:(.+):%d+$") == passage.id then
          lines[#lines + 1] = { row = row, text = view.lines[row] }
        end
      end
    end
  end
  for _, line in ipairs(lines or {}) do
    local key = (view.keys or {})[line.row] or ""
    if key:match("^provisional:") then return nil, "select finalized transcript text to ask about it" end
    local owner = passage_at(view, line.row)
    if owner and vim.trim(owner.text) ~= "" and key:match("^text:") then
      if previous and previous ~= owner.id then quoted[#quoted + 1] = "" end
      quoted[#quoted + 1], previous = line.text, owner.id
      if not seen[owner.id] then
        result.selection_passage_ids[#result.selection_passage_ids + 1] = owner.id
        seen[owner.id] = true
      end
    end
  end
  result.selection = table.concat(quoted, "\n")
  if vim.trim(result.selection) == "" then return nil, "place the cursor on or select finalized transcript text" end
  return result
end

-- Selected transcript lines, then leave visual mode.
local function selection()
  local first, last, mode = vim.fn.getpos("v"), vim.fn.getpos("."), vim.fn.mode()
  local regions = vim.fn.getregionpos(first, last, { type = mode })
  local lines = vim.fn.getregion(first, last, { type = mode })
  vim.api.nvim_feedkeys("\27", "nx", false)
  local result = {}
  for index, region in ipairs(regions) do result[index] = { row = region[1][2], text = lines[index] } end
  return result
end

local function navigate(view)
  local target = view.navigation
  -- Resolve only against a read started after the request. The cached
  -- snapshot may predate passages and duration the target refers to.
  if not target or not view.snapshot or (view.read or 0) <= target.after then return end
  view.navigation = nil
  -- A delayed fetch cannot take focus back or move another editing target.
  if vim.api.nvim_get_current_win() ~= view.window or vim.api.nvim_get_current_buf() ~= view.buffer then return end
  local selected
  if target.passage then
    for _, passage in ipairs(view.passages) do
      if passage.id == target.passage then selected = passage; break end
    end
    if not selected then
      local anchor = (view.snapshot.citation_anchors or {})[target.passage]
      if not anchor then notify("passage not found in this meeting: " .. target.passage); return end
      for _, passage in ipairs(view.passages) do
        if passage.track == anchor.track and passage.start <= anchor.start_seconds and anchor.start_seconds < passage.finish then
          selected = passage
          break
        end
      end
      if not selected then
        notify("no recovered transcript text at " .. display.clock(anchor.start_seconds) .. " on " .. anchor.track)
        return
      end
    end
  else
    local duration = view.snapshot.duration_seconds
    if duration and target.seconds > duration then
      notify("timestamp exceeds this meeting's duration")
      return
    end
    for _, passage in ipairs(view.passages) do
      if passage.start <= target.seconds then
        selected = passage
        if passage.finish >= target.seconds then break end
      elseif not selected then
        selected = passage
        break
      end
    end
    if not selected then
      if target.seconds == 0 then
        vim.api.nvim_win_set_cursor(view.window, { 1, 0 })
        remember_positions(view)
      else
        notify("no finalized passages near this timestamp yet")
      end
      return
    end
  end
  view.follow = false
  local topline = selected.row
  -- Include preceding conversation without claiming word-level alignment.
  local start = target.seconds or selected.start
  for _, passage in ipairs(view.passages) do
    if passage.finish >= start - 10 then
      topline = math.min(topline, passage.row)
      break
    end
  end
  vim.api.nvim_win_set_cursor(view.window, { selected.row, 0 })
  vim.api.nvim_win_call(view.window, function() vim.fn.winrestview({ lnum = selected.row, col = 0, topline = topline }) end)
  remember_positions(view)
end

local function render(view)
  if not valid(view) or view.searching or view.selecting then return end
  moved(view)
  local result = display.render(view.id, view.snapshot, view.follow, view.failure)
  if not vim.deep_equal(view.lines, result.lines) then
    local saved = {}
    for _, window in ipairs(vim.fn.win_findbuf(view.buffer)) do saved[window] = position(view, window) end
    local rows = {}
    for row, key in ipairs(result.keys) do rows[key] = row end
    local function relocate(row)
      return rows[(view.keys or {})[row]] or math.min(row, #result.lines)
    end
    for _, at in pairs(saved) do
      at.lnum = relocate(at.lnum)
      -- Keep the stale banner above the old title visible at the top.
      if not (view.failure and at.topline == 1) then at.topline = relocate(at.topline) end
    end
    vim.bo[view.buffer].readonly = false
    vim.bo[view.buffer].modifiable = true
    vim.api.nvim_buf_set_lines(view.buffer, 0, -1, false, result.lines)
    vim.bo[view.buffer].modifiable = false
    vim.bo[view.buffer].modified = false
    vim.bo[view.buffer].readonly = true
    vim.api.nvim_buf_clear_namespace(view.buffer, namespace, 0, -1)
    for _, highlight in ipairs(result.highlights) do
      vim.api.nvim_buf_set_extmark(view.buffer, namespace, highlight.row - 1, 0, { end_row = highlight.row, hl_group = highlight.group })
    end
    for window, at in pairs(saved) do
      vim.api.nvim_win_call(window, function() vim.fn.winrestview(at) end)
    end
    view.lines, view.keys = result.lines, result.keys
  end
  view.passages = result.passages
  require("trailmix.panel").track_rows(view.buffer, view.keys)
  if view.follow and result.latest then
    vim.api.nvim_win_set_cursor(view.window, { result.latest, 0 })
  end
  if view.snapshot then require("trailmix.panel").restore(view.window, view.follow) end
  vim.b[view.buffer].trailmix_follow = view.follow
  remember_positions(view)
  navigate(view)
end

local refresh
local function schedule(view)
  if not valid(view) then return end
  view.timer = vim.defer_fn(function()
    view.timer = nil
    refresh(view)
  end, view.interval)
end

refresh = function(view)
  if not valid(view) or view.pending then return end
  if view.timer then view.timer:stop(); view.timer:close(); view.timer = nil end
  if view.tab ~= vim.api.nvim_get_current_tabpage() then schedule(view); return end
  view.pending, view.started = true, (view.started or 0) + 1
  local read = view.started
  local ok, process = pcall(vim.system, { view.cli, "transcript", "--meeting", view.id, "--json" }, { text = true, timeout = 4000 }, function(result)
    vim.schedule(function()
      view.pending, view.process = false, nil
      if not valid(view) then return end
      local snapshot, problem = require("trailmix.cli").decode(result.stdout, "transcript")
      local checked = false
      if snapshot then checked, problem = pcall(display.validate, snapshot, view.id) end
      if result.code ~= 0 then
        view.failure = result.code == 124 and "request timed out" or vim.trim(result.stderr or "")
        if view.failure == "" then view.failure = "CLI exited with code " .. result.code end
      elseif not checked then
        view.failure = tostring(problem)
      else
        view.failure, view.snapshot, view.read = nil, snapshot, read
        if view.follow == nil then view.follow = display.status(snapshot).state == "streaming" end
      end
      if view.failure then view.failure = view.failure:gsub("[\r\n]", " "):sub(1, 300) end
      render(view)
      -- A navigation requested during this read still needs a newer one.
      if view.navigation and read <= view.navigation.after then refresh(view) else schedule(view) end
    end)
  end)
  if ok then
    view.process = process
  else
    view.pending = false
    view.failure = "cannot launch " .. view.cli
    render(view)
    schedule(view)
  end
end

local function request_navigation(view, target)
  view.follow = false
  vim.api.nvim_set_current_win(view.window)
  remember_positions(view)
  target.after = view.started or 0
  view.navigation = target
  render(view)
  refresh(view)
end

local function show_health(view)
  if not view.snapshot then notify("transcription health is unavailable until a snapshot loads"); return end
  local lines = display.details(view.snapshot, view.failure)
  local width = math.max(1, math.min(vim.o.columns - 4, 76))
  local height = math.max(1, math.min(vim.o.lines - 4, #lines))
  local buffer = vim.api.nvim_create_buf(false, true)
  vim.bo[buffer].bufhidden = "wipe"
  vim.api.nvim_buf_set_lines(buffer, 0, -1, false, lines)
  vim.bo[buffer].modified = false
  vim.bo[buffer].modifiable = false
  vim.api.nvim_open_win(buffer, true, {
    relative = "editor", row = math.floor((vim.o.lines - height - 2) / 2), col = math.floor((vim.o.columns - width - 2) / 2),
    width = width, height = height, border = "single", style = "minimal",
  })
  vim.wo.wrap = true
  for _, key in ipairs({ "q", "<Esc>" }) do
    vim.keymap.set("n", key, "<cmd>close<cr>", { buffer = buffer, desc = "Close transcription health" })
  end
end

local function open(id, opts, target, origin)
  local tab = vim.api.nvim_get_current_tabpage()
  for _, view in pairs(views) do
    if valid(view) and view.tab == tab and (view.id == id or view.buffer == vim.api.nvim_get_current_buf()) then
      if origin then require("trailmix.panel").remember(view.window, origin) end
      if view.buffer == vim.api.nvim_get_current_buf() then view.window = vim.api.nvim_get_current_win() end
      if target then request_navigation(view, target) end
      refresh(view)
      return view
    end
  end
  if not id then
    notify("this note needs exactly one valid meeting ID")
    return
  end
  local buffer = vim.api.nvim_create_buf(false, true)
  vim.b[buffer].trailmix_kind = "transcript"
  vim.b[buffer].trailmix_meeting = id
  local window, resumed = require("trailmix.panel").show(buffer, false, origin)
  local view = { id = id, buffer = buffer, window = window, tab = tab, cli = opts.cli, interval = math.max(100, opts.transcript_refresh_ms or 1000), follow = resumed and resumed.follow }
  views[buffer] = view
  vim.api.nvim_buf_set_name(buffer, "trailmix://transcript/" .. id .. "/" .. buffer)
  vim.bo[buffer].bufhidden = "wipe"
  vim.bo[buffer].swapfile = false
  vim.bo[buffer].filetype = "trailmix-transcript"
  vim.bo[buffer].readonly = true
  vim.bo[buffer].modifiable = false
  vim.wo[window].wrap = true
  vim.wo[window].number = false
  vim.wo[window].relativenumber = false
  vim.wo[window].signcolumn = "no"
  view.group = vim.api.nvim_create_augroup("TrailMixTranscript" .. buffer, { clear = true })
  vim.api.nvim_create_autocmd("BufWipeout", { group = view.group, buffer = buffer, once = true, callback = function() close(view) end })
  vim.api.nvim_create_autocmd({ "CursorMoved", "WinScrolled" }, { group = view.group, callback = function()
    if valid(view) then moved(view) end
  end })
  vim.api.nvim_create_autocmd("WinLeave", { group = view.group, buffer = buffer, callback = function() view.navigation = nil end })
  vim.api.nvim_create_autocmd("WinClosed", { group = view.group, callback = function()
    vim.schedule(function()
      if not view.closed and not valid(view) then close(view) end
    end)
  end })
  vim.api.nvim_create_autocmd("ModeChanged", { group = view.group, callback = function()
    local mode = vim.fn.mode(1):sub(1, 1)
    local selecting = vim.api.nvim_get_current_buf() == buffer and (mode == "v" or mode == "V" or mode == "\022" or mode == "s" or mode == "S" or mode == "\019")
    if selecting then
      view.follow, view.navigation, view.selecting = false, nil, true
      vim.b[buffer].trailmix_follow = false
    elseif view.selecting then
      view.selecting = false
      vim.schedule(function() if valid(view) then render(view) end end)
    end
  end })
  vim.api.nvim_create_autocmd("CmdlineEnter", { group = view.group, callback = function()
    if vim.api.nvim_get_current_buf() == buffer and (vim.fn.getcmdtype() == "/" or vim.fn.getcmdtype() == "?") then
      view.follow, view.navigation, view.searching = false, nil, true
      vim.b[buffer].trailmix_follow = false
    end
  end })
  vim.api.nvim_create_autocmd("CmdlineLeave", { group = view.group, callback = function()
    if view.searching then
      view.searching = false
      vim.schedule(function() if valid(view) then render(view) end end)
    end
  end })
  vim.keymap.set("n", "G", function()
    view.window = vim.api.nvim_get_current_win()
    view.follow, view.navigation = vim.v.count == 0, nil
    if not view.follow then vim.cmd("normal! " .. vim.v.count .. "G") end
    remember_positions(view)
    render(view)
  end, { buffer = buffer, desc = "Follow latest transcript" })
  vim.api.nvim_buf_create_user_command(buffer, "TrailMixTranscriptHealth", function() show_health(view) end, {})
  vim.keymap.set("n", "d", "<cmd>TrailMixTranscriptHealth<cr>", { buffer = buffer, desc = "Show transcription health" })
  require("trailmix.panel").keys(buffer)
  if opts.mapping then
    vim.keymap.set("x", opts.mapping, function() M.stamp(selection()) end, { buffer = buffer, desc = "Quote selection into TrailMix note" })
  end
  render(view)
  if target then request_navigation(view, target) end
  refresh(view)
  return view
end

function M.open(id, opts, passage, origin)
  return open(id, opts, passage and { passage = passage }, origin)
end

function M.toggle(id, opts)
  id = vim.b[vim.api.nvim_get_current_buf()].trailmix_meeting or id
  if not id then notify("this note needs exactly one valid meeting ID"); return end
  for _, view in pairs(views) do
    if valid(view) and view.tab == vim.api.nvim_get_current_tabpage() and view.id == id then
      local ok, err = pcall(vim.api.nvim_win_close, view.window, false)
      if not ok then notify(tostring(err)) end
      return
    end
  end
  M.open(id, opts)
end

function M.jump(id, opts)
  if vim.b[vim.api.nvim_get_current_buf()].trailmix_kind == "transcript" then
    notify("already in the transcript; use :TrailMixNoteJump to return to the note")
    return
  end
  if not id then notify("this note needs exactly one valid meeting ID"); return end
  local seconds, problem = require("trailmix.anchors").at_cursor(vim.api.nvim_get_current_buf(), vim.api.nvim_win_get_cursor(0)[1])
  if not seconds then notify(problem); return end
  open(id, opts, { seconds = seconds })
end

-- The reverse jump cycles through the note's anchors by closeness to the
-- passage. It continues only while the cursor stays on the anchor it placed
-- and the note is unedited; anything else starts over from a passage.
local cycle

local function distance(seconds)
  seconds = math.floor(math.abs(seconds) + 0.5)
  if seconds < 60 then return seconds .. "s" end
  return string.format("%dm %02ds", math.floor(seconds / 60), seconds % 60)
end

local function show_candidate()
  local candidate = cycle.candidates[cycle.index]
  vim.api.nvim_set_current_win(cycle.window)
  vim.api.nvim_win_set_cursor(cycle.window, { candidate.row, 0 })
  cycle.row = candidate.row
  local offset = candidate.seconds - cycle.start
  local relation = math.abs(offset) < 0.5 and "at this passage" or distance(offset) .. (offset < 0 and " before" or " after")
  vim.notify(string.format("TrailMix: %s · %s · %d of %d", anchors.format(candidate.seconds), relation, cycle.index, #cycle.candidates), vim.log.levels.INFO)
end

-- A saved export has no live view or polling process. Only recognize the
-- generated transcript marker, and use the last passage header above the cursor.
local function saved_transcript()
  local buffer = vim.api.nvim_get_current_buf()
  local lines = vim.api.nvim_buf_get_lines(buffer, 0, -1, false)
  local id = (lines[1] or ""):match("^<!%-%- trailmix: transcript ([%x]+) %-%->$")
  if not id or #id ~= 32 or note.id(buffer) ~= id then return end
  local passage
  for row = 1, vim.api.nvim_win_get_cursor(0)[1] do
    local stamp = lines[row]:match("^## ([%d:]+)–[%d:]+ · ")
    if stamp then
      local h, m, s = stamp:match("^(%d%d+):(%d%d):(%d%d)$")
      if not h then m, s = stamp:match("^(%d%d):(%d%d)$"); h = "0" end
      h, m, s = tonumber(h), tonumber(m), tonumber(s)
      passage = h and m and s and m < 60 and s < 60 and { start = h * 3600 + m * 60 + s } or nil
    end
  end
  return { id = id, buffer = buffer }, passage
end

-- From a passage, open the note and go to its closest anchor; from the note,
-- step through the remaining candidates. Step is 1 forward or -1 back.
function M.note_jump(step)
  local view = current_view()
  local passage
  if view then passage = passage_at(view, vim.api.nvim_win_get_cursor(0)[1])
  else view, passage = saved_transcript() end
  if not view then
    local buffer, window = vim.api.nvim_get_current_buf(), vim.api.nvim_get_current_win()
    if cycle and cycle.buffer == buffer and cycle.window == window
      and vim.api.nvim_buf_get_changedtick(buffer) == cycle.tick and vim.api.nvim_win_get_cursor(window)[1] == cycle.row then
      cycle.index = (cycle.index - 1 + step) % #cycle.candidates + 1
      show_candidate()
    else
      cycle = nil
      notify("start from a transcript passage to jump to its note timestamp")
    end
    return
  end
  if not passage then notify("place the cursor on a transcript passage"); return end
  local window, buffer = note_window(view.id)
  if not window then
    local problem
    buffer, problem = note.resolve(view.id, view.buffer)
    if not buffer then notify(problem); return end
    local ok, err = pcall(function()
      vim.cmd("leftabove vsplit")
      window = vim.api.nvim_get_current_win()
      vim.api.nvim_win_set_buf(window, buffer)
    end)
    if not ok then notify(tostring(err)); return end
  end
  vim.api.nvim_set_current_win(window)
  local candidates = anchors.list(buffer)
  if #candidates == 0 then cycle = nil; notify("this meeting's note has no timestamps"); return end
  table.sort(candidates, function(a, b)
    local da, db = math.abs(a.seconds - passage.start), math.abs(b.seconds - passage.start)
    if da ~= db then return da < db end
    if a.seconds ~= b.seconds then return a.seconds < b.seconds end
    return a.row < b.row
  end)
  cycle = { buffer = buffer, window = window, tick = vim.api.nvim_buf_get_changedtick(buffer), candidates = candidates, index = 1, start = passage.start }
  show_candidate()
end

-- Insert the passage's start, and any selected transcript text as a quote,
-- above the note's cursor. Focus stays here so several moments can be stamped.
function M.stamp(lines)
  local view = current_view()
  if not view then return end
  local passage, quote, previous = nil, {}, nil
  for _, line in ipairs(lines or { { row = vim.api.nvim_win_get_cursor(0)[1] } }) do
    local owner = passage_at(view, line.row)
    passage = passage or owner
    local text = vim.trim(line.text or "")
    if owner and (view.keys[line.row] or ""):match("^text:") and text ~= "" then
      if previous and previous ~= owner.id then quote[#quote + 1] = ">" end
      quote[#quote + 1] = "> " .. text
      previous = owner.id
    end
  end
  if not passage then notify("place the cursor on a transcript passage"); return end
  local window, buffer = note_window(view.id)
  if not window then notify("open this meeting's note in this tab to add a timestamp"); return end
  if not vim.bo[buffer].modifiable then notify("this meeting's note is not modifiable"); return end
  local cursor = vim.api.nvim_win_get_cursor(window)
  local inserted = vim.list_extend({ anchors.format(passage.start) }, quote)
  vim.api.nvim_buf_set_lines(buffer, cursor[1] - 1, cursor[1] - 1, false, inserted)
  vim.api.nvim_win_set_cursor(window, { cursor[1] + #inserted, cursor[2] })
end

return M
