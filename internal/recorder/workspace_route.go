package recorder

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/cwebley/trailmix/internal/navigation"
	"github.com/cwebley/trailmix/internal/settings"
)

// A tmux lookup returns a pinned reuse action
// or positive clearance, never permission to create a replacement in tmux.
type rexAdapter struct {
	preferred bool
	endpoint  string
	rexOpen
	tmuxOwner func(navigation.Target) (reuse func() error, err error)
}

type workspacePlan struct {
	cfg          settings.Settings
	tmux         *navigation.Navigator
	rexPreferred bool
	repeated     bool
	pickerRecord bool
}

func planWorkspace(p paths) (workspacePlan, error) {
	cfg, err := settings.Read()
	plan := workspacePlan{cfg: cfg, rexPreferred: cfg.WorkspaceBackend() == "rex" || p.workspaceAdapter != nil && p.workspaceAdapter.preferred}
	if err == nil && p.tab != tabDefault && !plan.rexPreferred {
		err = errors.New("start with --open or --no-open requires Rex")
	}
	return plan, err
}

func binding(home string, n meetingNote) rexBinding {
	return rexBinding{Home: home, ID: n.ID, Day: n.Date, Path: n.Path}
}

func routeRecord(guard *os.File, b rexBinding) (rexRecord, error) {
	d := catalogDir{guard}
	if _, problem := d.regular(b.file()); problem == "missing" {
		return rexRecord{}, nil
	}
	s := rexStore{d, b}
	r, err := s.read()
	if err != nil {
		return r, fmt.Errorf("%w; check the original Rex ownership record before opening another editor", err)
	}
	return r, nil
}

func (r rexRecord) outstanding() bool { return r.State != "" && r.State != "closed" }

// Keep the existing early tmux check for a new capture. A reserved Rex
// editor takes priority even if the preference has since changed. Its
// availability is checked after capture, not during recorder startup.
func workspacePreflight(p paths, prepared *preparation) (workspacePlan, error) {
	plan, err := planWorkspace(p)
	if err != nil {
		return plan, err
	}
	needsTmux := !plan.rexPreferred
	if needsTmux && prepared != nil {
		d, problem := openCatalogDir(p.home)
		if problem != "" {
			return plan, stateChanged
		}
		b := rexBinding{Home: p.home, ID: prepared.ID, Path: prepared.Path, Day: prepared.Date}
		r, readErr := routeRecord(d.File, b)
		d.Close()
		needsTmux = readErr == nil && !r.outstanding()
	}
	if needsTmux {
		plan.tmux, err = navigation.Preflight(p.home, plan.cfg.Terminal)
		if err != nil {
			return plan, err
		}
	}
	return plan, capturePreflight(p, plan.cfg)
}

func restoreOwner(p paths, guard *os.File, n meetingNote) (_ navigation.RestoreTarget, err error) {
	defer func() {
		if errors.Is(err, errRexUncertain) || errors.Is(err, errRexRecord) {
			err = fmt.Errorf("%w; restore access to the original Rex server and verify the existing editor before retrying trailmix recap apply %s. Save and close the editor before switching. Leave uncertain launches blocked", err, n.ID)
		}
	}()
	var zero navigation.RestoreTarget
	b := binding(p.home, n)
	r, err := routeRecord(guard, b)
	if err != nil {
		return zero, err
	}
	if !r.outstanding() {
		if n.Session != "trailmix-"+n.Date {
			return zero, errors.New("invalid_association")
		}
		return navigation.SelectRestore(p.home, n.Target)
	}
	a := p.workspaceAdapter
	if r.State != "verified" {
		return zero, errRexUncertain
	}
	if a == nil {
		cfg, err := settings.Read()
		if err != nil {
			return zero, err
		}
		x, err := installedRex(cfg.RexSocket(), r.Endpoint)
		if err != nil {
			return zero, errRexUncertain
		}
		a = x.adapter(nil)
	}
	if a.endpoint != r.Endpoint {
		return zero, errRexUncertain
	}
	target, err := navigation.SelectManagedRestore(p.home, n.Target, r.RPC, r.Owner.Editor.PID)
	if err != nil {
		return zero, err
	}
	e, err := a.inspect(r)
	if err != nil || !e.matches(r) {
		return zero, errRexUncertain
	}
	if now, err := routeRecord(guard, b); err != nil || now != r {
		return zero, errRexRecord
	}
	return target, nil
}

func writerCurrent(p paths, n meetingNote, id writerIdentity, recordingOnly bool) bool {
	if id.MeetingID != n.ID || n.ID == "" {
		return false
	}
	s, err := request(p.socket, "status")
	if err != nil || !s.Live || s.MeetingID != n.ID || s.Note == nil || s.Note.ID != n.ID || s.Note.Path != n.Path || s.Directory != n.Directory {
		return false
	}
	if s.State != "recording" && (recordingOnly || s.State != "starting") {
		return false
	}
	probe := exchangeControl(p.socket, nil, controlTimeout)
	if id.Instance == "" {
		// Status can gate a legacy reopen, but cannot prove continuity.
		return !recordingOnly && probe.Result == "unsupported_recorder"
	}
	return id.valid() && probe.writerIdentity == id
}

// Read the note first. A status exchange alone cannot bind Stop state to
// the writer instance, so finish Rex checks with one live observer frame.
func rexCurrent(p paths, live *writerIdentity, validate func() bool) func() bool {
	return func() bool {
		if !validate() {
			return false
		}
		return rexWriter(p, live)
	}
}

