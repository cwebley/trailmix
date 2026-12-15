package recorder

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// The AppKit main actor owns activation and drives the clock. Unlike Menu,
// the panel has neither a writer token in its view nor a control dispatcher.
type Panel struct {
	server     *panelServer
	current    *activation
	mu         sync.Mutex
	live       observer
	writer     writerIdentity
	change     uint64
	read       func() briefStatus
	list       func() menuHistory
	open       func(string) error
	history    menuHistory
	refreshed  time.Time
	loading    bool
	navigation string
}

type PanelView struct {
	Status, Navigation string
	Activity           uint64
	History            menuHistory
}

func NewPanel() (*Panel, error) {
	b, err := launcherConfig()
	if err != nil {
		return nil, err
	}
	s, err := b.listen()
	if err != nil {
		return nil, err
	}
	return &Panel{server: s, live: observer{now: time.Now},
		read: func() briefStatus {
			if !b.bound() {
				return observation("unknown", "invalid_reply")
			}
			st, err := os.Lstat(b.p.socket)
			if !os.IsNotExist(err) && (err != nil || st.Mode()&os.ModeSocket == 0) {
				return observation("unknown", "invalid_reply")
			}
			return readBrief(b.p, pollDeadline)
		},
		list: func() menuHistory {
			if !b.bound() {
				return menuHistory{Status: "History unavailable"}
			}
			return browseMeetings(b.p.home, time.Now(), true)
		},
		open: func(id string) error {
			if !b.bound() {
				return stateChanged
			}
			cmd := exec.Command(b.cli, "open", "--meeting", id)
			cmd.Dir = filepath.Dir(b.cli)
			cmd.Env = append(os.Environ(), "TRAILMIX_HOME="+b.p.home)
			return cmd.Run()
		}}, nil
}

func (p *Panel) Raise() bool {
	if p.current != nil {
		return false
	}
	select {
	case a := <-p.server.requests:
		if !time.Now().Before(a.expires) {
			return false
		}
		p.current = &a
		p.Reset()
		return true
	default:
		return false
	}
}

func (p *Panel) Acknowledge(key bool) {
	if p.current != nil {
		p.current.done <- key
		p.current = nil
	}
}

func (p *Panel) Reset() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.live.reset()
	p.refreshed = time.Time{}
	p.history = menuHistory{Status: "Loading meetings"}
}

func (p *Panel) Tick() PanelView {
	p.mu.Lock()
	defer p.mu.Unlock()
	if req, ok := p.live.poll(); ok {
		go func() {
			b := p.read()
			p.mu.Lock()
			defer p.mu.Unlock()
			p.live.receive(req, b)
		}()
	}
	if !p.loading && p.live.now().Sub(p.refreshed) >= time.Second {
		p.loading = true
		generation := p.live.generation
		go func() {
			h := p.list()
			p.mu.Lock()
			defer p.mu.Unlock()
			p.loading = false
			if generation == p.live.generation {
				p.history = h
				p.refreshed = p.live.now()
			}
		}()
	}
	b, _ := p.live.view()
	v := PanelView{Status: b.Phase, History: p.history, Navigation: p.navigation}
	if b.validLive() {
		v.Status += "  " + b.MeetingID
	}
	// Opaque generation for invalidating the action sheet, not a stop token.
	if b.writerIdentity != p.writer {
		p.writer = b.writerIdentity
		p.change++
	}
	v.Activity = p.change
	return v
}

func (p *Panel) Open(id, revision string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.navigation == "Opening notes" {
		return
	}
	matches := func(h menuHistory) bool {
		match := func(r menuRow) bool { return r.ID == id && r.Revision == revision && revision != "" }
		return slices.ContainsFunc(h.Recent, match) || slices.ContainsFunc(h.Upcoming, match)
	}
	if !matches(p.history) {
		p.navigation = "Selection changed. Inspect again."
		return
	}
	p.navigation = "Opening notes"
	go func() {
		result := "Selection changed. Inspect again."
		if matches(p.list()) {
			result = "Notes opened"
			if p.open(id) != nil {
				result = "Could not open notes. Check the note and workspace."
			}
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		p.navigation = result
	}()
}
