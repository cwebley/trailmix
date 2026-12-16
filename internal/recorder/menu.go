package recorder

import (
	"cmp"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// Menu is driven by the UI clock. Never wait for disk, navigation or the
// recorder under mu. Only the opaque selection number crosses into AppKit.
type Menu struct {
	mu            sync.Mutex
	guard         *os.File
	live          observer
	read          func() briefStatus
	stop          func(writerIdentity) controlResult
	list          func() menuHistory
	open          func(string) string
	selected      stopSelection
	serial        uint64
	history       menuHistory
	loading       bool
	navigation    string
	notice        string
	pendingNotice string
}

type menuRow struct {
	ID, Label, Revision string
	Prepared            bool
}
type menuHistory struct {
	Recent, Upcoming []menuRow
	Status           string
	contextChanged   bool
}
type MenuView struct {
	Label, Summary, Failure, Delivery, Notice, Navigation string
	Details                                               []string
	Stop                                                  uint64
	History                                               menuHistory
}

// The home directory itself is the navigation lock. Use a separate, empty
// inode for process lifetime only. No PID, meeting data or cleanup on crash.
func menuGuard(home string) (*os.File, error) {
	d, problem := openCatalogDir(home)
	if problem != "" {
		return nil, stateChanged
	}
	defer d.Close()
	var st unix.Stat_t
	if unix.Fstat(int(d.Fd()), &st) != nil || int(st.Uid) != os.Geteuid() || st.Mode&0022 != 0 {
		return nil, stateChanged
	}
	if _, problem := d.regular("menu.lock"); problem != "" && problem != "missing" {
		return nil, stateChanged
	}
	fd, err := unix.Openat(int(d.Fd()), "menu.lock", unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(fd), "menu.lock")
	if unix.Fstat(fd, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1 || int(st.Uid) != os.Geteuid() || unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB) != nil {
		f.Close()
		return nil, stateChanged
	}
	return f, nil
}

func NewMenu(cli string) (*Menu, error) {
	return newMenu(cli, os.Environ())
}

func newMenu(cli string, env []string) (*Menu, error) {
	p, err := config()
	if err != nil || !safeAbsolute(cli) || os.Getuid() != os.Geteuid() {
		return nil, stateChanged
	}
	if home, ok := os.LookupEnv("TRAILMIX_HOME"); ok && home != p.home {
		return nil, stateChanged
	}
	guard, err := menuGuard(p.home)
	if err != nil {
		return nil, err
	}
	// A renamed or replaced home must not silently redirect this instance.
	bound := func() bool {
		d, problem := openCatalogDir(p.home)
		if problem != "" {
			return false
		}
		defer d.Close()
		st, problem := d.regular("menu.lock")
		var held unix.Stat_t
		return problem == "" && unix.Fstat(int(guard.Fd()), &held) == nil && held.Dev == st.Dev && held.Ino == st.Ino
	}
	socketOK := func() bool {
		st, err := os.Lstat(p.socket)
		return os.IsNotExist(err) || err == nil && st.Mode()&os.ModeSocket != 0
	}
	return &Menu{guard: guard, live: observer{now: time.Now},
		read: func() briefStatus {
			if !bound() || !socketOK() {
				return observation("unknown", "invalid_reply")
			}
			return readBrief(p, pollDeadline)
		},
		stop: func(id writerIdentity) controlResult {
			if !bound() || !socketOK() {
				return controlResult{}
			}
			return exchangeControl(p.socket, &id, controlTimeout)
		},
		list: func() menuHistory {
			if !bound() {
				return menuHistory{Status: "History unavailable"}
			}
			return menuMeetings(p.home, time.Now())
		},
		open: func(id string) string {
			if !bound() {
				return openContextChanged
			}
			cmd := exec.Command(cli, "open", "--meeting", id)
			cmd.Dir = filepath.Dir(cli)
			cmd.Env = append(env, "TRAILMIX_HOME="+p.home)
			return openFeedback(cmd, id)
		},
	}, nil
}

func (m *Menu) Reset() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.live.reset()
	m.selected = stopSelection{}
}

func (m *Menu) Tick(expand bool) MenuView {
	m.mu.Lock()
	defer m.mu.Unlock()
	if req, ok := m.live.poll(); ok {
		go func() {
			b := m.read()
			m.mu.Lock()
			defer m.mu.Unlock()
			m.live.receive(req, b)
		}()
	}
	if expand {
		// NSMenu closes on selection. Keep a rejection visible throughout
		// the next tracking session, without hiding prior delivery status.
		m.notice, m.pendingNotice = m.pendingNotice, ""
	}
	if expand && !m.loading {
		m.loading = true
		m.history = menuHistory{Status: "Loading meetings"}
		go func() {
			h := m.list()
			m.mu.Lock()
			defer m.mu.Unlock()
			m.history = h
			m.loading = false
		}()
	}
	b, click := m.live.view()
	if click != m.selected {
		m.selected = click
		m.serial++
	}
	health := m.live.health()
	v := MenuView{Label: b.Phase, Summary: health.Summary, Details: health.Details, History: m.history, Navigation: m.navigation, Notice: m.notice}
	if click.valid() {
		v.Stop = m.serial
	}
	if x := b.Sample; x != nil {
		seconds := int(x.Elapsed)
		v.Label += fmt.Sprintf(" %02d:%02d:%02d", seconds/3600, seconds/60%60, seconds%60)
		if health.Warning {
			v.Label += " warning"
		}
	}
	if reason := m.live.lastFailure.Reason; reason != "" {
		v.Failure = "Last failure seen: " + strings.ReplaceAll(reason, "_", " ")
	}
	if m.live.delivery != "" {
		v.Delivery = "Last stop: " + m.live.delivery + ". Save not confirmed."
		if m.live.reconciliation == "failed" {
			v.Delivery = "Last stop: " + m.live.delivery + ". Writer failed."
		}
	}
	return v
}

