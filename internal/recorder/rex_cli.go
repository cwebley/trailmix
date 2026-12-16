package recorder

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// The resolver must bind the listener to a local process independently
// of the server's own status reply.
type rexCLI struct {
	binary, endpoint string
	listener         os.FileInfo
	localRevision31  func() bool
	instance, host   string
	serverPID        int
	run              func(*exec.Cmd) error
}

func (c rexCLI) pinned() bool {
	if !safeAbsolute(c.binary) || !safeAbsolute(c.endpoint) || strings.ContainsAny(c.endpoint, "\r\n\t") || c.listener == nil || c.localRevision31 == nil {
		return false
	}
	return c.sameListener() && c.localRevision31()
}

func (c rexCLI) sameListener() bool {
	info, err := os.Lstat(c.endpoint)
	if err != nil || info.Mode()&os.ModeSocket == 0 || !os.SameFile(info, c.listener) {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid()
}

type rexOutput struct {
	buf      bytes.Buffer
	overflow bool
}

func (b *rexOutput) Write(data []byte) (int, error) {
	if b.buf.Len()+len(data) > rexLimit {
		b.overflow = true
		return len(data), nil
	}
	return b.buf.Write(data)
}

var errLocalRex = errors.New("cannot verify local Rex 1.0.1; start the original local Rex server and retry trailmix open")

func (c rexCLI) address() string {
	return (&url.URL{Scheme: "unix", Path: c.endpoint}).String()
}

func (c rexCLI) call(out any, args ...string) error {
	return c.guardedCall(nil, out, args...)
}

func (c rexCLI) guardedCall(current func() bool, out any, args ...string) error {
	before, after := errLocalRex, errLocalRex
	if current != nil {
		before, after = errRexNotSent, errRexUncertain
	}
	if !c.pinned() {
		return before
	}
	home, err := os.MkdirTemp("", "trailmix-rex-")
	if err != nil {
		return before
	}
	defer os.RemoveAll(home)
	// Each probe has its own bound. A slow final guard must not consume
	// the runner's timeout and turn a safe refusal into a pending launch.
	deadline := time.Now().Add(2 * time.Second)
	if !c.pinned() || c.run == nil || current != nil && (!current() || !c.sameListener()) || !time.Now().Before(deadline) {
		return before
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	address := c.address()
	cmd := exec.CommandContext(ctx, c.binary, append([]string{"--server", address, "--autostart=false", "--timeout=1s"}, args...)...)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "LANG=en_US.UTF-8"}
	cmd.WaitDelay = 250 * time.Millisecond
	var output rexOutput
	cmd.Stdout = &output
	runErr := c.run(cmd)
	if current != nil && (errors.Is(runErr, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded)) {
		return errors.Join(after, context.DeadlineExceeded)
	}
	if runErr != nil || ctx.Err() != nil || output.overflow || !c.pinned() || !decodeCatalog(output.buf.Bytes(), out) {
		return after
	}
	return nil
}

type rexStatus struct {
	Version  string `json:"rex_version"`
	Revision int    `json:"api_revision"`
	Instance string `json:"instance_id"`
	Host     string `json:"host_id"`
	Endpoint string
	PID      int
}

// Compare with the original handshake, not just the restored target IDs.
func (c rexCLI) serverStatus() error {
	var v rexStatus
	if c.instance == "" || c.host == "" || c.serverPID < 2 ||
		c.call(&v, "server", "status", "--json") != nil ||
		v.Version != "1.0.1" || v.Revision != 31 || v.Instance != c.instance ||
		v.Host != c.host || v.PID != c.serverPID || v.Endpoint != c.address() {
		return errLocalRex
	}
	return nil
}

func (c rexCLI) version() error {
	var v struct {
		Version  string `json:"rex_version"`
		Revision int    `json:"api_revision"`
	}
	if c.call(&v, "version", "--json") != nil || v.Version != "1.0.1" || v.Revision != 31 {
		return errLocalRex
	}
	return c.serverStatus()
}

type rexWindow struct {
	Window string   `json:"window_id"`
	Blocks []string `json:"block_ids"`
}

func (c rexNative) create(a rexAttempt, launch []string, dir string, sibling rexRecord, current, writer func() bool) (rexWindow, string, error) {
	if err := c.serverStatus(); err != nil {
		return rexWindow{}, "", errRexNotSent
	}
	// --focus=false can still activate the new window in an empty session.
	session := sibling.Owner.Session
	if session != "" && !c.live(sibling.rexAttempt, sibling.Owner) || !current() {
		return rexWindow{}, "", errRexNotSent
	}
	args := []string{"new", "trailmix-" + a.Day}
	if session != "" {
		args = []string{"window", "new", "-s", session, "--focus=false"}
	}
	args = append(args, "--shell=none", "-c", dir, "--json", "--")
	args = append(args, launch...)
	// Finish slow record, note and peer checks before the final session
	// snapshot. Only a writer sample and the listener/deadline checks follow.
	authorize := func() bool {
		if !current() {
			return false
		}
		pid, err := c.editor(a).Inspect()
		if err != nil || pid != 0 {
			return false
		}
		if session != "" && !c.activeWindow(session, sibling.Owner.Window) {
			return false
		}
		return writer()
	}
	var w rexWindow
	if session == "" {
		var result struct {
			Session string            `json:"session_id"`
			Windows []json.RawMessage `json:"initial_windows"`
		}
		if err := c.guardedCall(authorize, &result, args...); err != nil {
			return w, "", err
		}
		if len(result.Windows) != 1 || !decodeCatalog(result.Windows[0], &w) {
			return w, "", errRexUncertain
		}
		session = result.Session
	} else if err := c.guardedCall(authorize, &w, args...); err != nil {
		return w, "", err
	}
	if len(w.Blocks) != 1 || session == "" || w.Window == "" || w.Blocks[0] == "" || c.serverStatus() != nil {
		return w, "", errRexUncertain
	}
	return w, session, nil
}

// Use the window list and the block's own nested membership separately.
// Use the scoped list, not block inspect: the latter includes API
// documentation larger than our bounded response buffer.
func (c rexCLI) member(o rexOwner) bool {
	if !o.valid() || c.serverStatus() != nil || !c.activeWindow(o.Session, o.Window) {
		return false
	}
	return c.terminalMember(o)
}

func (c rexCLI) activeWindow(id, required string) bool {
	var session struct {
		ID      string            `json:"session_id"`
		Active  string            `json:"active_window_id"`
		Windows []json.RawMessage `json:"windows"`
	}
	if c.call(&session, "session", "inspect", id, "--json") != nil || session.ID != id {
		return false
	}
	seen := map[string]bool{}
	for _, raw := range session.Windows {
		var w struct {
			ID string `json:"window_id"`
		}
		if !decodeCatalog(raw, &w) || !rexUUID.MatchString(strings.TrimPrefix(w.ID, "window:")) || !strings.HasPrefix(w.ID, "window:") || seen[w.ID] {
			return false
		}
		seen[w.ID] = true
	}
	return seen[session.Active] && seen[required]
}

func (c rexCLI) terminalMember(o rexOwner) bool {
	var list struct {
		Blocks []struct {
			ID                string `json:"block_id"`
			Window            string `json:"window_id"`
			Host              string `json:"host_id"`
			Creator           string `json:"creator_name"`
			Placement, Flavor string
		}
	}
	if c.call(&list, "block", "ls", "-s", o.Session, "-w", o.Window, "--json") != nil {
		return false
	}
	found := false
	for _, b := range list.Blocks {
		if b.ID != o.Block {
			continue
		}
		if found || b.Window != o.Window || b.Host != c.host || b.Placement != "placed" ||
			b.Creator != "com.superlogical.terminal" || b.Flavor != "com.superlogical.terminal.shell" {
			return false
		}
		found = true
	}
	var process struct {
		Child struct{ PID int }
	}
	return found && c.call(&process, "block", "call", "-s", o.Session, "-b", o.Block, "process") == nil &&
		process.Child.PID == o.Terminal.PID && c.serverStatus() == nil
}
