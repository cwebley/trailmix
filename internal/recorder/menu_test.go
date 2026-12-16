package recorder

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func awaitMenu(t *testing.T, m *Menu, ready func(MenuView) bool) MenuView {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		v := m.Tick(false)
		if ready(v) {
			return v
		}
		if time.Now().After(deadline) {
			t.Fatalf("menu timeout: %+v", v)
		}
		runtime.Gosched()
	}
}

func TestOpenFeedback(t *testing.T) {
	home := t.TempDir()
	fake := filepath.Join(home, "cli")
	catalogOK(t, os.WriteFile(fake, []byte(`#!/bin/sh
printf '%s\n' "$1" >&2
exit "$2"
`), 0700))
	tab := "01234567-89ab-cdef-0123-456789abcdef"
	ready := "Rex editor ready for \"PRIVATE\" (trailmix-2026-04-01); tab selection unavailable. " + (rexOwner{Session: "session:" + tab, Window: "window:" + tab}).directions()
	tmux := `Existing tmux editor ready for "/PRIVATE"; select trailmix-2026-04-01 window $0:@1 pane %2 manually`
	closed := "trailmix: navigation_failed: meeting " + catalogID + ` at "/PRIVATE": Rex editor confirmed closed; retry to open; note: /PRIVATE; retry with trailmix open --meeting ` + catalogID
	for _, tc := range []struct{ line, status, want string }{
		{ready, "0", "In Rex, select trailmix-2026-04-01 tab " + tab + " manually."},
		{ready, "1", openFailed},
		{"PRIVATE", "1", openFailed},
		{tmux, "0", "Select the existing meeting pane in tmux manually."},
		{tmux + "\nPRIVATE", "0", openUnspecified},
		{tmux + "\n" + ready, "0", openUnspecified},
		{ready + "\n" + tmux, "0", openUnspecified},
		{closed, "1", openClosed},
		{closed, "2", openFailed},
		{closed + "\nPRIVATE", "1", openFailed},
		{strings.ReplaceAll(closed, catalogID, otherID), "1", openFailed},
		{strings.Replace(closed, "Rex editor confirmed closed", "Rex ownership uncertain", 1), "1", openFailed},
		{"", "0", "Notes opened"},
		{"PRIVATE\n" + ready, "0", "Notes opened. Check the workspace for the meeting tab."},
		{ready + "\n" + strings.Repeat("x", rexLimit), "0", "Notes opened. Check the workspace for the meeting tab."},
	} {
		cmd := exec.Command(fake, tc.line, tc.status)
		cmd.Env = []string{"HOME=" + home}
		if got := openFeedback(cmd, catalogID); got != tc.want {
			t.Fatal(got)
		}
	}
}

func TestOpenFeedbackInheritedStderr(t *testing.T) {
	cmd := exec.Command("/bin/sh", "-c", `echo 'Existing tmux editor ready for "/PRIVATE"; select trailmix-2026-04-01 window $0:@1 pane %2 manually' >&2
/bin/sleep 5 &
exit 0`)
	cmd.Env = []string{"HOME=" + t.TempDir()}
	start := time.Now()
	if got := openFeedback(cmd, catalogID); got != openUnspecified || time.Since(start) > 4*time.Second {
		t.Fatal(got, time.Since(start))
	}
}

func TestOpenFeedbackIncompleteClosure(t *testing.T) {
	closed := "trailmix: navigation_failed: meeting " + catalogID + ` at "/PRIVATE": Rex editor confirmed closed; retry to open; note: /PRIVATE; retry with trailmix open --meeting ` + catalogID
	cmd := exec.Command("/bin/sh", "-c", `printf '%s' "$1" >&2
(/bin/sleep 3; echo PRIVATE >&2) &
exit 1`, "cli", closed)
	cmd.Env = []string{"HOME=" + t.TempDir()}
	if got := openFeedback(cmd, catalogID); got != openFailed {
		t.Fatal(got)
	}
}

