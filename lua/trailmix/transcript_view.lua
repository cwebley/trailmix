local M = {}

function M.clock(seconds)
  seconds = math.floor(seconds)
  if seconds >= 3600 then
    return string.format("%02d:%02d:%02d", math.floor(seconds / 3600), math.floor(seconds / 60) % 60, seconds % 60)
  end
  return string.format("%02d:%02d", math.floor(seconds / 60), seconds % 60)
end

local function number(value)
  return type(value) == "number" and value >= 0 and value < math.huge
end

function M.status(snapshot)
  return snapshot.published_transcription or snapshot.transcription
end

-- Validate before touching the buffer, so a failed refresh retains the last
-- usable transcript instead of displaying another meeting or partial garbage.
function M.validate(snapshot, id)
  assert(type(snapshot) == "table" and snapshot.meeting_id == id, "transcript meeting identity mismatch")
  local health = snapshot.health_display
  if health ~= nil then
    local function label(s) return type(s) == "string" and s ~= "" and not s:find("[\r\n]") end
    assert(type(health) == "table" and label(health.summary) and type(health.warning) == "boolean"
      and type(health.details) == "table" and vim.islist(health.details), "invalid health display")
    assert(health.missing_bounds == nil or type(health.missing_bounds) == "table", "invalid missing bounds")
    for _, line in ipairs(health.details) do assert(label(line), "invalid health detail") end
  end
  local state = M.status(snapshot)
  if health and type(state) == "table" and (state.tracks == nil or state.tracks == vim.NIL) then
    state.tracks = vim.empty_dict()
  end
  assert(type(state) == "table" and state.meeting_id == id and type(state.state) == "string" and type(state.tracks) == "table"
    and not vim.islist(state.tracks), "invalid transcription status")
  assert(type(snapshot.passages) == "table" and vim.islist(snapshot.passages), "invalid passages")
  if snapshot.duration_seconds ~= nil then assert(number(snapshot.duration_seconds), "invalid meeting duration") end
  if snapshot.capture ~= nil then
    local capture = snapshot.capture
    assert(type(capture) == "table" and type(capture.state) == "string" and type(capture.tracks) == "table", "invalid capture health")
    assert(capture.error == nil or type(capture.error) == "string", "invalid capture error")
    assert(capture.last_captured_seconds == nil or number(capture.last_captured_seconds), "invalid capture boundary")
    assert(capture.last_captured_at == nil or type(capture.last_captured_at) == "string", "invalid capture time")
    for name, track in pairs(capture.tracks) do
      assert((name == "microphone" or name == "system") and type(track) == "table" and number(track.last_captured_seconds), "invalid captured track")
      assert(track.last_captured_at == nil or type(track.last_captured_at) == "string", "invalid captured track time")
    end
    for _, warning in ipairs(capture.warnings or {}) do assert(type(warning) == "string", "invalid capture warning") end
  end
  local seen = {}
  for _, p in ipairs(snapshot.passages) do
    assert(type(p) == "table" and p.meeting_id == id and type(p.id) == "string" and p.id ~= "" and not seen[p.id], "invalid passage identity")
    assert((p.track == "microphone" or p.track == "system") and type(p.text) == "string"
      and number(p.start_seconds) and number(p.end_seconds) and p.end_seconds >= p.start_seconds, "invalid passage")
    seen[p.id] = true
  end
  assert(snapshot.citation_anchors == nil or type(snapshot.citation_anchors) == "table", "invalid citation anchors")
  for old_id, anchor in pairs(snapshot.citation_anchors or {}) do
    assert(type(old_id) == "string" and not seen[old_id] and type(anchor) == "table"
      and (anchor.track == "microphone" or anchor.track == "system") and number(anchor.start_seconds), "invalid citation anchor")
  end
  for _, name in ipairs({ "microphone", "system" }) do
    local track = state.tracks[name]
    if health and track == nil then track = { state = "missing" } end
    assert(type(track) == "table" and type(track.state) == "string", "invalid track status")
    assert(track.error == nil or type(track.error) == "string", "invalid track error")
    local function endpoint(n)
      return number(n) or (health and type(n) == "number" and n < 0 and n > -math.huge)
    end
    for _, gap in ipairs(track.incomplete_ranges or {}) do
      assert(type(gap.id) == "string" and endpoint(gap.start_seconds) and endpoint(gap.end_seconds), "invalid incomplete range")
    end
    for key, text in pairs(track.provisional or {}) do
      assert(type(key) == "string" and type(text) == "string", "invalid provisional text")
    end
  end
