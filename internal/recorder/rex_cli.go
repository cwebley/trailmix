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

// No installed resolver yet. A socket path and CLI version alone cannot
// prove the server build, local transport or launch continuity. Only tests
// supply these qualifications. Do not infer them from a successful call.
type rexCLI struct {
	binary, endpoint string
	listener         os.FileInfo
	localRevision31  func() bool
	run              func(*exec.Cmd) error
}

func (c rexCLI) pinned() bool {
	if !safeAbsolute(c.binary) || !safeAbsolute(c.endpoint) || strings.ContainsAny(c.endpoint, "\r\n\t") || c.listener == nil || c.localRevision31 == nil {
		return false
	}
	info, err := os.Lstat(c.endpoint)
	if err != nil || info.Mode()&os.ModeSocket == 0 || !os.SameFile(info, c.listener) {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid() && c.localRevision31()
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

func (c rexCLI) call(out any, args ...string) error {
	if !c.pinned() {
		return errLocalRex
	}
	home, err := os.MkdirTemp("", "trailmix-rex-")
	if err != nil {
		return errLocalRex
	}
	defer os.RemoveAll(home)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	address := (&url.URL{Scheme: "unix", Path: c.endpoint}).String()
	cmd := exec.CommandContext(ctx, c.binary, append([]string{"--server", address, "--autostart=false", "--timeout=1s"}, args...)...)
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "XDG_CONFIG_HOME=" + home, "LANG=en_US.UTF-8"}
	cmd.WaitDelay = 250 * time.Millisecond
	var output rexOutput
	cmd.Stdout = &output
	if !c.pinned() || c.run == nil || c.run(cmd) != nil || ctx.Err() != nil || output.overflow || !c.pinned() || !decodeCatalog(output.buf.Bytes(), out) {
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
	return nil
}

type rexWindow struct {
	Window string   `json:"window_id"`
	Blocks []string `json:"block_ids"`
}

func (c rexCLI) create(a rexAttempt, nvim, dir, session string) (rexWindow, string, error) {
	args := []string{"new", "trailmix-" + a.Day}
	if session != "" {
		args = []string{"window", "new", "-s", session, "--focus=false"}
	}
	args = append(args, "--shell=none", "-c", dir, "--json", "--", nvim, "--listen", a.RPC, "--", a.Path)
	var w rexWindow
	if session == "" {
		var result struct {
			Session string            `json:"session_id"`
			Windows []json.RawMessage `json:"initial_windows"`
		}
		if c.call(&result, args...) != nil || len(result.Windows) != 1 || !decodeCatalog(result.Windows[0], &w) {
			return w, "", errRexUncertain
		}
		session = result.Session
	} else if c.call(&w, args...) != nil {
		return w, "", errRexUncertain
	}
	if len(w.Blocks) != 1 || session == "" || w.Window == "" || w.Blocks[0] == "" {
		return w, "", errRexUncertain
	}
	return w, session, nil
}

// Use the window list and the block's own nested membership separately.
// Response details not established by the disposable trial remain fixtures.
func (c rexCLI) member(o rexOwner) bool {
	if !o.valid() {
		return false
	}
	var session struct {
		ID      string            `json:"session_id"`
		Active  string            `json:"active_window_id"`
		Windows []json.RawMessage `json:"windows"`
	}
	if c.call(&session, "session", "inspect", o.Session, "--json") != nil || session.ID != o.Session {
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
	if !seen[o.Window] || !seen[session.Active] {
		return false
	}
	var inspection struct {
		Block struct {
			Session string `json:"session_id"`
			Window  string `json:"window_id"`
			ID      string `json:"block_id"`
			Kind    string `json:"kind"`
		} `json:"block"`
	}
	if c.call(&inspection, "block", "inspect", "-s", o.Session, o.Block, "--json") != nil {
		return false
	}
	b := inspection.Block
	if b.Session != o.Session || b.Window != o.Window || b.ID != o.Block || b.Kind != "terminal" {
		return false
	}
	var process struct {
		Running bool
		PID     int
	}
	return c.call(&process, "block", "call", "-s", o.Session, "-b", o.Block, "process") == nil && process.Running && process.PID == o.Terminal.PID
}
