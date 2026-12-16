package recorder

import (
	"fmt"
	"io"
	"net"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"
)

func fixtureBinding(t *testing.T) launcherBinding {
	p := testPaths(t)
	bin := t.TempDir()
	b := launcherBinding{p: p, dir: p.home + "/ipc", cli: bin + "/trailmix", helper: bin + "/trailmix-launcher"}
	for _, name := range []string{b.cli, b.helper} {
		catalogOK(t, os.WriteFile(name, []byte("fixture"), 0700))
	}
	b.request = b.identity()
	if b.request == "" {
		t.Fatal("invalid binding")
	}
	return b
}

func TestLauncherRace(t *testing.T) {
	b := fixtureBinding(t)
	var panel Panel
	results := make(chan error, 2)
	start := make(chan struct{}, 2)
	release := make(chan struct{})
	deadline := time.Now().Add(activationTimeout)
	for range 2 {
		go func() { results <- b.activate(deadline, func() error { start <- struct{}{}; <-release; return nil }) }()
	}
	for range 2 {
		select {
		case <-start:
		case <-time.After(time.Second):
			t.Fatal("startup")
		}
	}
	// Both clients missed the endpoint. Only one process may build a panel.
	servers := make(chan *panelServer, 2)
	for range 2 {
		go func() { s, _ := b.listen(); servers <- s }()
	}
	for range 2 {
		if s := <-servers; s != nil {
			defer s.guard.Close()
			defer s.listener.Close()
			if panel.server != nil {
				t.Fatal("two panels")
			}
			panel.server = s
		}
	}
	close(release)
	if panel.server == nil {
		t.Fatal("no listener")
	}
	for range 2 {
		for !panel.Raise() {
			if time.Now().After(deadline) {
				t.Fatal("no request")
			}
			runtime.Gosched()
		}
		if panel.Raise() {
			t.Fatal("concurrent focus requests")
		}
		panel.Acknowledge(true)
	}
	for range 2 {
		catalogOK(t, <-results)
	}
	// An incompatible protocol, arbitrary text or another home must never reach AppKit.
	other := fixtureBinding(t)
	for _, message := range []string{strings.Replace(b.request, "v1", "v0", 1), b.request + "open\n", other.request} {
		c, err := net.Dial("unix", b.socket())
		catalogOK(t, err)
		catalogOK(t, c.SetDeadline(time.Now().Add(time.Second)))
		_, err = io.WriteString(c, message)
		catalogOK(t, err)
		catalogOK(t, c.(*net.UnixConn).CloseWrite())
		reply, err := io.ReadAll(c)
		c.Close()
		if err != nil || len(reply) != 0 || panel.Raise() {
			t.Fatalf("unexpected reply: %q %v", reply, err)
		}
	}
	// No key window acknowledgement. Do not launch a second copy or report success.
	if b.activate(time.Now().Add(80*time.Millisecond), func() error { t.Fatal("restarted"); return nil }) == nil {
		t.Fatal("unacknowledged")
	}
}

