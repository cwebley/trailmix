package recorder

import (
	"bytes"
	"encoding/json"
	"errors"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/transcription"
)

// Route fixture re-exec before TestMain.
func init() {
	if len(os.Args) == 3 && os.Args[1] == "_reserve" {
		if Run(os.Args[1:]) != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
}

func barrierFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("barrier not reached: %s", path)
}

func TestStopPendingAndReplacement(t *testing.T) {
	p, run := startFixture(t)
	// A late successful preflight must not create a note or contact the next owner.
	catalogOK(t, os.WriteFile(p.home+"/bin/tmux", []byte(`#!/bin/sh
if [ "$1" = -N ]; then
 : > "$HOME/preflight"
 while [ -d "$HOME" ] && [ ! -f "$HOME/release" ]; do /bin/sleep 0.01; done
 printf 'fixture\t1\t1\t0\t0\tfixture\n'
fi
`), 0700))
	done := make(chan error, 1)
	go func() { _, err := run("start"); done <- err }()
	barrierFile(t, p.home+"/preflight")
	pending := exchangeControl(p.socket, nil, controlTimeout)
	if !pending.valid() {
		t.Fatal(pending)
	}
	guard, err := lifecycleLock(p)
	catalogOK(t, err)
	defer guard.Close()
	out, err := run("stop")
	catalogOK(t, err)
	if !strings.Contains(out, pending.MeetingID) || !strings.Contains(out, "startup cancelled before capture") {
		t.Fatal(out)
	}
	guard.Close()
	if _, err := os.Stat(p.home + "/recording"); !os.IsNotExist(err) {
		t.Fatal("capture during preflight")
	}
	_, err = run("record")
	catalogOK(t, err)
	next := awaitStatus(t, p, func(s status) bool { return s.State == "recording" })
	putCatalog(t, p.home+"/release", "")
	if err := <-done; err == nil {
		t.Fatal("revived cancelled attempt")
	}
	now, err := request(p.socket, "status")
	catalogOK(t, err)
	if now.MeetingID != next.MeetingID || now.State != "recording" {
		t.Fatal(now)
	}
	if _, err := os.Stat(p.home + "/meetings"); !os.IsNotExist(err) {
		t.Fatal("late note")
	}
}

func TestStopAtHandoff(t *testing.T) {
	p, _ := startFixture(t)
	t.Setenv("TRAILMIX_HOME", p.home)
	p.helper = p.home + "/bin/capture"
	a, _, err := beginStart(p, false)
	catalogOK(t, err)
	defer a.Close()
	if _, err := lock(p); err == nil {
		t.Fatal("ack before ownership")
	}
	s, err := request(p.socket, "stop")
	catalogOK(t, err)
	if s.State != "stopped" || s.MeetingID != a.identity.MeetingID {
		t.Fatal(s)
	}
	if _, err := a.launch(p, "", ""); err == nil {
		t.Fatal("accepted late plan")
	}
	if _, err := os.Stat(p.home + "/recordings"); !os.IsNotExist(err) {
		t.Fatal("late capture")
	}
}

func TestPlainStopContract(t *testing.T) {
	p, _ := startFixture(t)
	stop := func() (string, string, error) {
		cmd := exec.Command(p.home+"/bin/trailmix", "stop")
		cmd.Dir = p.home
		cmd.Env = []string{"HOME=" + p.home, "TRAILMIX_HOME=" + p.home, "XDG_CONFIG_HOME=" + p.home + "/config", "PATH=" + p.home + "/bin"}
		var out, diag bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &diag
		err := cmd.Run()
		return out.String(), diag.String(), err
	}
	putCatalog(t, p.home+"/config/trailmix/settings.json", "not settings")
	guard, err := lifecycleLock(p)
	catalogOK(t, err)
	defer guard.Close()
	out, diag, err := stop()
	catalogOK(t, err)
	const idle = `{"schema_version":1,"live":false,"state":"idle","started_at":"0001-01-01T00:00:00Z","elapsed_seconds":0}`
	var got bytes.Buffer
	catalogOK(t, json.Compact(&got, []byte(out)))
	if got.String() != idle || diag != "" {
		t.Fatal(out, diag)
	}
	uncertain := func() {
		t.Helper()
		out, diag, err := stop()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 1 || out != "" || !strings.Contains(diag, "recorder_transition") || !strings.Contains(diag, "trailmix status") {
			t.Fatal(out, diag, err)
		}
	}
	owner, _, err := recorderState(p) // pause after the idle decision, before exec
	catalogOK(t, err)
	uncertain()
	owner.Close()
	peer := func(reply string) func() {
		return controlPeer(t, p, func(conn net.Conn) {
			var req map[string]string
			_ = json.NewDecoder(conn).Decode(&req)
			if req["command"] == "stop" {
				_, _ = conn.Write([]byte(reply))
			}
		})
	}
	closePeer := peer("")
	uncertain()
	closePeer()
	closePeer = peer(`{"state":"stopped","elapsed_seconds":5}`)
	out, diag, err = stop()
	closePeer()
	catalogOK(t, err)
	got.Reset()
	catalogOK(t, json.Compact(&got, []byte(out)))
	if got.String() != `{"schema_version":1,"live":true,"state":"stopped","started_at":"0001-01-01T00:00:00Z","elapsed_seconds":5}` || diag != "" {
		t.Fatal(out, diag)
	}
}

