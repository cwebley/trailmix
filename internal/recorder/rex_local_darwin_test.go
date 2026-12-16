package recorder

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestLocalRexEndpoint(t *testing.T) {
	p := testPaths(t)
	t.Setenv("HOME", p.home)
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("REX_SERVER", "remote")
	t.Setenv("REX_BLOCK", "inherited")
	t.Setenv("REX_CLIENT", "phone")
	check := func(override *string, want string) {
		t.Helper()
		got, err := localRexEndpoint(override)
		if got != want || (err != nil) != (want == "") {
			t.Fatalf("endpoint %q, want %q, error %v", got, want, err)
		}
	}
	check(nil, p.home+"/Library/Application Support/rex/server.sock")
	t.Setenv("XDG_RUNTIME_DIR", p.home+"/runtime")
	check(nil, p.home+"/runtime/rex/server.sock")
	for _, value := range []string{"", "label", "unix:///server.sock", "https://host", "/tmp/../wrong", "/foo\n", "/" + strings.Repeat("x", 103)} {
		check(&value, "")
	}
	t.Setenv("XDG_RUNTIME_DIR", "relative")
	check(nil, "")
	override := p.home + "/custom café.sock"
	check(&override, override)
	t.Setenv("XDG_RUNTIME_DIR", "")
	t.Setenv("HOME", "")
	check(nil, "")
}

// CLI replies are synthetic. LOCAL_PEERPID and listener replacement are real.
func TestLocalRexResolver(t *testing.T) {
	p := testPaths(t)
	t.Setenv("XDG_RUNTIME_DIR", p.home)
	catalogOK(t, os.Mkdir(p.home+"/rex", 0700))
	endpoint := p.home + "/rex/server.sock"
	listen := func() net.Listener {
		l, err := net.Listen("unix", endpoint)
		catalogOK(t, err)
		t.Cleanup(func() { l.Close() })
		catalogOK(t, os.Chmod(endpoint, 0600))
		go func() {
			for {
				conn, err := l.Accept()
				if err != nil {
					return
				}
				var b [1]byte
				_, _ = conn.Read(b[:])
				conn.Close()
			}
		}()
		return l
	}
	binary := p.home + "/fake-rex"
	status := func(pid int) {
		script := fmt.Sprintf(`#!/bin/sh
[ "$1" = --server ] && [ "$2" = unix://%s ] && [ "$3" = --autostart=false ] || exit 1
case "$5" in
version) echo '{"rex_version":"1.0.1","api_revision":31}' ;;
server) [ "$6" = status ] || exit 1
 echo '{"rex_version":"1.0.1","api_revision":31,"endpoint":"unix://%s","pid":%d,"instance_id":"12345678-abcd-1234-abcd-123456789012","host_id":"87654321-1234-abcd-1234-123456789012"}' ;;
*) exit 1 ;;
esac
`, endpoint, endpoint, pid)
		catalogOK(t, os.WriteFile(binary, []byte(script), 0700))
	}
	resolve := func() (rexNative, error) { return resolveLocalRex(binary, nil, p.home+"/nvim") }
	status(os.Getpid())
	if _, err := resolve(); err == nil {
		t.Fatal("missing server")
	}
	l := listen()
	status(os.Getpid() + 1)
	if _, err := resolve(); err == nil {
		t.Fatal("accepted another server PID")
	}
	status(os.Getpid())
	x, err := resolve()
	catalogOK(t, err)
	missing := p.home + "/custom.sock"
	if _, err := resolveLocalRex(binary, &missing, p.home+"/nvim"); err == nil {
		t.Fatal("fell back from missing override")
	}
	if !x.pinned() || x.firstBackground || x.laterBackground || x.serverPID != os.Getpid() {
		t.Fatal("wrong server or gates")
	}
	catalogOK(t, os.Chmod(endpoint, 0660))
	if x.pinned() {
		t.Fatal("shared socket")
	}
	catalogOK(t, l.Close())
	listen()
	if x.pinned() {
		t.Fatal("followed replacement socket")
	}
}

func TestLocalRexAcknowledgement(t *testing.T) {
	for _, fault := range []string{"", "timeout", "wrong server", "moved"} {
		t.Run("dispatch_"+fault, func(t *testing.T) {
			f := newRexLab(t)
			n := f.note("2026-01-01")
			// The fixture launches Neovim as a child of this test binary.
			// Compare the terminal's parent ID without inspecting that process.
			connect := func() {
				p := &localRexProof{server: rexProcess{PID: os.Getppid()}}
				if fault == "wrong server" {
					p.server.PID = os.Getpid()
				}
				f.x.acknowledge, f.x.witness = p.acknowledge, p.witness
				f.connect()
			}
			connect()
			f.fault = fault
			err := f.open(n, true)
			r := f.record(n)
			connect()
			f.fault = ""
			if fault != "" {
				if err == nil || r.State != "pending" || f.open(n, true) == nil || f.record(n) != r || f.created != 1 {
					t.Fatal("unproven creation adopted or repeated")
				}
				return
			}
			catalogOK(t, err)
			catalogOK(t, f.open(n, true))
			if r.State != "verified" || f.record(n) != r || f.created != 1 {
				t.Fatal("lost verified editor")
			}
		})
	}
}

func TestLocalRexClosure(t *testing.T) {
	f := newRexLab(t)
	n := f.note("2026-01-01")
	catalogOK(t, f.open(n, true))
	r := f.record(n)
	child := f.children[r.RPC]
	catalogOK(t, child.Process.Kill())
	_ = child.Wait()
	if err := os.Remove(r.RPC); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	proof := &localRexProof{server: rexProcess{PID: os.Getppid(), Start: 1}, bound: 2}
	if proof.witness(r.rexAttempt).Final {
		t.Fatal("terminal still alive")
	}
	// Replace the synthetic terminal identity with a second exited child.
	other := exec.Command("/usr/bin/true")
	other.Env = []string{"HOME=" + f.p.home}
	catalogOK(t, other.Run())
	r.Owner.Terminal.PID = other.Process.Pid
	data, err := r.encode()
	catalogOK(t, err)
	catalogOK(t, os.WriteFile(r.Home+"/"+r.file(), data, 0600))
	proof.bound = time.Now().UnixNano()
	if proof.witness(r.rexAttempt).Final {
		t.Fatal("new listener retired old editor")
	}
	proof.bound = 2
	initial := f.x.witness
	f.x.witness = func(a rexAttempt) rexWitness {
		if a == r.rexAttempt {
			return proof.witness(a)
		}
		return initial(a)
	}
	f.connect()
	next := f.note(n.Date)
	catalogOK(t, f.open(next, true))
	if f.record(next).Owner.Session == r.Owner.Session || f.record(n) != r {
		t.Fatal("adopted a closed sibling or changed its evidence")
	}
	if err := f.open(n, true); err == nil || !strings.Contains(err.Error(), "confirmed closed") || f.record(n).State != "closed" || f.created != 2 {
		t.Fatal(err)
	}
}
