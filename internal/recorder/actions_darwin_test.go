package recorder

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/settings"
)

func actionFixture() *Panel {
	return &Panel{live: observer{now: time.Now}, read: func() briefStatus { return observation("idle", "guard_free") }, panelActions: panelActions{enabled: true, config: func() (settings.Settings, error) {
		return settings.Settings{Transcription: settings.Transcription{Backend: "deepgram"}}, nil
	}}}
}

func actionWait(t *testing.T, p *Panel, ready func(PanelView) bool) PanelView {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); ; time.Sleep(time.Millisecond) {
		p.mu.Lock()
		var v PanelView
		_, click := p.live.view()
		p.actionView(&v, click)
		p.mu.Unlock()
		if ready(v) {
			return v
		}
		if time.Now().After(deadline) {
			t.Fatal(v)
		}
	}
}

func reviewAction(t *testing.T, p *Panel, a PanelAction) PanelView {
	t.Helper()
	p.Action(a)
	return actionWait(t, p, func(v PanelView) bool { return v.Ticket != 0 })
}

func TestPanelPrepare(t *testing.T) {
	p := actionFixture()
	a := PanelAction{Kind: "prepare", Title: `Planning; $(touch x) ' "`, Date: "2026-11-01", Clock: "01:30", Zone: "America/New_York", Duration: "45m", Agenda: "--request-id\nPRIVATE"}
	if _, _, problem := p.preview(a); problem == "" {
		t.Fatal("accepted fold")
	}
	a.Clock = "10:00"
	v := reviewAction(t, p, a)
	for _, part := range []string{a.Date, a.Zone, a.Clock, a.Duration} {
		if !strings.Contains(v.Prompt, part) {
			t.Fatal(v)
		}
	}
	p.Reset()
	p.Action(PanelAction{Kind: "confirm", Ticket: v.Ticket})
	v = reviewAction(t, p, a)
	calls := make(chan []string, 2)
	release := make(chan struct{})
	p.run = func(args []string, in string) ([]byte, error) {
		calls <- append(args, in)
		<-release
		return nil, errors.New("PRIVATE")
	}
	confirm := PanelAction{Kind: "confirm", Ticket: v.Ticket}
	p.Action(confirm)
	p.Action(confirm)
	var args []string
	select {
	case args = <-calls:
	case <-time.After(time.Second):
		t.Fatal("no new")
	}
	close(release)
	id := args[11]
	if !validPreparedID(id) || !strings.Contains(v.Prompt, id) || !slices.Equal(args, []string{"new", a.Title, "--date", a.Date, "--time", a.Clock, "--timezone", a.Zone, "--duration", a.Duration, "--request-id", id, "--agenda-stdin", "--json", a.Agenda}) {
		t.Fatal(args)
	}
	p.Reset()
	v = actionWait(t, p, func(v PanelView) bool { return strings.Contains(v.Result, "not confirmed") })
	if !strings.Contains(v.Result, id) || strings.Contains(fmt.Sprint(v), "PRIVATE") || len(calls) != 0 {
		t.Fatal(v)
	}
	p.Action(a)
	if p.review != nil {
		t.Fatal("replaced pending request")
	}
	v = reviewAction(t, p, PanelAction{Kind: "retry"})
	p.Action(PanelAction{Kind: "confirm", Ticket: v.Ticket})
	select {
	case again := <-calls:
		if !slices.Equal(args, again) {
			t.Fatal(again)
		}
	case <-time.After(time.Second):
		t.Fatal("no retry")
	}
}