func TestCancelledIntent(t *testing.T) {
	p := testPaths(t)
	s := testWriter()
	s.status.State = "pending"
	stop := controlPeer(t, p, s.handleControl)
	defer stop()
	a := attempt{identity: s.identity}
	if !a.current(p) || exchangeControl(p.socket, &a.identity, controlTimeout).Result != "accepted" || a.current(p) {
		t.Fatal("pending check ignored stop")
	}
}

func TestStopBeforeProviderReturns(t *testing.T) {
	p := testPaths(t)
	p.transcribe = true
	p.helper = p.home + "/must-not-exec"
	s := testWriter()
	s.status.State = "starting"
	s.status.Directory = p.home
	closePeer := controlPeer(t, p, s.handleControl)
	defer closePeer()
	entered, release := make(chan struct{}), make(chan struct{})
	backend, err := transcriptionBackend("")
	catalogOK(t, err)
	backend.start = func(string) (*transcription.Runner, error) {
		close(entered)
		<-release
		return nil, errors.New("fixture")
	}
	done := make(chan error, 1)
	go func() { done <- captureWithBackend(p, s, backend) }()
	<-entered
	result := exchangeControl(p.socket, &s.identity, controlTimeout)
	now, err := request(p.socket, "status")
	close(release)
	if result.Result != "accepted" || err != nil || now.State != "stopping" {
		t.Fatal(result, now, err)
	}
	catalogOK(t, <-done)
}

func TestLateReadiness(t *testing.T) {
	p := testPaths(t)
	p.helper = p.home + "/helper"
	catalogOK(t, os.WriteFile(p.helper, []byte(`#!/bin/sh
: > "$3/wait"
/bin/cat >/dev/null
echo '{"type":"started","elapsed_seconds":2}'
while [ -d "$3" ] && [ ! -f "$3/release" ];do /bin/sleep 0.01;done
echo '{"type":"stopped"}'
`), 0700))
	s := testWriter()
	s.status.State, s.status.Directory = "starting", p.home
	s.indicator = newIndicator()
	defer s.indicator.close()
	done := make(chan error, 1)
	go func() { done <- capture(p, s) }()
	barrierFile(t, p.home+"/wait")
	s.stopRecording()
	deadline := time.Now().Add(3 * time.Second)
	for s.snapshot().ElapsedSeconds != 2 && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	now := s.snapshot()
	putCatalog(t, p.home+"/release", "")
	catalogOK(t, <-done)
	if now.State != "stopping" || now.ElapsedSeconds != 2 {
		t.Fatal(now)
	}
}

