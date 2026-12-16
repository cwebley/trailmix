package recorder

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/cwebley/trailmix/internal/navigation"
)

// Original is independent evidence for this nonce, not a new observation of
// whatever now occupies a restored block. Without such a witness pending
// attempts stay pending. Final excludes delayed delivery as well as reuse.
type rexWitness struct {
	Original rexOwner
	Final    bool
}

type rexNative struct {
	rexCLI
	nvim                             string
	firstBackground, laterBackground bool
	witness                          func(rexAttempt) rexWitness
	acknowledge                      func(rexAttempt, rexOwner) bool
	process                          func(int) (instance rexProcess, parent int)
}

func (x rexNative) adapter(tmux func(navigation.Target) (func() error, error)) *rexAdapter {
	return &rexAdapter{preferred: true, endpoint: x.endpoint, tmuxOwner: tmux, rexOpen: rexOpen{
		instance: x.instance, prepare: x.prepare, inspect: x.inspect, showNote: func(r rexRecord, current func() bool) error {
			return x.editor(r.rexAttempt).Show(r.Owner.Editor.PID, func() bool { return x.live(r.rexAttempt, r.Owner) && current() })
		},
	}}
}

func (x rexNative) editor(a rexAttempt) navigation.ManagedEditor {
	return navigation.ManagedEditor{Home: a.Home, Nvim: x.nvim, Socket: a.RPC, Note: navigation.Target{ID: a.ID, Date: a.Day, Path: a.Path}}
}

func (x rexNative) live(a rexAttempt, o rexOwner) bool {
	if x.witness == nil || x.process == nil || !o.valid() || x.witness(a) != (rexWitness{Original: o}) || !x.member(o) {
		return false
	}
	child, parent := x.process(o.Editor.PID)
	terminal, _ := x.process(o.Terminal.PID)
	return child == o.Editor && parent == o.Terminal.PID && terminal == o.Terminal && x.witness(a) == (rexWitness{Original: o})
}

func (x rexNative) inspect(r rexRecord) (rexEvidence, error) {
	e := rexEvidence{Attempt: r.rexAttempt}
	if r.Endpoint != x.endpoint || !safeAbsolute(x.nvim) || x.witness == nil || x.process == nil {
		return e, errRexUncertain
	}
	pid, err := x.editor(r.rexAttempt).Inspect()
	if err != nil {
		return e, err
	}
	e.PeersChecked = true
	proof := x.witness(r.rexAttempt)
	if pid == 0 && proof == (rexWitness{}) {
		return e, nil
	}
	if x.version() != nil {
		return e, errLocalRex
	}
	if pid == 0 && proof.Final && (r.State == "pending" || proof.Original == r.Owner) && x.witness(r.rexAttempt) == proof {
		e.Closed, e.NoDelayedLaunch = true, true
		return e, nil
	}
	o := proof.Original
	if pid != o.Editor.PID || !x.live(r.rexAttempt, o) {
		return e, errRexUncertain
	}
	e.Socket, e.Process, e.Owner = r.RPC, o.Editor, o
	e.Loaded, e.Member, e.Ancestry = 1, true, true
	return e, nil
}

// navigationLock serializes different meetings too. Never look up a day by
// label. A pending sibling might be creating the first session. After the
// last confirmed closure create a fresh session, never adopt the old one.
func (x rexNative) daily(a rexAttempt) (rexRecord, error) {
	d, problem := openCatalogDir(a.Home)
	if problem != "" {
		return rexRecord{}, errRexRecord
	}
	defer d.Close()
	names, err := d.Readdirnames(-1)
	if err != nil {
		return rexRecord{}, err
	}
	var sibling rexRecord
	for _, name := range names {
		if !strings.HasPrefix(name, "rex-") || !strings.HasSuffix(name, ".json") || name == a.file() {
			continue
		}
		id := strings.TrimSuffix(strings.TrimPrefix(name, "rex-"), ".json")
		var header struct{ Record rexRecord }
		if !meeting.ValidID(id) || d.metadata(name, &header) != "" || header.Record.Home != a.Home || header.Record.ID != id {
			return rexRecord{}, errRexRecord
		}
		b := header.Record.rexBinding
		r, err := readRexRecord(d, b)
		if err != nil || r != header.Record {
			return rexRecord{}, errRexRecord
		}
		if r.Day != a.Day || !r.outstanding() {
			continue
		}
		if r.State != "verified" || r.Endpoint != a.Endpoint {
			return rexRecord{}, errRexUncertain
		}
		e, err := x.inspect(r)
		if err != nil || e.Attempt != r.rexAttempt {
			return rexRecord{}, errRexUncertain
		}
		if now, err := (rexStore{d, b}).read(); err != nil || now != r {
			return rexRecord{}, errRexRecord
		}
		// A completed sibling can disappear between meetings. Never adopt
		// its session or update its record on behalf of a different Open.
		if e.Closed && e.NoDelayedLaunch && e.clear() {
			continue
		}
		if !e.matches(r) || sibling.Owner.Session != "" && r.Owner.Session != sibling.Owner.Session {
			return rexRecord{}, errRexUncertain
		}
		sibling = r
	}
	return sibling, nil
}

func (x rexNative) prepare(a rexAttempt, explicit bool, current, writer func() bool) (func(rexAttempt) error, error) {
	if x.version() != nil {
		return nil, errLocalRex
	}
	sibling, err := x.daily(a)
	session := sibling.Owner.Session
	if err != nil {
		return nil, err
	}
	if !explicit && ((session == "" && !x.firstBackground) || (session != "" && !x.laterBackground)) {
		return nil, fmt.Errorf("Rex background creation disabled; run trailmix open --meeting %s when ready and find the tab in trailmix-%s", a.ID, a.Day)
	}
	launch, err := x.editor(a).StartArgs()
	if err != nil {
		return nil, err
	}
	return func(attempt rexAttempt) error {
		// Revalidate the session owner after reservation and peer checks.
		confirmed, err := x.daily(a)
		if err != nil || confirmed.Owner.Session != session || attempt != a || !current() {
			return errRexNotSent
		}
		window, sid, err := x.create(a, launch, filepath.Dir(a.Path), confirmed, current, writer)
		if err != nil {
			return err
		}
		if err := x.editor(a).Wait(current); err != nil {
			return err
		}
		pid, err := x.editor(a).Startup()
		if err != nil || pid < 2 || !current() {
			return errRexUncertain
		}
		if x.acknowledge != nil {
			editor, parent := x.process(pid)
			terminal, _ := x.process(parent)
			owner := rexOwner{Session: sid, Window: window.Window, Block: window.Blocks[0], Editor: editor, Terminal: terminal}
			if !owner.valid() || !x.member(owner) || !current() || !x.acknowledge(a, owner) {
				return errRexUncertain
			}
		}
		o := x.witness(a).Original
		if !o.valid() || pid != o.Editor.PID || sid != o.Session || window.Window != o.Window || window.Blocks[0] != o.Block {
			return errRexUncertain
		}
		return x.editor(a).Load(pid, func() bool { return x.live(a, o) && current() })
	}, nil
}
