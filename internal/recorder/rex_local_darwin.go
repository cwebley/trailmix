package recorder

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

// Ask the kernel who is listening. No protocol bytes are sent here. All
// Rex operations go through the CLI with an explicit Unix address.
func rexPeer(path string) int {
	conn, err := net.DialTimeout("unix", path, 150*time.Millisecond)
	if err != nil {
		return 0
	}
	defer conn.Close()
	raw, err := conn.(*net.UnixConn).SyscallConn()
	if err != nil {
		return 0
	}
	var pid int
	if raw.Control(func(fd uintptr) {
		peer, err := unix.GetsockoptInt(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERPID)
		if err == nil && peer > 1 {
			pid = peer
		}
	}) != nil {
		return 0
	}
	return pid
}

// Match Rex 1.0.1 on macOS, not the invoking terminal's server or client.
func localRexEndpoint(override *string) (string, error) {
	var path string
	if override != nil {
		path = *override
	} else if root := os.Getenv("XDG_RUNTIME_DIR"); root != "" {
		if !safeAbsolute(root) {
			return "", errLocalRex
		}
		path = filepath.Join(root, "rex", "server.sock")
	} else {
		home, err := os.UserHomeDir()
		if err != nil || !safeAbsolute(home) {
			return "", errLocalRex
		}
		path = filepath.Join(home, "Library", "Application Support", "rex", "server.sock")
	}
	if !rexSocketPath(path) {
		return "", errLocalRex
	}
	return path, nil
}

func rexSocketPath(path string) bool {
	return safeAbsolute(path) && utf8.ValidString(path) && !strings.ContainsAny(path, "\r\n\t") && len(path) < len(unix.RawSockaddrUnix{}.Path)
}

// Resolve one path only. Never retry a different endpoint on failure.
func rexListener(path string) os.FileInfo {
	if !rexSocketPath(path) {
		return nil
	}
	d, problem := openCatalogDir(filepath.Dir(path))
	if problem != "" {
		return nil
	}
	defer d.Close()
	dir, err := d.Stat()
	if err != nil || dir.Mode().Perm() != 0700 || int(dir.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return nil
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0600 || int(info.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() {
		return nil
	}
	return info
}

// A resolver is scoped to one navigation operation. The binary paths are
// trusted inputs, not names to look up inside the server's environment.
func resolveLocalRex(binary string, override *string, nvim string) (rexNative, error) {
	var zero rexNative
	endpoint, err := localRexEndpoint(override)
	if err != nil {
		return zero, err
	}
	listener := rexListener(endpoint)
	if listener == nil || !safeAbsolute(binary) || !safeAbsolute(nvim) {
		return zero, errLocalRex
	}
	server, _ := rexLocalProcess(rexPeer(endpoint))
	if server.Start <= 0 {
		return zero, errLocalRex
	}
	c := rexCLI{binary: binary, endpoint: endpoint, listener: listener, serverPID: server.PID, run: (*exec.Cmd).Run}
	c.localRevision31 = func() bool {
		info := rexListener(endpoint)
		if info == nil || !os.SameFile(info, listener) || rexPeer(endpoint) != server.PID {
			return false
		}
		proc, _ := rexLocalProcess(server.PID)
		return proc == server
	}
	var first rexStatus
	if c.call(&first, "server", "status", "--json") != nil || first.PID != server.PID || first.Endpoint != c.address() || first.Version != "1.0.1" || first.Revision != 31 || !rexUUID.MatchString(first.Instance) || !rexUUID.MatchString(first.Host) {
		return zero, errLocalRex
	}
	c.instance, c.host = first.Instance, first.Host
	if err := c.version(); err != nil {
		return zero, err
	}
	proof := &localRexProof{server: server, bound: listener.Sys().(*syscall.Stat_t).Birthtimespec.Nano()}
	return rexNative{rexCLI: c, nvim: nvim, process: rexLocalProcess, witness: proof.witness, acknowledge: proof.acknowledge}, nil
}

// Only the caller holding navigationLock can acknowledge its own successful
// creation reply. Do not reconstruct a lost reply by scanning sessions.
type localRexProof struct {
	server  rexProcess
	bound   int64
	attempt rexAttempt
	owner   rexOwner
}

func (p *localRexProof) linked(a rexAttempt, o rexOwner) bool {
	editor, parent := rexLocalProcess(o.Editor.PID)
	terminal, server := rexLocalProcess(o.Terminal.PID)
	return o.valid() && editor == o.Editor && parent == terminal.PID && terminal == o.Terminal && server == p.server.PID && rexPeer(a.RPC) == editor.PID
}

func (p *localRexProof) acknowledge(a rexAttempt, o rexOwner) bool {
	if p.attempt != (rexAttempt{}) || !p.linked(a, o) {
		return false
	}
	p.attempt, p.owner = a, o
	return true
}

func rexExited(pid int) bool {
	return pid > 1 && int(int32(pid)) == pid && unix.Kill(pid, 0) == unix.ESRCH
}

func (p *localRexProof) witness(a rexAttempt) rexWitness {
	d, problem := openCatalogDir(a.Home)
	if problem != "" {
		return rexWitness{}
	}
	defer d.Close()
	r, err := readRexRecord(d, a.rexBinding)
	if err != nil || r.rexAttempt != a {
		return rexWitness{}
	}
	o := r.Owner
	switch r.State {
	case "pending":
		if a != p.attempt {
			return rexWitness{}
		}
		o = p.owner
	case "verified":
		// Only a completed dispatch can retire. Both PIDs must be gone,
		// not just unreachable. A newer server could be restoring tabs.
		if p.server.Start > 0 && p.server.Start <= p.bound && p.bound < o.Terminal.Start &&
			rexExited(o.Editor.PID) && rexExited(o.Terminal.PID) {
			if _, err := os.Lstat(a.RPC); os.IsNotExist(err) {
				return rexWitness{Original: o, Final: true}
			}
		}
	default:
		return rexWitness{}
	}
	if !p.linked(a, o) {
		return rexWitness{}
	}
	return rexWitness{Original: o}
}