func TestPanelPreparedRaces(t *testing.T) {
	home, q := preparationFixture(t)
	note, err := q.apply(home)
	catalogOK(t, err)
	state := paths{home: home, meetingID: q.id}
	now := q.now
	p := actionFixture()
	p.live.now = func() time.Time { return now }
	p.candidate = func(id string) (association, error) {
		if id != q.id {
			return association{}, stateChanged
		}
		return state.startCandidate()
	}
	p.history = browseMeetings(home, now, true)
	row := p.history.Upcoming[0]
	a := PanelAction{Kind: "record", ID: row.ID, Revision: row.Revision}
	original := p.config
	p.config = func() (settings.Settings, error) {
		cfg, err := original()
		cfg.Workspace = &settings.Workspace{Version: 1, Backend: "rex"}
		return cfg, err
	}
	prompt, backend, problem := p.preview(a)
	if problem != "" || !strings.Contains(prompt, "tmux may open and focus notes") || !strings.Contains(prompt, "Rex may create a background tab. Select it manually.") {
		t.Fatal(prompt, problem)
	}
	// The workspace can change between review and dispatch.
	p.config = original
	if other, _, problem := p.preview(a); problem != "" || other != prompt {
		t.Fatal(other, problem)
	}
	dispatched := false
	p.run = func([]string, string) ([]byte, error) {
		dispatched = true
		return nil, nil
	}
	p.submit(proposal{a, prompt, backend})
	if !dispatched {
		t.Fatal("expected confirmation under the same conditional prompt")
	}
	p.run = nil
	for _, part := range []string{"microphone", "system", "deepgram", "recap", "charge", q.id, q.schedule.Date} {
		if problem != "" || !strings.Contains(prompt, part) {
			t.Fatal(prompt, problem)
		}
	}
	r := proposal{a, prompt, backend}
	now = now.AddDate(0, 0, 2)
	if s, _ := p.submit(r); !strings.Contains(s, "changed") {
		t.Fatal(s)
	}
	now = q.now
	q.reschedule = true
	q.schedule.Date = "2099-01-03"
	_, err = q.apply(home)
	catalogOK(t, err)
	if s, _ := p.submit(r); !strings.Contains(s, "changed") {
		t.Fatal(s)
	}
	current, err := state.startCandidate()
	catalogOK(t, err)
	if _, err = state.reserveSelection(current, a.Revision); !errors.Is(err, stateChanged) {
		t.Fatal(err)
	}
	r.input.Revision = current.panelRevision(true)
	writer := testWriter()
	writer.identity.MeetingID = q.id
	writer.clockUpdated = time.Now()
	p.run = func(args []string, in string) ([]byte, error) {
		if !slices.Equal(args, []string{"_panel-start", "deepgram", r.input.Revision, "start", "--meeting", q.id}) || in != "" {
			t.Fatal(args)
		}
		p.read = writer.brief
		out, _ := json.Marshal(writer.identity)
		return out, errors.New("PRIVATE")
	}
	if s, _ := p.submit(r); !strings.Contains(s, "navigation failed") || !strings.Contains(s, q.id) || strings.Contains(s, "PRIVATE") {
		t.Fatal(s)
	}
	p.run = nil
	p.read = func() briefStatus { return observation("idle", "guard_free") }
	catalogOK(t, os.Remove(note.Path))
	if s, _ := p.submit(r); !strings.Contains(s, "changed") {
		t.Fatal(s)
	}
}

func TestPanelQuickAndStop(t *testing.T) {
	p := actionFixture()
	a := PanelAction{Kind: "quick"}
	p.config = func() (settings.Settings, error) { return settings.Settings{}, errors.New("PRIVATE") }
	if prompt, _, s := p.preview(a); prompt != "" || !strings.Contains(s, "settings") || strings.Contains(s, "PRIVATE") {
		t.Fatal(prompt, s)
	}
	p = actionFixture()
	v := reviewAction(t, p, a)
	writer := testWriter()
	writer.clockUpdated = time.Now()
	active := writer.brief()
	p.read = func() briefStatus { return active }
	if _, _, s := p.preview(a); s != conflictNotice {
		t.Fatal(s)
	}
	p.Action(PanelAction{Kind: "confirm", Ticket: v.Ticket})
	actionWait(t, p, func(v PanelView) bool { return v.Result == conflictNotice })
	p = actionFixture()
	release := make(chan struct{})
	calls := make(chan []string, 2)
	p.run = func(args []string, in string) ([]byte, error) {
		calls <- args
		<-release
		out, _ := json.Marshal(writer.identity)
		return out, errors.New("PRIVATE")
	}
	stopped := make(chan writerIdentity, 2)
	p.stop = func(id writerIdentity) controlResult {
		stopped <- id
		return controlResult{Result: "accepted", writerIdentity: id}
	}
	v = reviewAction(t, p, a)
	confirm := PanelAction{Kind: "confirm", Ticket: v.Ticket}
	p.Action(confirm)
	p.Action(confirm)
	p.Action(a)
	select {
	case args := <-calls:
		if !slices.Equal(args, []string{"_panel-start", "deepgram", "", "quick"}) {
			t.Fatal(args)
		}
	case <-time.After(time.Second):
		t.Fatal("no quick")
	}
	push := func(b briefStatus) uint64 {
		p.mu.Lock()
		defer p.mu.Unlock()
		p.live.reset()
		req, _ := p.live.poll()
		p.live.receive(req, b)
		_, click := p.live.view()
		var v PanelView
		p.actionView(&v, click)
		return v.Stop
	}
	stale := push(active)
	other := testWriter()
	other.clockUpdated = time.Now()
	other.identity.MeetingID = writer.identity.MeetingID
	fresh := push(other.brief())
	if stale == 0 || fresh == 0 || fresh == stale {
		t.Fatal(stale, fresh)
	}
	p.Action(PanelAction{Kind: "stop", Ticket: stale})
	p.Action(PanelAction{Kind: "stop", Ticket: fresh})
	p.Action(PanelAction{Kind: "stop", Ticket: fresh})
	select {
	case got := <-stopped:
		if got != other.identity {
			t.Fatal(got)
		}
	case <-time.After(time.Second):
		t.Fatal("blocked stop")
	}
	actionWait(t, p, func(v PanelView) bool { return strings.Contains(v.Delivery, "accepted") })
	close(release)
	v = actionWait(t, p, func(v PanelView) bool { return strings.Contains(v.Result, "unconfirmed") })
	if !strings.Contains(v.Result, writer.identity.MeetingID) || len(stopped) != 0 || len(calls) != 0 {
		t.Fatal(v)
	}
}