func TestMenuContention(t *testing.T) {
	p := testPaths(t)
	s := testWriter()
	s.clockUpdated = time.Now()
	controlPeer(t, p, s.handleControl)
	blocked := make(chan struct{})
	defer close(blocked)
	opening, listing := make(chan string, 1), make(chan struct{})
	m := &Menu{live: observer{now: time.Now}, read: func() briefStatus { return readBrief(p, pollDeadline) }, stop: func(id writerIdentity) controlResult { return exchangeControl(p.socket, &id, controlTimeout) },
		history: menuHistory{Recent: []menuRow{{ID: catalogID, Label: "PRIVATE"}}},
		open:    func(id string) string { opening <- id; <-blocked; return "Notes opened" },
		list:    func() menuHistory { close(listing); <-blocked; return menuHistory{} }}
	m.Open(otherID)
	m.Open(catalogID)
	m.Tick(true)
	select {
	case id := <-opening:
		if id != catalogID {
			t.Fatal(id)
		}
	case <-time.After(time.Second):
		t.Fatal("open blocked")
	}
	select {
	case <-listing:
	case <-time.After(time.Second):
		t.Fatal("list blocked")
	}
	v := awaitMenu(t, m, func(v MenuView) bool { return v.Stop != 0 })
	if !strings.Contains(v.Label, "recording 00:00:00") || strings.Contains(v.Label, "PRIVATE") || len(v.Details) != 3 || !strings.Contains(v.Summary, "transcription") {
		t.Fatal(v)
	}
	m.Stop(v.Stop)
	v = awaitMenu(t, m, func(v MenuView) bool { return strings.Contains(v.Delivery, "accepted") })
	if !strings.Contains(v.Delivery, "Save not confirmed") || v.Stop != 0 {
		t.Fatal(v)
	}
	select {
	case <-s.stop:
	default:
		t.Fatal("note-free writer not stopped")
	}
}

func TestMenuSelection(t *testing.T) {
	now := time.Now()
	a, b := testWriter(), testWriter()
	a.clockUpdated = now
	b.clockUpdated = now
	b.identity.MeetingID = a.identity.MeetingID
	m := &Menu{live: observer{now: func() time.Time { return now }}, stop: func(writerIdentity) controlResult { panic("stale stop") }}
	push := func(sample briefStatus) MenuView {
		now = now.Add(time.Second)
		req, ok := m.live.poll()
		if !ok {
			t.Fatal("poll")
		}
		m.live.receive(req, sample)
		return m.Tick(false)
	}
	first := push(a.brief())
	next := push(b.brief())
	if first.Stop == 0 || next.Stop == 0 || next.Stop == first.Stop {
		t.Fatal(first, next)
	}
	m.live.pending, m.live.delivery = a.identity, "indeterminate"
	m.Stop(first.Stop)
	m.Tick(false) // closed menu
	m.list = func() menuHistory { return menuHistory{} }
	for _, expand := range []bool{true, false, false} {
		if v := m.Tick(expand); !strings.Contains(v.Notice, "Stop not sent") || !strings.Contains(v.Delivery, "indeterminate") {
			t.Fatal(v)
		}
	}
	if v := m.Tick(true); v.Notice != "" || !strings.Contains(v.Delivery, "indeterminate") || v.Stop != next.Stop {
		t.Fatal(v)
	}
	m.Reset()
	wake := push(b.brief())
	m.Stop(next.Stop)
	now = now.Add(staleAfter)
	m.Stop(wake.Stop)
	bad := b.brief()
	bad.Sample.Control = "PRIVATE"
	v := push(bad)
	if v.Stop != 0 || strings.Contains(fmt.Sprint(v), "PRIVATE") || !strings.Contains(v.Label, "unknown") {
		t.Fatal(v)
	}
}

func TestMenuHistory(t *testing.T) {
	p := testPaths(t)
	catalogFixture(t, p.home)
	putCatalog(t, p.home+"/meetings/bad.json", "PRIVATE")
	now := time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)
	prep := preparation{Version: 1, Intent: "prepared", CreatedAt: now, ID: otherID, Title: "Tomorrow", Date: "2026-03-10", Path: p.home + "/2026-03-10/" + otherID + ".md", Schedule: schedule{Date: "2026-03-10", Zone: "UTC"}, Request: catalogID + catalogID, Markdown: otherID + otherID}
	data, err := json.Marshal(prep)
	catalogOK(t, err)
	putCatalog(t, p.home+"/prepared/"+otherID+".json", string(data))
	before := catalogTree(t, p.home)
	h := menuMeetings(p.home, now)
	if len(h.Recent) != 1 || h.Recent[0].ID != catalogID || len(h.Upcoming) != 1 || h.Upcoming[0].ID != otherID || h.Status != "Partial history" || strings.Contains(fmt.Sprint(h), "PRIVATE") || before != catalogTree(t, p.home) {
		t.Fatal(h)
	}
	prep.Version, prep.Intent, prep.Attempt = 2, "reserved", catalogID
	data, err = json.Marshal(prep)
	catalogOK(t, err)
	putCatalog(t, p.home+"/prepared/"+otherID+".json", string(data))
	if h := menuMeetings(p.home, now); len(h.Upcoming) != 0 || len(h.Recent) != 2 {
		t.Fatal(h)
	}
}

