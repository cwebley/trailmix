package recorder

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/cwebley/trailmix/internal/settings"
)

type PanelAction struct {
	Kind, ID, Revision                         string
	Title, Date, Clock, Zone, Duration, Agenda string
	Ticket                                     uint64
}

type proposal struct {
	input           PanelAction
	prompt, backend string
}

type panelActions struct {
	enabled        bool
	config         func() (settings.Settings, error)
	candidate      func(string) (association, error)
	run            func([]string, string) ([]byte, error)
	stop           func(writerIdentity) controlResult
	selected       stopSelection
	serial, ticket uint64
	review         *proposal
	busy           bool
	result         string
	pending        *PanelAction
}

func (b launcherBinding) actions() panelActions {
	return panelActions{
		enabled: os.Getenv("TRAILMIX_DISABLE_LAUNCHER_ACTIONS") == "",
		config:  settings.Read,
		candidate: func(id string) (association, error) {
			if !b.bound() {
				return association{}, stateChanged
			}
			p := b.p
			p.meetingID = id
			return p.startCandidate()
		},
		run: func(args []string, stdin string) ([]byte, error) {
			if !b.bound() {
				return nil, stateChanged
			}
			// Bound the foreground CLI, not its detached writer. Never send Stop on timeout.
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, b.cli, args...)
			cmd.WaitDelay = time.Second
			cmd.Dir = filepath.Dir(b.cli)
			cmd.Env = append(os.Environ(), "TRAILMIX_HOME="+b.p.home)
			cmd.Stdin = strings.NewReader(stdin)
			return cmd.Output()
		},
		stop: func(id writerIdentity) controlResult {
			if !b.bound() {
				return controlResult{}
			}
			st, err := os.Lstat(b.p.socket)
			if err != nil || st.Mode()&os.ModeSocket == 0 {
				return controlResult{}
			}
			return exchangeControl(b.p.socket, &id, controlTimeout)
		},
	}
}

func (p *Panel) HasPending() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.pending != nil
}

func (p *Panel) cancelReview() {
	if p.review != nil && p.review.prompt == "" {
		p.result = ""
	}
	p.review = nil
}

func (p *Panel) actionView(v *PanelView, click stopSelection) {
	if !p.enabled {
		return
	}
	v.Actions = true
	v.Busy = p.busy || p.review != nil && p.review.prompt == ""
	if click != p.selected {
		p.serial++
		p.selected = click
	}
	if click.valid() {
		v.Stop = p.serial
	}
	if p.live.delivery != "" {
		v.Delivery = "Stop: " + p.live.delivery + ". Save not confirmed."
	}
	if r := p.review; r != nil {
		if r.input.Kind == "record" && !p.history.hasRow(r.input) {
			p.cancelReview()
			p.result = "Meeting changed. Inspect again."
		} else {
			v.Prompt = r.prompt
			if r.prompt != "" {
				v.Ticket = p.ticket
			}
		}
	}
	v.Result = p.result
	if p.pending != nil {
		v.Pending = !p.busy
		v.Result += "\nPrepare request " + p.pending.ID + ". Keep this ID and the original inputs."
	}
}

func (h menuHistory) hasRow(a PanelAction) bool {
	match := func(r menuRow) bool { return a.ID == r.ID && a.Revision != "" && a.Revision == r.Revision }
	return slices.ContainsFunc(h.Recent, match) || slices.ContainsFunc(h.Upcoming, match)
}

// Only a ticket already rendered by AppKit can authorize a write. Stop uses
// its own selection and never queues behind settings, launch or navigation.
func (p *Panel) Action(a PanelAction) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !p.enabled {
		return
	}
	switch a.Kind {
	case "cancel":
		p.cancelReview()
		return
	case "stop":
		p.cancelReview()
		click := p.selected
		if a.Ticket == 0 || a.Ticket != p.serial {
			p.result = "Stop not sent. Check the current writer."
			return
		}
		id, ok := p.live.beginStop(click)
		if !ok {
			p.result = "Stop not sent. Check the current writer."
			return
		}
		p.selected = stopSelection{}
		go func() {
			res := p.stop(id)
			p.mu.Lock()
			defer p.mu.Unlock()
			p.live.stopResult(click, res)
		}()
		return
	}
	if p.busy {
		return
	}
	if a.Kind == "confirm" {
		if p.review == nil || p.review.prompt == "" || a.Ticket != p.ticket {
			return
		}
		r := *p.review
		p.cancelReview()
		if r.input.Kind == "prepare" {
			p.pending = &r.input
		}
		p.busy = true
		p.result = "Waiting for CLI. Check status before any other start."
		go func() {
			result, prepared := p.submit(r)
			p.mu.Lock()
			defer p.mu.Unlock()
			if prepared {
				p.pending = nil
			}
			p.busy = false
			p.result = result
			p.refreshed = time.Time{}
		}()
		return
	}
	if p.review != nil {
		return
	}
	switch a.Kind {
	case "record":
		if !p.history.hasRow(a) {
			p.result = "Selection changed. Inspect again."
			return
		}
	case "quick":
	case "retry":
		if p.pending == nil {
			return
		}
		a = *p.pending
	case "prepare":
		if p.pending != nil {
			p.result = "Recover the pending preparation first."
			return
		}
		a.ID = meeting.NewID()
	default:
		return
	}
	p.ticket++
	r := &proposal{input: a}
	p.review = r
	p.result = "Checking request…"
	go func() {
		prompt, backend, problem := p.preview(a)
		p.mu.Lock()
		defer p.mu.Unlock()
		if p.review != r {
			return
		}
		p.result = problem
		if problem != "" {
			p.cancelReview()
			return
		}
		if p.pending != nil && a.Kind == "prepare" {
			prompt = "Retry the same request with the original title and agenda.\n" + prompt
		}
		r.prompt, r.backend = prompt, backend
	}()
}

