(function()
  local path, id, action, expected, pinned = unpack(_A)
  local api, pid = vim.api, vim.fn.getpid()
  if vim.v.vim_did_enter ~= 1 or vim.fn.state("x") ~= "" or (expected ~= 0 and pid ~= expected) then return "refused" end
  local marker = "<!-- trailmix: meeting " .. id .. " -->"
  local function canonical(name)
    local real = vim.uv.fs_realpath(name)
    if real or name == "" or name:sub(1, 1) ~= "/" then return real or name end
    -- Unsaved sidecars may have a real parent but no directory entry yet.
    local parent = vim.uv.fs_realpath(vim.fs.dirname(name))
    return parent and vim.fs.joinpath(parent, vim.fs.basename(name)) or name
  end
  local want = canonical(path)
  local base = path:gsub("%.[^./]+$", "")
  local sidecars = { [canonical(base .. ".answers.md")] = true, [canonical(base .. ".transcript.md")] = true }
  local function sidecar(name)
    local real = canonical(name)
    return sidecars[real] or name:match("%.answers%.md$") or name:match("%.transcript%.md$")
      or real:match("%.answers%.md$") or real:match("%.transcript%.md$")
  end

  -- Check the configured swap directories even with -n, and dot swaps
  -- next to the note. Some Neovim versions double the directory prefix
  -- in swapfilelist() for a 'directory' ending in //.
  local function swap_owner(file)
    local stat = vim.uv.fs_lstat(file)
    if not stat or stat.type ~= "file" then return end
    local info = vim.fn.swapinfo(file)
    local original = info.fname
    if not original or original == "" then return end
    local prefix = "~" .. (info.user or "") .. "/"
    if original:sub(1, #prefix) == prefix then original = vim.env.HOME .. original:sub(#prefix) end
    return canonical(original), info.pid
  end
  local function recovery(buf)
    if buf and vim.b[buf].trailmix_recap_swap_pending then return true end
    local current = buf and api.nvim_buf_is_loaded(buf) and vim.fn.swapname(buf) or ""
    local own = current ~= "" and canonical(current)
    local parent, name = vim.fs.dirname(want), vim.fs.basename(want)
    local dirs = { [parent] = true }
    if own then
      local original, writer = swap_owner(current)
      if original ~= want or writer ~= pid then return true end
      dirs[vim.fs.dirname(own)] = true
    end
    local original_swap = buf and vim.b[buf].trailmix_recap_original_swap
    if type(original_swap) == "string" and original_swap ~= "" then
      local original = vim.fn.fnamemodify(original_swap, ":p")
      if canonical(original) ~= own then
        local _, _, code = vim.uv.fs_lstat(original)
        if code ~= "ENOENT" then return true end
      end
      dirs[vim.fs.dirname(original)] = true
    end
    for _, dir in ipairs(vim.opt.directory:get()) do
      if dir:sub(1, 2) == "./" then dir = vim.fs.joinpath(parent, dir:sub(3)) end
      if dir ~= "." then dirs[vim.fn.fnamemodify(dir, ":p")] = true end
    end
    for dir in pairs(dirs) do
      local scan, _, code = vim.uv.fs_scandir(dir)
      if not scan and code ~= "ENOENT" then return true end
      while scan do
        local entry = vim.uv.fs_scandir_next(scan)
        if not entry then break end
        local stem = entry:match("^(.*)%.s[a-w][a-z]$")
        if stem and (stem == "." .. name or stem == name or stem:sub(-#name - 1) == "%" .. name) then
          local file = vim.fs.joinpath(dir, entry)
          local stat = vim.uv.fs_lstat(file)
          if not stat or stat.type ~= "file" then return true end
          if canonical(file) ~= own then
            local original = swap_owner(file)
            if not original or original == want or stem == "." .. name or stem == want:gsub("/", "%%") then return true end
          end
        end
      end
    end
    return false
  end

  local function inventory()
    local state = { pid = pid, matches = {}, swaps = {}, related = false, unsafe = false }
    local function add_swap(name)
      if type(name) == "string" and name ~= "" then table.insert(state.swaps, vim.fn.fnamemodify(name, ":p")) end
    end
    for _, buf in ipairs(api.nvim_list_bufs()) do
      if api.nvim_buf_is_loaded(buf) then
        local name = api.nvim_buf_get_name(buf)
        local real = canonical(name)
        local lines = api.nvim_buf_get_lines(buf, 0, -1, false)
        local found, identities, exact = 0, 0, false
        for _, line in ipairs(lines) do
          for _ in line:gmatch("<!%-%- trailmix: meeting ") do identities = identities + 1 end
          if line:find(marker, 1, true) then found = found + 1 end
          if line == marker then exact = true end
        end
        if real == want or sidecars[real] or found > 0 then
          state.related = true
          local ok, swap = pcall(vim.fn.swapname, buf)
          if ok then add_swap(swap) end
          add_swap(vim.b[buf].trailmix_recap_original_swap)
        end
        local note = vim.bo[buf].buftype == "" and not vim.b[buf].trailmix_kind and not sidecar(name)
        if real == want and not note then state.unsafe = true end
        if note and (real == want or found > 0) then
          local pending = vim.b[buf].trailmix_recap_swap_pending
          local associated = real == want and found == 1 and identities == 1 and not pending
          -- Generation accepts indented markers. Navigation and apply require
          -- the exact line, an existing file and no unresolved recovery.
          if not associated or not exact or not vim.uv.fs_realpath(path) then state.unsafe = true end
          table.insert(state.matches, {
            buffer = buf, tick = api.nvim_buf_get_changedtick(buf), associated = associated,
            reason = pending and "meeting note has unresolved swap recovery" or nil,
            notes = action == "snapshot" and table.concat(lines, "\n") .. (vim.bo[buf].endofline and "\n" or "") or nil,
          })
        end
      end
    end
    return state
  end

  local state = inventory()
  local registry = package.loaded["trailmix.recap_editors"]
  state.generation = registry and registry.generation or -1
  if action ~= "snapshot" and not state.unsafe and #state.matches <= 1 and (action == "show" or #state.matches == 1)
    and recovery(state.matches[1] and state.matches[1].buffer) then state.unsafe = true end
  if action ~= "show" and action ~= "restore" then return vim.json.encode(state) end
  local pin = vim.json.decode(_A[6])
  local peers = assert(loadstring(_A[8]))()
  local peers_clear = peers.guard(vim.json.decode(pin.peers), want, id)

  -- Compare the same sorted evidence as recapEditorSockets.
  local function unchanged()
    local selected = vim.uv.fs_stat(path)
    if not selected or selected.type ~= "file" or vim.uv.fs_realpath(path) ~= pin.canonical
      or want ~= pin.canonical or (pin.strict and selected.nlink ~= 1) then return false end
    local entries, own = {}, nil
    for name, kind in vim.fs.dir(pin.home) do
      if kind ~= "directory" and name:match("^e%-.*%.sock$") then table.insert(entries, name) end
    end
    local root = vim.fs.joinpath(pin.home, "recap-editors")
    local parent = vim.uv.fs_lstat(root)
    if parent and parent.type ~= "directory" then return false end
    local scan, _, code = vim.uv.fs_scandir(root)
    if not scan and code ~= "ENOENT" then return false end
    while scan do
      local name, kind = vim.uv.fs_scandir_next(scan)
      if not name then break end
      if kind ~= "directory" and name:match("%.json$") then
        local filename = vim.fs.joinpath(root, name)
        local fd = vim.uv.fs_open(filename, _A[7], 0)
        if not fd then return false end
        local stat = vim.uv.fs_fstat(fd)
        local bytes = stat and stat.type == "file" and stat.size <= 65536 and vim.uv.fs_read(fd, 65537, 0)
        vim.uv.fs_close(fd)
        if not bytes or #bytes ~= stat.size then return false end
        local record = name .. ":" .. vim.fn.sha256(bytes)
        if name == pid .. ".json" then
          local registration = vim.json.decode(bytes)
          if registration.pid ~= pid or not vim.tbl_contains(vim.fn.serverlist(), registration.socket) then return false end
          own = record
        else
          table.insert(entries, record)
        end
      end
    end
    local function matches()
      table.sort(entries)
      return vim.fn.sha256(table.concat(entries, "\n")) == pin.discovery
    end
    -- Loading the note can register this very server via BufReadPost.
    if matches() then return true end
    if not own then return false end
    table.insert(entries, own)
    return matches()
  end
  if state.unsafe or not unchanged() then return "refused" end
  if action == "restore" then
    local function current()
      if not peers_clear() then return false end
      local now = inventory()
      return not now.unsafe and #now.matches == 1 and now.matches[1].buffer == pinned
        and vim.uv.fs_realpath(path) == want and not recovery(pinned) and unchanged()
    end
    if not current() then return "refused" end
    local recap = require("trailmix.recap")
    if recap.guarded_restore_version ~= 2 then return "refused" end
    return recap.restore_saved(pin, current, _A[7])
  end
  if #state.matches > 1 then return "refused" end
  local buf = state.matches[1] and state.matches[1].buffer
  if pinned ~= 0 and pinned ~= buf then return "refused" end
  -- A slow VimEnter can finish after the first open times out. Only
  -- the exact startup buffer in this process may use the exception.
  local startup = vim.g.trailmix_pending_screen
  local function safe(win)
    local config = api.nvim_win_get_config(win)
    local shown = api.nvim_win_get_buf(win)
    local hidden = vim.bo[shown].bufhidden
    local name = api.nvim_buf_get_name(shown)
    if config.relative ~= "" or config.external or vim.w[win].trailmix_panel or vim.b[shown].trailmix_kind
      or sidecar(name) or (shown ~= buf and vim.wo[win].winfixbuf) then return false end
    if type(startup) == "table" and startup[1] == pid and startup[2] == shown
      and startup[3] == api.nvim_buf_get_changedtick(shown) and vim.bo[shown].buftype == "nofile" then
      return name == "" and not vim.bo[shown].modified and #api.nvim_list_wins() == 1
    end
    return vim.bo[shown].buftype == "" and (shown == buf or hidden == "" or hidden == "hide")
  end
  local current, tab = api.nvim_get_current_win(), api.nvim_get_current_tabpage()
  local target, best = nil, 0
  for _, win in ipairs(api.nvim_list_wins()) do
    local visible = api.nvim_win_get_buf(win) == buf
    local here = api.nvim_win_get_tabpage(win) == tab
    if (visible or here) and safe(win) then
      local rank = (visible and 4 or 0) + (here and 1 or 0) + (win == current and 1 or 0)
      if rank > best then target, best = win, rank end
    end
  end
  if not target then return "refused" end
  local newly_loaded = not buf
  if not buf then
    buf = vim.fn.bufadd(want)
    -- BufNew hooks can create a swap. Abort only this attempted load if
    -- another swap arrives between the final check and the actual read.
    if not peers_clear() then return "refused" end
    local after = inventory()
    if after.unsafe or #after.matches ~= 0 or not safe(target) or api.nvim_buf_is_loaded(buf)
      or vim.uv.fs_realpath(path) ~= want or canonical(api.nvim_buf_get_name(buf)) ~= want
      or recovery(buf) or not unchanged() then return "refused" end
    local aborted = false
    local guard = api.nvim_create_autocmd("SwapExists", { buffer = buf, callback = function()
      aborted = true
      vim.v.swapchoice = "a"
    end })
    local ok = pcall(vim.fn.bufload, buf)
    pcall(api.nvim_del_autocmd, guard)
    if not ok or aborted then return "refused" end
  end
  local function verified()
    if not peers_clear() then return false end
    local now = inventory()
    return not now.unsafe and #now.matches == 1 and now.matches[1].buffer == buf
      and vim.uv.fs_realpath(path) == want and safe(target) and not recovery(buf) and unchanged()
  end
  if not verified() then return "refused" end
  api.nvim_set_current_win(target)
  if api.nvim_get_current_win() ~= target or not verified() then return "refused" end
  if api.nvim_get_current_buf() ~= buf then
    -- A clean hidden note can still diverge from disk. Suppress automatic
    -- reload for this switch only, preserving even an inherited option.
    local saved = vim.fn.getbufvar(buf, "&l:autoread")
    local function autoread(value)
      vim.cmd(("noautocmd call setbufvar(%d, '&autoread', %d)"):format(buf, value))
    end
    autoread(0)
    local ok = pcall(vim.cmd, "hide buffer " .. buf)
    if api.nvim_buf_is_valid(buf) then autoread(saved) end
    if not ok then return "refused" end
  end
  if api.nvim_get_current_win() ~= target or api.nvim_get_current_buf() ~= buf or not verified() then return "refused" end
  -- BufReadPost during bufload ran before the note was displayed.
  -- Never reposition a reused (including hidden) buffer.
  local recap = package.loaded["trailmix.recap"]
  if newly_loaded and recap and recap.position_template then recap.position_template(buf) end
  vim.g.trailmix_pending_screen = nil
  return "ok"
end)()