end

local tracks = { "microphone", "system" }

local function incomplete_by_track(snapshot)
  -- Textless finals still count as coverage. A snapshot can contain a final
  -- and its pending entry if it was read while the latter was being retired.
  local finals, incomplete = {}, {}
  for _, passage in ipairs(snapshot.passages) do finals[passage.id] = true end
  for _, name in ipairs(tracks) do
    local gaps = {}
    for _, gap in ipairs(M.status(snapshot).tracks[name].incomplete_ranges or {}) do
      if not finals[gap.id] then gaps[#gaps + 1] = gap end
    end
    incomplete[name] = gaps
  end
  return incomplete
end

function M.details(snapshot, failure)
  local health = snapshot.health_display
  if health then
    local lines = { health.summary, "q or Esc: close · Snapshot at open", "" }
    if failure then table.insert(lines, 1, "Stale · refresh failed: " .. failure) end
    vim.list_extend(lines, health.details)
    local function problem(name, message)
      if message and message ~= "" then
        vim.list_extend(lines, vim.split(name .. ": " .. message, "\n", { plain = true }))
      end
    end
    if snapshot.capture then
      problem("Capture error", snapshot.capture.error)
      for _, warning in ipairs(snapshot.capture.warnings or {}) do problem("Capture warning", warning) end
    end
    for _, name in ipairs(tracks) do problem(name, (M.status(snapshot).tracks[name] or {}).error) end
    return lines
  end
  local lines = { "Transcription health · " .. M.status(snapshot).state, "q or Esc: close · Snapshot at open", "" }
  if failure then table.insert(lines, 1, "Stale · refresh failed: " .. failure) end
  local incomplete = incomplete_by_track(snapshot)
  for _, name in ipairs(tracks) do
    local track, gaps = M.status(snapshot).tracks[name], incomplete[name]
    lines[#lines + 1] = name .. " · " .. track.state
    if track.error and track.error ~= "" then
      vim.list_extend(lines, vim.split(track.error, "\n", { plain = true }))
    end
    if #gaps == 0 then lines[#lines + 1] = "No incomplete ranges reported." end
    for _, gap in ipairs(gaps) do
      lines[#lines + 1] = string.format("[incomplete %s–%s %s]", M.clock(gap.start_seconds), M.clock(gap.end_seconds), name)
    end
    lines[#lines + 1] = ""
  end
  return lines
end

function M.render(id, snapshot, following, failure)
  local result = { lines = {}, keys = {}, highlights = {}, passages = {} }
  local function add(key, text, highlight)
    for index, line in ipairs(vim.split(text, "\n", { plain = true })) do
      local row = #result.lines + 1
      result.lines[row], result.keys[row] = line, key .. ":" .. index
      if highlight then result.highlights[#result.highlights + 1] = { row = row, group = highlight } end
    end
  end
  local state = snapshot and M.status(snapshot)
  if failure then add("failure", "Refresh failed: " .. failure .. (snapshot and " · showing last snapshot (stale)" or ""), "WarningMsg") end
  local health = snapshot and snapshot.health_display
  add("title", "Transcript · " .. (state and state.state or (failure and "unavailable" or "loading")) .. " · " .. (following and "following latest" or "paused"), "Title")
  add("meeting", "Meeting " .. id, "Comment")
  add("help", "G: follow latest   d: transcription health   q: close   /: search", "Comment")
  if health then
    add("capture-state", (failure and "Stale · " or "") .. health.summary, (failure or health.warning) and "WarningMsg" or "Comment")
  end
  if snapshot and snapshot.capture then
    local capture = snapshot.capture
    if not health then
      local unhealthy = capture.state == "failed" or capture.state == "interrupted"
      add("capture-state", (failure and "Stale · " or "") .. "Capture: " .. capture.state .. " · transcription: " .. state.state, (failure or unhealthy) and "WarningMsg" or "Comment")
    end
    if capture.error and capture.error ~= "" then add("capture-error", "Capture error: " .. capture.error, "WarningMsg") end
    local missing = health and health.missing_bounds or {}
    local last = capture.last_captured_seconds
    if missing.overall then last = nil end
    local boundary = last and M.clock(last) or "unknown, no buffer telemetry"
    if last and capture.last_captured_at then boundary = boundary .. " · approximately " .. capture.last_captured_at end
    add("capture-boundary", "Last observed audio: " .. boundary, "Comment")
    for _, name in ipairs({ "microphone", "system" }) do
      local track = capture.tracks[name]
      if track then
        local observed = missing[name] and "unknown" or M.clock(track.last_captured_seconds)
        add("capture-track:" .. name, name .. " last observed audio: " .. observed, "Comment")
      end
    end
    for index, warning in ipairs(capture.warnings or {}) do
      add("capture-warning:" .. index, "Capture warning: " .. warning, "WarningMsg")
    end
  end
  if snapshot and not health then
    local incomplete = incomplete_by_track(snapshot)
    for _, name in ipairs(tracks) do
      local track, count = state.tracks[name], #incomplete[name]
      if track.state == "degraded" or (track.error and track.error ~= "") or count > 0 then
        local summary = name .. " · " .. track.state
        if count > 0 then summary = summary .. string.format(" · %d incomplete %s", count, count == 1 and "range" or "ranges") end
        add("track-health:" .. name, summary, "WarningMsg")
      end
    end
  end
  add("header-gap", "")
  if not snapshot then return result end
  local passages = vim.list_extend({}, snapshot.passages)
  table.sort(passages, function(a, b)
    if a.start_seconds == b.start_seconds then return a.id < b.id end
    return a.start_seconds < b.start_seconds
  end)
  for _, p in ipairs(passages) do
    -- Textless finals have nothing to show or jump to.
    if vim.trim(p.text) ~= "" then
      result.passages[#result.passages + 1] = { id = p.id, row = #result.lines + 1, start = p.start_seconds, finish = p.end_seconds, text = p.text, track = p.track }
      add("passage:" .. p.id, string.format("[%s–%s %s]", M.clock(p.start_seconds), M.clock(p.end_seconds), p.track), "Identifier")
      add("text:" .. p.id, p.text)
      result.latest = #result.lines
      add("gap:" .. p.id, "")
    end
  end
  if #result.passages == 0 then add("empty", "No finalized transcript text yet.", "Comment") end
  for _, name in ipairs(tracks) do
    local provisional = (state.tracks[name] or {}).provisional or {}
    for _, key in ipairs(vim.fn.sort(vim.tbl_keys(provisional))) do
      if vim.trim(provisional[key]) ~= "" then
        local saved = state.state == "interrupted" or (snapshot.capture and snapshot.capture.state == "interrupted")
          or (health and state.state ~= "streaming" and state.tracks[name].state ~= "streaming")
        local label = saved and "Last saved preview" or "Transcribing…"
        add("provisional-heading:" .. name .. key, (failure and "Stale · " or "") .. name .. " · " .. label, (failure or saved) and "WarningMsg" or "Comment")
        add("provisional:" .. name .. key, provisional[key], "Comment")
        result.latest = #result.lines
        add("provisional-gap:" .. name .. key, "")
      end
    end
  end
  return result
end

return M