func TestStopDuringNavigation(t *testing.T) {
	for _, name := range []string{"tmux", "editor", "focus", "targeted-editor", "targeted-focus"} {
		t.Run(name, func(t *testing.T) {
			stage, targeted := strings.CutPrefix(name, "targeted-")
			p, run := startFixture(t)
			listener, err := net.Listen("unix", p.home+"/fixture.sock")
			catalogOK(t, err)
			defer listener.Close()
			script := func(name, body string) {
				t.Helper()
				catalogOK(t, os.WriteFile(p.home+"/bin/"+name, []byte(`#!/bin/sh
hold() {
 if [ "$1" = `+stage+` ]; then
  : > "$HOME/blocked"
  while [ -d "$HOME" ] && [ ! -f "$HOME/release" ]; do /bin/sleep 0.01; done
 fi
}
`+body), 0700))
			}
			script("tmux", `case "$1 $2" in
 '-N list-clients') printf 'fixture\t%s\t1\t0\t0\tfixture\n' "$PPID";;
 '-N list-panes') hold tmux
 if [ -f "$HOME/@trailmix_meeting" ]; then
 printf '%s\ttarget\t%%1\t%s\t%s\t0\tnvim\t%s\t%s\n' "$(/bin/cat "$HOME/session")" "$(/bin/cat "$HOME/@trailmix_meeting")" "$(/bin/cat "$HOME/@trailmix_note")" "$(/bin/cat "$HOME/@trailmix_editor")" "$PPID"
 fi;;
 'set-option -p') echo "$6" > "$HOME/$5";;
 new-session*) echo "$4" > "$HOME/session"; while [ "$1" != --listen ]; do shift || exit 1; done
 /bin/mv "$HOME/fixture.sock" "$2" || exit 1
 echo new >> "$HOME/actions"; printf 'target\t%%1\n';;
 display-message*) printf 'nvim\t0\t%s\n' "$PPID";;
 switch-client*) echo switch >> "$HOME/actions";;
esac`)
			script("nvim", `case "$4" in
 v:vim_did_enter*) hold editor;echo 1;;
 *"'inspect'"*) printf '{"pid":%s,"related":false,"unsafe":false,"matches":[],"swaps":[]}' "$PPID";;
 *) echo show >> "$HOME/actions";echo ok;;
esac`)
			script("aerospace", `if [ "$1" = list-windows ];then hold focus;printf '[{"window-id":1,"app-pid":%s}]\n' "$PPID";else echo focus >> "$HOME/actions";fi`)
			script("capture", `echo '{"type":"started"}'
/bin/cat >/dev/null
: > "$HOME/eof"
echo '{"type":"stopped"}'`)
			done := make(chan error, 1)
			go func() { _, err := run("start"); done <- err }()
			barrierFile(t, p.home+"/blocked")
			active, err := request(p.socket, "status")
			catalogOK(t, err)
			if _, err := run("title", "--meeting", active.MeetingID, "Fixture"); err == nil {
				t.Fatal("title raced active capture")
			}
			if _, err := run("retry", "--output", active.Directory); err == nil {
				t.Fatal("retry raced active capture")
			}
			if targeted {
				owner := exchangeControl(p.socket, nil, controlTimeout)
				if !owner.valid() || owner.MeetingID != active.MeetingID {
					t.Fatal(owner)
				}
				if got := exchangeControl(p.socket, &owner.writerIdentity, controlTimeout); got.Result != "accepted" {
					t.Fatal(got)
				}
			} else {
				out, err := run("stop")
				if err != nil || !strings.Contains(out, "stopped") {
					t.Fatal(out, err)
				}
			}
			barrierFile(t, p.home+"/eof")
			putCatalog(t, p.home+"/release", "")
			if err := <-done; err == nil {
				t.Fatal("reported stale success")
			}
			actions, _ := os.ReadFile(p.home + "/actions")
			if string(actions) != map[string]string{"tmux": "", "editor": "new\n", "focus": "new\nshow\nswitch\n"}[stage] {
				t.Fatalf("stale actions: %q", actions)
			}
		})
	}
}

func TestCompletionWaitsForDrainAndWarning(t *testing.T) {
	p := testPaths(t)
	s := testWriter()
	s.status.Note = &meetingNote{}
	s.indicator = newIndicator()
	defer s.indicator.close()
	shutdown, err := s.listen(p)
	catalogOK(t, err)
	defer shutdown()
	reply := make(chan status, 1)
	go func() { result, _ := request(p.socket, "stop"); reply <- result }()
	<-s.stop
	var steps []string
	entered, release := make(chan struct{}), make(chan struct{})
	drain := func() { steps = append(steps, "drain"); close(entered); <-release }
	save := func(_ paths, v status) error {
		steps = append(steps, v.State)
		if len(steps) == 3 {
			return errors.New("disk full")
		}
		return nil
	}
	export := func(paths, string) error { steps = append(steps, "export"); return errors.New("sidecar busy") }
	done := make(chan error, 1)
	go func() { done <- s.finalize(p, nil, drain, save, export) }()
	<-entered
	if v := s.snapshot(); v.State != "stopped" || v.Capture.State != "stopped" {
		t.Fatal(v)
	}
	select {
	case <-reply:
		t.Fatal("premature completion")
	default:
	}
	close(release)
	if err := <-done; err == nil {
		t.Fatal("lost save failure")
	}
	shutdown()
	v := <-reply
	if strings.Join(steps, ",") != "stopped,drain,stopped,export,failed" || v.State != "failed" || v.Capture.State != "stopped" || !strings.Contains(v.Error, "disk full") || !strings.Contains(strings.Join(v.Warnings, ""), "sidecar busy") {
		t.Fatal(steps, v)
	}
}