func TestPanelCLIConflict(t *testing.T) {
	p, run := startFixture(t)
	_, q := preparationFixture(t)
	_, err := q.apply(p.home)
	catalogOK(t, err)
	p.meetingID = q.id
	c, err := p.startCandidate()
	catalogOK(t, err)
	rev := c.panelRevision(false)
	start := func(backend, revision string) (string, error) {
		return run("_panel-start", backend, revision, "start", "--meeting", q.id)
	}
	reject := func(backend, revision, reason string) {
		t.Helper()
		out, err := start(backend, revision)
		if err == nil || !strings.Contains(out, reason) || strings.Contains(out, "meeting_id") {
			t.Fatal(out, err)
		}
		a, err := p.startCandidate()
		if err != nil || a.digest != c.digest {
			t.Fatal("consumed preparation", err)
		}
	}
	if out, err := run("record"); err != nil {
		t.Fatal(out, err)
	}
	// The CLI handoff precedes the helper's started event. Even the live
	// recording state precedes saveStatus writing session.json and then
	// last.json. Wait for both writes before hashing the fixture tree.
	active := awaitStatus(t, p, func(live status) bool {
		if live.State != "recording" {
			return false
		}
		data, err := os.ReadFile(p.home + "/last.json")
		var saved status
		return err == nil && json.Unmarshal(data, &saved) == nil && saved.State == "recording" && saved.MeetingID == live.MeetingID
	})
	before := exchangeControl(p.socket, nil, time.Second).writerIdentity
	if !before.valid() || before.MeetingID != active.MeetingID {
		t.Fatal("could not verify the original writer", before)
	}
	tree := catalogTree(t, p.home)
	reject("openai", rev, "recording_conflict")
	if out, err := run("_panel-start", "openai", "", "quick"); err == nil || !strings.Contains(out, "recording_conflict") {
		t.Fatal(out, err)
	}
	if after := exchangeControl(p.socket, nil, time.Second).writerIdentity; after != before {
		t.Fatal("changed or unavailable note-free writer", after)
	}
	if tree != catalogTree(t, p.home) {
		t.Fatal("conflicting start changed the fixture tree")
	}
	if out, err := run("stop"); err != nil {
		t.Fatal(out, err)
	}
	catalogOK(t, os.Remove(p.home+"/recording"))
	reject("deepgram", rev, "state_changed")
	reject("openai", c.panelRevision(true), "state_changed")
	putCatalog(t, p.home+"/release", "")
	out, err := start("openai", rev)
	var id writerIdentity
	if err == nil || !strings.Contains(out, "navigation failed") || json.NewDecoder(strings.NewReader(out)).Decode(&id) != nil || !id.valid() || id.MeetingID != q.id || id != exchangeControl(p.socket, nil, time.Second).writerIdentity {
		t.Fatal(out, err)
	}
	if _, err = p.startCandidate(); !errors.Is(err, errReserved) {
		t.Fatal(err)
	}
	if _, err = run("stop"); err != nil {
		t.Fatal(err)
	}
	if out, err := run("_panel-start", "deepgram", "", "quick"); err == nil {
		t.Fatal(out)
	}
	if _, err := os.Stat(p.home + "/Documents/TrailMix"); !os.IsNotExist(err) {
		t.Fatal("backend changed but wrote note")
	}
	catalogOK(t, os.Remove(p.home+"/bin/capture"))
	if out, err := run("_panel-start", "openai", "", "quick"); err == nil || strings.Contains(out, "meeting_id") {
		t.Fatal(out, err)
	}
	panel := actionFixture()
	panel.run = func([]string, string) ([]byte, error) { return nil, stateChanged }
	if s, _ := panel.submit(proposal{input: PanelAction{Kind: "quick"}, backend: "deepgram"}); !strings.Contains(s, "meetings list") || strings.Contains(s, "meetings show") {
		t.Fatal(s)
	}
}