const conflictNotice = "recording_conflict. Leave the current writer running."

func (p *Panel) preview(a PanelAction) (string, string, string) {
	if a.Kind == "prepare" {
		if !validTitle(a.Title) || strings.HasPrefix(a.Title, "--") || len(a.Agenda) > 1<<20 || strings.Contains(a.Agenda, "<!-- trailmix:") || strings.ContainsRune(a.Agenda, 0) {
			return "", "", "Check the title and agenda."
		}
		s, err := normalizeSchedule(p.live.now(), a.Date, a.Clock, a.Zone, a.Duration)
		if err != nil || s.Date != a.Date || s.End == "" || len(a.Duration) > 16 || len(a.Zone) > 48 {
			return "", "", "Use YYYY-MM-DD, an unambiguous HH:MM, a named zone and a duration like 45m."
		}
		return fmt.Sprintf("Prepare a local note only. No automatic recording.\n%s %s  %s  for %s\nRequest %s", s.Date, a.Clock, a.Zone, a.Duration, a.ID), "", ""
	}
	if p.read().validLive() {
		return "", "", conflictNotice
	}
	cfg, err := p.config()
	if err != nil || cfg.Transcription.Validate() != nil {
		return "", "", "Cannot resolve transcription settings. Check trailmix config show."
	}
	label := "Quick recording. Create a new note without opening it."
	if a.Kind == "record" {
		c, err := p.candidate(a.ID)
		if errors.Is(err, errReserved) {
			return "", "", "Already reserved. Check status and meetings show " + a.ID
		}
		if err != nil || !matchesSelection(c, a.Revision, p.live.now()) {
			return "", "", "Not eligible. Check the preparation, schedule and note."
		}
		label = "Record this meeting: " + a.ID + "\n" + c.prep.Schedule.String()
		label += "\ntmux may open and focus notes. Rex may create a background tab. Select it manually."
	}
	backend := cfg.Transcription.Backend
	return label + "\nWrite locally. Capture microphone and system audio and send both to " + backend + ".\nAutomatic recap may send notes and transcripts to the configured assistant. Both may charge.", backend, ""
}

func (p *Panel) submit(r proposal) (string, bool) {
	a := r.input
	if a.Kind == "prepare" {
		args := []string{"new", a.Title, "--date", a.Date, "--time", a.Clock, "--timezone", a.Zone, "--duration", a.Duration, "--request-id", a.ID, "--agenda-stdin", "--json"}
		out, err := p.run(args, a.Agenda)
		var reply struct{ ID string }
		if err != nil || json.Unmarshal(out, &reply) != nil || reply.ID != a.ID {
			return "Preparation not confirmed. Preserve the note and prepared directory.", false
		}
		return "Prepared " + a.ID, true
	}
	if p.read().validLive() {
		return conflictNotice, false
	}
	cfg, err := p.config()
	if err != nil || cfg.Transcription.Validate() != nil || cfg.Transcription.Backend != r.backend {
		return "Transcription settings changed. Review again.", false
	}
	args := []string{"_panel-start", r.backend, "", "quick"}
	if a.Kind == "record" {
		c, err := p.candidate(a.ID)
		if err != nil || !matchesSelection(c, a.Revision, p.live.now()) {
			return "Selection changed. Check meetings show " + a.ID, false
		}
		args = []string{"_panel-start", r.backend, a.Revision, "start", "--meeting", a.ID}
	}
	out, err := p.run(args, "")
	var receipt writerIdentity
	got := json.NewDecoder(bytes.NewReader(out)).Decode(&receipt) == nil && receipt.valid() && (a.Kind == "quick" || receipt.MeetingID == a.ID)
	b := p.read()
	if b.validLive() && (!got || b.writerIdentity != receipt) {
		return conflictNotice + " Check status and meetings list.", false
	}
	if got && b.validLive() && b.Phase == "recording" {
		if err != nil {
			return "Last start confirmed. CLI or navigation failed. Check status before Open: " + receipt.MeetingID, false
		}
		return "Last start confirmed: " + receipt.MeetingID, false
	}
	id := a.ID
	if got {
		id = receipt.MeetingID
	}
	if id == "" {
		return "Start unconfirmed. Check status and meetings list before another start.", false
	}
	return "Start unconfirmed. Check status and meetings show " + id + ". Keep any reservation.", false
}