func TestMenuUpcomingCivilOrder(t *testing.T) {
	p := testPaths(t)
	now := time.Date(2026, 3, 9, 0, 0, 0, 0, time.UTC)
	for i, clock := range []string{"18:00", "19:00", "20:00", ""} {
		date := "2026-03-09"
		if clock == "" {
			date = "2026-03-10"
		}
		s, err := normalizeSchedule(now, date, clock, "America/Los_Angeles", "")
		catalogOK(t, err)
		id := fmt.Sprintf("%032x", i+1)
		prep := preparation{Version: 1, Intent: "prepared", CreatedAt: now, ID: id, Title: "Meeting", Date: date, Path: p.home + "/" + date + "/" + id + ".md", Schedule: s, Request: catalogID + catalogID, Markdown: otherID + otherID}
		data, err := json.Marshal(prep)
		catalogOK(t, err)
		putCatalog(t, p.home+"/prepared/"+id+".json", string(data))
	}
	h := menuMeetings(p.home, now)
	if h.Status != "" || len(h.Upcoming) != 3 {
		t.Fatal(h)
	}
	for i, row := range h.Upcoming {
		if row.ID != fmt.Sprintf("%032x", i+1) {
			t.Fatal(h)
		}
	}
}

func TestMenuCrash(t *testing.T) {
	if os.Getenv("TRAILMIX_MENU_FIXTURE") == "child" {
		m, err := NewMenu(os.Getenv("TRAILMIX_HOME") + "/fake")
		catalogOK(t, err)
		awaitMenu(t, m, func(v MenuView) bool { return v.Stop != 0 })
		os.Exit(17) // no teardown
	}
	p := testPaths(t)
	t.Setenv("TRAILMIX_HOME", p.home)
	s := testWriter()
	s.clockUpdated = time.Now()
	controlPeer(t, p, s.handleControl)
	exe, err := os.Executable()
	catalogOK(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, "-test.run=^TestMenuCrash$")
	cmd.Dir = p.home
	cmd.Env = []string{"TRAILMIX_MENU_FIXTURE=child", "TRAILMIX_HOME=" + p.home, "HOME=" + p.home, "XDG_CONFIG_HOME=" + p.home + "/config", "PATH=" + p.home}
	if output, err := cmd.CombinedOutput(); err == nil || cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != 17 {
		t.Fatalf("child: %v %s", err, output)
	}
	fake := filepath.Join(p.home, "fake")
	catalogOK(t, os.WriteFile(fake, []byte("#!/bin/sh\n[ \"$#\" = 3 ] && [ \"$1\" = open ] && [ \"$2\" = --meeting ] && [ \"$3\" = "+catalogID+" ]\n"), 0700))
	m, err := newMenu(fake, []string{"HOME=" + p.home, "PATH=" + p.home, "XDG_CONFIG_HOME=" + p.home + "/config"})
	catalogOK(t, err)
	defer m.guard.Close()
	if _, err = NewMenu(fake); err == nil {
		t.Fatal("duplicate observer")
	}
	if m.Tick(false).Stop != 0 {
		t.Fatal("inherited control")
	}
	v := awaitMenu(t, m, func(v MenuView) bool { return v.Stop != 0 })
	if strings.Contains(fmt.Sprint(v), s.identity.Instance) {
		t.Fatal("leaked token")
	}
	select {
	case <-s.stop:
		t.Fatal("observer stopped writer")
	default:
	}
	if got := m.open(catalogID); got != "Notes opened" {
		t.Fatal(got)
	}
	catalogOK(t, os.Rename(p.home+"/menu.lock", p.home+"/moved"))
	if m.read().validLive() || m.open(catalogID) != openContextChanged {
		t.Fatal("lost binding")
	}
	t.Setenv("TRAILMIX_HOME", "relative")
	if _, err = NewMenu(fake); err == nil {
		t.Fatal("ambiguous home")
	}
}