func rexWriter(p paths, live *writerIdentity) bool {
	if live == nil {
		return true
	}
	b := readBrief(p, controlTimeout)
	return b.writerIdentity == *live && (b.Phase == "recording" || b.Phase == "starting" || b.Phase == "stale")
}

func rexChanged(sent *rexOwner) error {
	if sent != nil {
		return &rexSelectionError{*sent, stateChanged}
	}
	return stateChanged
}

func (plan workspacePlan) navigatePrepared(p paths, n meetingNote, live *writerIdentity, consent startConsent) error {
	// The panel envelope carries no verified pre-activation app or
	// post-dismissal observation. Never substitute the CLI's foreground.
	plan.pickerRecord = consent.backend != ""
	return plan.navigate(p, n, false, false, live)
}

// The guard covers owner discovery through dispatch and selection. Stop
// never takes it. Historical callers also hold the exact artifact lock.
func (plan workspacePlan) navigate(p paths, n meetingNote, explicit, historical bool, live *writerIdentity) error {
	if plan.repeated && plan.rexPreferred {
		if live == nil || !writerCurrent(p, n, *live, false) {
			return stateChanged
		}
		return nil
	}
	guard, err := navigationLock(p, live != nil && p.reservation == "")
	if err != nil {
		return err
	}
	defer guard.Close()
	held, err := guard.Stat()
	if err != nil {
		return err
	}
	current := func() bool {
		info, err := os.Stat(p.home)
		if err != nil || !os.SameFile(held, info) {
			return false
		}
		if live != nil && !writerCurrent(p, n, *live, false) {
			return false
		}
		if historical {
			now, _, err := exactSavedNote(p.home, n.ID, false)
			return err == nil && now == n
		}
		now, err := readMeeting(p, n.ID)
		return err == nil && now.Path == n.Path && validateNote(n) == nil
	}
	if !current() {
		return stateChanged
	}
	b := binding(p.home, n)
	r, err := routeRecord(guard, b)
	if err != nil {
		return err
	}
	adapter := p.workspaceAdapter
	if r.outstanding() || plan.rexPreferred {
		// Only the start that launched this writer may prepare a Rex tab.
		if plan.repeated {
			return nil
		}
		if live != nil && !live.valid() {
			return errors.New("cannot verify writer instance for Rex; check trailmix status")
		}

		current = rexCurrent(p, live, current)
		if !r.outstanding() {
			lookup := func(note navigation.Target) (func() error, error) {
				return navigation.TmuxOwner(p.home, note, func() bool {
					now, err := routeRecord(guard, b)
					return err == nil && now == r && current()
				})
			}
			if adapter != nil {
				lookup = adapter.tmuxOwner
			}
			reuse, err := lookup(n.Target)
			if err != nil {
				return fmt.Errorf("cannot verify tmux editor; save and close it before switching: %w", err)
			}
			if !current() {
				return stateChanged
			}
			if reuse != nil {
				if p.tab != tabDefault {
					return errors.New("existing tmux editor owns the note; Rex navigation skipped")
				}
				if explicit {
					err = reuse()
				}
				if err == nil && !current() {
					return stateChanged
				}
				return err
			}
		}
		if adapter == nil {
			expected := ""
			if r.outstanding() {
				expected = r.Endpoint
			}
			x, resolveErr := installedRex(plan.cfg.RexSocket(), expected)
			if !current() {
				return stateChanged
			}
			if resolveErr != nil {
				if r.outstanding() {
					return fmt.Errorf("cannot verify original Rex editor; check the original socket and tools: %w", resolveErr)
				}
				return resolveErr
			}
			adapter = x.adapter(nil)
		}
		if r.outstanding() && adapter.endpoint != r.Endpoint {
			return errors.New("cannot verify original Rex editor; restore access to the original server, save and close the editor before switching")
		}
		if explicit && adapter.showNote == nil {
			return errors.New("cannot restore the note in Rex")
		}
		if adapter.endpoint == "" {
			return errors.New("Rex unavailable; check the local server and tools")
		}
		b.Endpoint = adapter.endpoint
		op := adapter.rexOpen
		if p.tab == tabPreserve || plan.pickerRecord {
			op.selection = nil
		}
		op.writer = func() bool { return rexWriter(p, live) }
		var notice string
		var sent *rexOwner
		op.ready = func(r rexRecord, requested bool) {
			action := "tab selection unavailable"
			if p.tab == tabPreserve {
				action = "tab selection skipped"
			}
			if requested {
				sent = &r.Owner
				action = "tab selection requested, visibility unconfirmed"
			}
			notice = fmt.Sprintf("Rex editor ready for %q (trailmix-%s); %s. %s", r.Path, r.Day, action, r.Owner.directions())
		}
		err = op.locked(context.Background(), p, b, explicit, guard, current)
		if err == nil && !current() {
			return rexChanged(sent)
		}
		if err == nil && notice != "" {
			fmt.Fprintln(os.Stderr, notice)
		}
		return err
	}
	if n.Session != "trailmix-"+n.Date {
		return errors.New("invalid_association")
	}
	nav := plan.tmux
	if nav == nil {
		nav, err = navigation.Preflight(p.home, plan.cfg.Terminal)
		if err != nil {
			return err
		}
	}
	if historical {
		nav = nav.WithValidatedNote(n.Path)
	}
	tmuxCurrent := func() bool {
		if !current() {
			return false
		}
		now, err := routeRecord(guard, b)
		return err == nil && now == r
	}
	if err := nav.While(tmuxCurrent).Open(n.Target); err != nil {
		return fmt.Errorf("%w; tmux attach -t %s", err, n.Session)
	}
	return nil
}
