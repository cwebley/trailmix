package recorder

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPanelPreparedHint(t *testing.T) {
	home, q := preparationFixture(t)
	_, err := q.apply(home)
	catalogOK(t, err)
	p := paths{home: home, meetingID: q.id}
	a, err := p.startCandidate()
	catalogOK(t, err)
	later := q.now.AddDate(0, 0, 2)
	upcoming := browseMeetings(home, q.now, true).Upcoming
	past := browseMeetings(home, later, true).Recent
	if len(upcoming) != 1 || len(past) != 1 || !upcoming[0].Prepared || !past[0].Prepared || past[0].ID != q.id {
		t.Fatal(upcoming, past)
	}
	_, err = p.reservePrepared(a)
	catalogOK(t, err)
	reserved := browseMeetings(home, later, true).Recent
	if len(reserved) != 1 || reserved[0].Prepared || reserved[0].ID != q.id || reserved[0].Revision == past[0].Revision {
		t.Fatal(reserved)
	}
}

func TestPanelRexRecordPreservesView(t *testing.T) {
	p, f, s := routedFixture(t)
	controlPeer(t, p, s.handleControl)
	// Even a capable client and an apparently stable helper foreground
	// cannot substitute for the app before activation and after dismissal.
	sel := p.workspaceAdapter.selection
	sel.invocation = rexForeground{Local: true, OtherInstance: "helper"}
	sel.foreground = func(context.Context) func() rexForeground {
		return func() rexForeground { return sel.invocation }
	}
	plan, err := planWorkspace(p)
	catalogOK(t, err)
	catalogOK(t, plan.navigatePrepared(p, *s.status.Note, &s.identity, startConsent{backend: "deepgram", revision: "fixture"}))
	if f.launches != 1 || f.selections != 0 || f.record(t).State != "verified" {
		t.Fatal("picker did not prepare in the background")
	}
	catalogOK(t, workspace(p, "open"))
	if f.launches != 1 || f.selections != 1 {
		t.Fatal("explicit Open did not reuse and target the same editor")
	}
}

func TestPanelStopDuringNavigation(t *testing.T) {
	for _, kind := range []string{"record", "open"} {
		t.Run(kind, func(t *testing.T) {
			p, f, s := routedFixture(t)
			s.clockUpdated = time.Now()
			closePeer := controlPeer(t, p, s.handleControl)
			panel := actionFixture()
			candidate := association{prep: &preparation{ID: f.ID, Intent: "prepared"}}
			row := menuRow{ID: f.ID, Revision: candidate.panelRevision(false), Prepared: true}
			history := menuHistory{Recent: []menuRow{row}}
			panel.history = history
			panel.list = func() menuHistory { return history }
			panel.candidate = func(string) (association, error) { return candidate, nil }
			entered, release := make(chan struct{}), make(chan struct{})
			p.workspaceAdapter.inspect = func(r rexRecord) (rexEvidence, error) {
				close(entered)
				<-release
				return f.inspect(r)
			}
			done := make(chan error, 1)
			panel.open = func(id string) string {
				if id != f.ID {
					t.Error("wrong Open target")
				}
				done <- workspace(p, "open")
				return openFailed
			}
			panel.run = func(args []string, _ string) ([]byte, error) {
				if !slices.Equal(args, []string{"_panel-start", "deepgram", row.Revision, "start", "--meeting", f.ID}) {
					t.Error("wrong Record target", args)
					return nil, stateChanged
				}
				plan, err := planWorkspace(p)
				if err == nil {
					err = plan.navigatePrepared(p, *s.status.Note, &s.identity, startConsent{backend: args[1], revision: args[2]})
				}
				done <- err
				return nil, stateChanged
			}
			panel.stop = func(id writerIdentity) controlResult { return exchangeControl(p.socket, &id, controlTimeout) }
			if kind == "record" {
				v := reviewAction(t, panel, PanelAction{Kind: kind, ID: row.ID, Revision: row.Revision})
				panel.Action(PanelAction{Kind: "confirm", Ticket: v.Ticket})
			} else {
				panel.Open(row.ID, row.Revision)
			}
			select {
			case <-entered:
			case err := <-done:
				t.Fatal(err)
			case <-time.After(3 * time.Second):
				t.Fatal("navigation did not start")
			}
			// Hide and raise again with navigation still blocked. The old
			// confirmation must not be usable for the next writer.
			panel.Reset()
			observe := func(writer *session) PanelView {
				panel.mu.Lock()
				defer panel.mu.Unlock()
				req, ok := panel.live.poll()
				if !ok {
					t.Fatal("no poll")
				}
				panel.live.receive(req, writer.brief())
				_, click := panel.live.view()
				var v PanelView
				panel.actionView(&v, click)
				return v
			}
			v := observe(s)
			if v.Stop == 0 || v.Busy != (kind == "record") {
				t.Fatal(v)
			}
			stop := PanelAction{Kind: "stop", Ticket: v.Stop}
			panel.Action(stop)
			actionWait(t, panel, func(v PanelView) bool { return strings.Contains(v.Delivery, "accepted") })
			closePeer()
			next := testWriter()
			next.status = s.status
			next.identity.MeetingID = f.ID
			next.clockUpdated = time.Now()
			controlPeer(t, p, next.handleControl)
			panel.Reset()
			if fresh := observe(next); fresh.Stop == 0 || fresh.Stop == v.Stop {
				t.Fatal(fresh)
			}
			panel.Action(stop)
			close(release)
			select {
			case err := <-done:
				if !errors.Is(err, stateChanged) || f.launches != 0 || f.selections != 0 || next.stopping() {
					t.Fatal(err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("stalled navigation")
			}
		})
	}
}