func (m *Menu) Stop(serial uint64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	click := m.selected
	if serial == 0 || serial != m.serial {
		m.pendingNotice = "Stop not sent: selection changed."
		return
	}
	id, ok := m.live.beginStop(click)
	if !ok {
		m.pendingNotice = "Stop not sent: status changed."
		return
	}
	m.selected = stopSelection{}
	m.notice, m.pendingNotice = "", ""
	go func() {
		result := m.stop(id)
		m.mu.Lock()
		defer m.mu.Unlock()
		m.live.stopResult(click, result)
	}()
}

func (m *Menu) Open(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.navigation == "Opening notes" {
		return
	}
	for _, rows := range [][]menuRow{m.history.Recent, m.history.Upcoming} {
		for _, r := range rows {
			if r.ID == id && id != "" {
				m.navigation = "Opening notes"
				go func() {
					result := m.open(id)
					m.mu.Lock()
					defer m.mu.Unlock()
					m.navigation = result
				}()
				return
			}
		}
	}
}

// The full catalog inspects saved transcripts. Only read association metadata
// here. Explicit open revalidates the note and ID before navigation.
func menuMeetings(home string, now time.Time) menuHistory {
	return browseMeetings(home, now, false)
}

func browseMeetings(home string, now time.Time, full bool) menuHistory {
	records, conflicts, bad, err := associations(home)
	if err != nil {
		return menuHistory{Status: "History unavailable"}
	}
	type entry struct {
		at          time.Time
		date, start string
		row         menuRow
	}
	var recent, upcoming []entry
	for id, a := range records {
		n := a.note
		if conflicts[id] || a.problem != "" || n.Date == "" {
			bad++
			continue
		}
		if n.Path == "" {
			continue
		}
		at := n.StartedAt
		label := n.Date
		future := false
		if a.prep != nil && n.Directory == "" {
			at = a.prep.CreatedAt
			if a.prep.Intent == "prepared" {
				s := a.prep.Schedule
				var problem string
				future, problem = s.upcoming(now)
				if problem != "" {
					bad++
					continue
				}
				if s.Start != "" {
					start, err := time.Parse(time.RFC3339, s.Start)
					if err != nil {
						bad++
						continue
					}
					at = start
					label = at.Format("2006-01-02 15:04 Z07:00")
				} else if s.Date != "" {
					label = s.Date
				}
			}
		} else if at.IsZero() {
			at, _ = time.ParseInLocation(time.DateOnly, n.Date, time.Local)
		}
		title := []rune(projectAssociation(n, false).Title)
		if !full && len(title) > 48 {
			title = append(title[:48], '…')
		}
		row := entry{at: at, row: menuRow{ID: id, Label: fmt.Sprintf("%s %s [%s]", label, string(title), id[:8])}}
		if full {
			row.row.Label = label + "  " + string(title)
			row.row.Revision = a.panelRevision(future)
			row.row.Prepared = a.prep != nil && n.Directory == "" && a.prep.Intent == "prepared"
			if a.prep != nil && n.Directory == "" && a.prep.Intent == "reserved" {
				row.row.Label = "Unresolved reservation. Check meetings show.  " + row.row.Label
			}
		}
		if future {
			row.date, row.start = a.prep.Schedule.Date, a.prep.Schedule.Start
			upcoming = append(upcoming, row)
		} else {
			recent = append(recent, row)
		}
	}
	slices.SortFunc(recent, func(a, b entry) int { return cmp.Or(b.at.Compare(a.at), cmp.Compare(a.row.ID, b.row.ID)) })
	// Match meetings upcoming before taking the first three. A date-only
	// event is a civil day, not an instant at midnight UTC.
	slices.SortFunc(upcoming, func(a, b entry) int {
		return cmp.Or(cmp.Compare(a.date, b.date), cmp.Compare(a.start, b.start), cmp.Compare(a.row.ID, b.row.ID))
	})
	rows := func(entries []entry) []menuRow {
		var result []menuRow
		if !full {
			entries = entries[:min(3, len(entries))]
		}
		for _, e := range entries {
			result = append(result, e.row)
		}
		return result
	}
	h := menuHistory{Recent: rows(recent), Upcoming: rows(upcoming)}
	if bad != 0 {
		h.Status = "Partial history"
	}
	return h
}