func TestLauncherRefusals(t *testing.T) {
	b := fixtureBinding(t)
	if err := Run([]string{"launcher", "stop"}); err == nil {
		t.Fatal("arguments")
	}
	t.Setenv("TRAILMIX_DISABLE_LAUNCHER", "1")
	if Run([]string{"launcher"}) != noLauncher {
		t.Fatal("activation enabled")
	}
	t.Setenv("TRAILMIX_DISABLE_LAUNCHER", "")
	t.Setenv("HOME", b.p.home)
	t.Setenv("TMUX", "")
	t.Setenv("TRAILMIX_HOME", "relative")
	if err := Run([]string{"launcher"}); err != noLauncher {
		t.Fatal(err)
	}
	count := 0
	if b.activate(time.Now().Add(60*time.Millisecond), func() error { count++; return nil }) == nil || count != 1 {
		t.Fatal("slow startup", count)
	}
	catalogOK(t, os.Mkdir(b.dir, 0700))
	catalogOK(t, os.Symlink(b.cli, b.socket()))
	if _, err := b.listen(); err == nil {
		t.Fatal("symlink accepted")
	}
	if b.activate(time.Now().Add(time.Second), func() error { t.Fatal("unsafe startup"); return nil }) == nil {
		t.Fatal("unsafe endpoint")
	}
	catalogOK(t, os.Remove(b.socket()))
	catalogOK(t, os.Chmod(b.dir, 0755))
	if _, err := b.listen(); err == nil {
		t.Fatal("public directory")
	}
	b.request = b.identity()
	if !b.bound() {
		t.Fatal("fixture environment")
	}
	t.Setenv("XDG_RUNTIME_DIR", b.p.home+"/other-runtime")
	if b.bound() {
		t.Fatal("changed Rex socket root")
	}
	b.request = b.identity()
	t.Setenv("TMUX", "/fixture,1,0")
	if b.bound() {
		t.Fatal("changed tmux")
	}
	b.request = b.identity()
	if !b.bound() {
		t.Fatal("rebind")
	}
	catalogOK(t, os.Rename(b.p.home, b.p.home+"-old"))
	defer os.RemoveAll(b.p.home + "-old")
	catalogOK(t, os.Mkdir(b.p.home, 0700))
	if b.identity() == "" || b.bound() {
		t.Fatal("replacement home must have a valid but distinct binding")
	}
}

func TestPanelBrowse(t *testing.T) {
	binding := fixtureBinding(t)
	p := binding.p
	catalogFixture(t, p.home)
	putCatalog(t, p.home+"/meetings/bad.json", "PRIVATE")
	before := catalogTree(t, p.home)
	a, b := testWriter(), testWriter()
	a.identity.MeetingID = catalogID
	b.identity.MeetingID = catalogID
	now := time.Now()
	a.clockUpdated = now
	b.clockUpdated = now
	list := binding.panelHistory
	h := list()
	if len(h.Recent) != 1 || h.Status != "Partial history" || strings.Contains(fmt.Sprint(h), "PRIVATE") {
		t.Fatal(h)
	}
	row := h.Recent[0]
	opened := make(chan string, 2)
	m := Panel{live: observer{now: func() time.Time { return now }}, history: h, refreshed: now, list: list, open: func(id string) string { opened <- id; return openFailed }}
	push := func(s *session) PanelView {
		now = now.Add(time.Second)
		m.refreshed = now
		req, ok := m.live.poll()
		if !ok {
			t.Fatal("poll")
		}
		m.live.receive(req, s.brief())
		return m.Tick()
	}
	first, next := push(a), push(b)
	if first.Activity == next.Activity || !strings.Contains(next.Status, catalogID) || strings.Contains(fmt.Sprint(next), b.identity.Instance) {
		t.Fatal(first, next)
	}
	if len(opened) != 0 || before != catalogTree(t, p.home) {
		t.Fatal("browse side effects")
	}
	wait := func(prefix string) {
		deadline := time.Now().Add(time.Second)
		for !strings.HasPrefix(m.Tick().Navigation, prefix) {
			if time.Now().After(deadline) {
				t.Fatal(m.Tick())
			}
			runtime.Gosched()
		}
	}
	m.Open(row.ID, row.Revision)
	wait("Could not open")
	if len(opened) != 1 || <-opened != catalogID {
		t.Fatal("wrong ID")
	}
	t.Run("changed launch context", func(t *testing.T) {
		t.Setenv("XDG_RUNTIME_DIR", p.home+"/changed")
		m.Open(row.ID, row.Revision)
		wait(openContextChanged)
		if len(opened) != 0 {
			t.Fatal("dispatched with changed context")
		}
	})
	putCatalog(t, p.home+"/meetings/"+row.ID+".json", "damaged")
	m.Open(row.ID, row.Revision)
	wait("Selection changed")
	if len(opened) != 0 {
		t.Fatal("opened stale row")
	}
}
