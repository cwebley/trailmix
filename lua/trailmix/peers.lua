-- Shared by the plugin and the embedded, plugin-free navigation RPC.
local M, uv = {}, vim.uv

function M.private(dir)
  local stat = uv.fs_lstat(dir)
  return stat and stat.type == "directory" and stat.uid == uv.getuid() and stat.mode % 64 == 0
end

function M.identity(socket)
  if type(socket) ~= "string" or socket:sub(1, 1) ~= "/" or vim.fs.normalize(socket, { expand_env = false }) ~= socket
    or not M.private(vim.fs.dirname(socket)) then return end
  local stat = uv.fs_lstat(socket)
  if stat and stat.type == "socket" and stat.uid == uv.getuid() then
    return ("%.0f:%.0f:%d:%d"):format(stat.dev, stat.ino, stat.ctime.sec, stat.ctime.nsec)
  end
end

-- No plugin, recursion, note contents or snapshot permissions required.
local probe = [=[(function()
  local path, marker = unpack(_A)
  if vim.v.vim_did_enter ~= 1 or vim.fn.state("x") ~= "" then return "busy" end
  local api = vim.api
  for _, buf in ipairs(api.nvim_list_bufs()) do
    if api.nvim_buf_is_loaded(buf) then
      local name = api.nvim_buf_get_name(buf)
      local real = vim.uv.fs_realpath(name) or name
      if real == path then return "conflict" end
      if vim.bo[buf].buftype == "" and not vim.b[buf].trailmix_kind
        and not name:match("%.answers%.md$") and not name:match("%.transcript%.md$")
        and not real:match("%.answers%.md$") and not real:match("%.transcript%.md$") then
        for _, line in ipairs(api.nvim_buf_get_lines(buf, 0, -1, false)) do
          if line:find(marker, 1, true) then return "conflict" end
        end
      end
    end
  end
  local registry = package.loaded["trailmix.recap_editors"]
  return vim.json.encode({ pid = vim.fn.getpid(), generation = registry and registry.generation or -1 })
end)()]=]

-- Pin every listener separately, even if a PID has several aliases. Never
-- call our own server. A bounded wait breaks simultaneous cross-editor opens.
function M.guard(peers, path, id)
  local pid = vim.fn.getpid()
  local expr = "luaeval(" .. vim.fn.string(probe) .. ", " .. vim.fn.string({ path, "<!-- trailmix: meeting " .. id .. " -->" }) .. ")"
  local deadline = uv.hrtime() + 1500000000
  local function identities()
    local own = vim.fn.serverlist()
    for socket, peer in pairs(peers) do
      if not peer.identity or M.identity(socket) ~= peer.identity
        or (peer.pid == pid) ~= vim.tbl_contains(own, socket) then return false end
    end
    return true
  end
  return function()
    if not identities() then return false end
    local seen = { [pid] = true }
    for socket, peer in pairs(peers) do
      if not seen[peer.pid] then
        local remaining = math.floor((deadline - uv.hrtime()) / 1000000)
        if remaining <= 0 then return false end
        local result = vim.system({ vim.v.progpath, "--server", socket, "--remote-expr", expr }):wait(math.min(remaining, 350))
        if not result or result.code ~= 0 or result.signal ~= 0 then return false end
        local ok, reply = pcall(vim.json.decode, result.stdout .. result.stderr)
        if not ok or type(reply) ~= "table" or type(reply.pid) ~= "number" or reply.pid < 2 or reply.pid == pid
          or type(reply.generation) ~= "number" or (peer.pid and reply.pid ~= peer.pid)
          or (peer.generation and reply.generation ~= peer.generation) or uv.hrtime() >= deadline then return false end
        peer.pid, peer.generation = reply.pid, reply.generation
        seen[peer.pid] = true
      end
    end
    return identities()
  end
end

-- Plugin commands have no Go RestoreTarget. Take a fresh discovery snapshot
-- before the undo hook and compare it again after the final live check.
local function discover(home)
  local peers, records = {}, {}
  local function add(socket, pid)
    local identity = assert(M.identity(socket))
    local own = vim.tbl_contains(vim.fn.serverlist(), socket)
    if own then assert(not pid or pid == vim.fn.getpid()); pid = vim.fn.getpid() end
    local old = peers[socket]
    if old then
      assert(old.identity == identity and (not old.pid or old.pid == pid))
    end
    peers[socket] = { pid = pid, identity = identity }
  end
  local function scan(dir, visit)
    local handle = assert(uv.fs_scandir(dir))
    while true do
      local name, kind = uv.fs_scandir_next(handle)
      if not name then break end
      if kind ~= "directory" then visit(name, vim.fs.joinpath(dir, name)) end
    end
  end
  scan(home, function(name, file)
    if name:match("^e%-.*%.sock$") then add(file) end
  end)
  local root = vim.fs.joinpath(home, "recap-editors")
  assert(M.private(root))
  scan(root, function(name, file)
    if not name:match("%.json$") then return end
    local stat = assert(uv.fs_lstat(file))
    assert(stat.type == "file" and stat.uid == uv.getuid() and stat.size <= 65536)
    local fd = assert(uv.fs_open(file, uv.constants.O_NONBLOCK, 0))
    local info = uv.fs_fstat(fd)
    local bytes = info and info.type == "file" and info.dev == stat.dev and info.ino == stat.ino and uv.fs_read(fd, 65537, 0)
    uv.fs_close(fd)
    assert(bytes and #bytes == stat.size)
    records[name] = vim.fn.sha256(bytes)
    local record = vim.json.decode(bytes)
    assert(type(record.pid) == "number" and record.pid >= 2 and record.pid % 1 == 0 and name == record.pid .. ".json")
    assert(record.pid <= 2147483647 and type(record.socket) == "string" and record.socket:sub(1, 1) == "/")
    local alive, _, code = uv.kill(record.pid, 0)
    if alive then add(record.socket, record.pid) else assert(code == "ESRCH") end
  end)
  assert(records[vim.fn.getpid() .. ".json"])
  return peers, records
end

function M.plugin(home, path, id)
  local peers, records = discover(home)
  local clear = M.guard(peers, path, id)
  if not clear() then return end
  return function()
    if not clear() then return false end
    local current, after = discover(home)
    if not vim.deep_equal(records, after) then return false end
    for socket, peer in pairs(current) do
      if not peers[socket] or peer.identity ~= peers[socket].identity or (peer.pid and peer.pid ~= peers[socket].pid) then return false end
    end
    return vim.tbl_count(peers) == vim.tbl_count(current)
  end
end

return M
