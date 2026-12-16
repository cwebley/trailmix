package recorder

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/cwebley/trailmix/internal/meeting"
	"golang.org/x/sys/unix"
)

var errRexRecord = errors.New("Rex ownership unavailable or changed")

type rexBinding struct{ Home, ID, Path, Day, Endpoint string }
type rexAttempt struct {
	rexBinding
	Nonce, RPC string
}

type rexProcess struct {
	PID int
	// Start instant in Unix nanoseconds, not a sample time or a duration.
	Start int64
}

type rexOwner struct {
	Session, Window, Block string
	Terminal, Editor       rexProcess
}

var rexUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

func (o rexOwner) valid() bool {
	for prefix, id := range map[string]string{"session:": o.Session, "window:": o.Window, "block:": o.Block} {
		suffix, ok := strings.CutPrefix(id, prefix)
		if !ok || !rexUUID.MatchString(suffix) {
			return false
		}
	}
	return o.Terminal.PID > 1 && o.Editor.PID > 1 && o.Terminal.PID != o.Editor.PID && o.Terminal.Start > 0 && o.Editor.Start >= o.Terminal.Start
}

type rexRecord struct {
	Version int
	rexAttempt
	State string
	Owner rexOwner
}

func (b rexBinding) file() string               { return "rex-" + b.ID + ".json" }
func (b rexBinding) socket(nonce string) string { return filepath.Join(b.Home, "e-"+nonce+".sock") }

func (r rexRecord) valid(b rexBinding) bool {
	if r.Version != 1 || r.rexBinding != b || !validPreparedID(r.Nonce) || r.RPC != b.socket(r.Nonce) || r.RPC == b.Endpoint {
		return false
	}
	switch r.State {
	case "pending":
		return r.Owner == (rexOwner{})
	case "verified":
		return r.Owner.valid()
	case "closed":
		return r.Owner == (rexOwner{}) || r.Owner.valid()
	}
	return false
}

// Require the exact v1 encoding. The digest detects accidental damage even
// when the damaged fields still parse. It does not authenticate the user.
func (r rexRecord) encode() ([]byte, error) {
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return json.Marshal(struct {
		Record rexRecord
		SHA256 string
	}{r, digestText(raw)})
}

// d is the locked home descriptor, not a second lookup through a path.
type rexStore struct {
	d catalogDir
	b rexBinding
}

func (s rexStore) current() bool {
	d, problem := openCatalogDir(s.b.Home)
	if problem != "" {
		return false
	}
	defer d.Close()
	var a, b unix.Stat_t
	if unix.Fstat(int(d.Fd()), &a) != nil || unix.Fstat(int(s.d.Fd()), &b) != nil || a.Dev != b.Dev || a.Ino != b.Ino || int(a.Uid) != os.Geteuid() || a.Mode&07777 != 0700 {
		return false
	}
	n, _, err := exactSavedNote(s.b.Home, s.b.ID, false)
	return err == nil && n.Path == s.b.Path && n.Date == s.b.Day
}

const rexLimit = 64 << 10

func (s rexStore) read() (rexRecord, error) {
	var zero rexRecord
	if !s.current() {
		return zero, errRexRecord
	}
	return readRexRecord(s.d, s.b)
}

// Routing may not know the original endpoint. Discover it only from a
// validated record, never from preferences or a server search.
func readRexRecord(d catalogDir, b rexBinding) (rexRecord, error) {
	var zero rexRecord
	name := b.file()
	st, problem := d.regular(name)
	if problem == "missing" {
		return zero, nil
	}
	if problem != "" || int(st.Uid) != os.Geteuid() || st.Mode&07777 != 0600 {
		return zero, errRexRecord
	}
	data, problem := d.read(name, rexLimit)
	var wire struct{ Record rexRecord }
	if problem != "" || json.Unmarshal(data, &wire) != nil {
		return zero, errRexRecord
	}
	// A closed predecessor authorizes no action on its old endpoint.
	// Keep its exact bytes for publish's compare before replacement.
	if b.Endpoint == "" || wire.Record.State == "closed" {
		b.Endpoint = wire.Record.Endpoint
	}
	if !safeAbsolute(b.Endpoint) || strings.ContainsAny(b.Endpoint, "\r\n\t") || !wire.Record.valid(b) {
		return zero, errRexRecord
	}
	expected, err := wire.Record.encode()
	if err != nil || !bytes.Equal(data, expected) {
		return zero, errRexRecord
	}
	return wire.Record, nil
}

// First creation reserves the final name exclusively. A torn first write
// blocks rather than looking absent. Replace only an unchanged predecessor
// under navigationLock, never truncate it or unlink it on failure.
func (s rexStore) publish(old, next rexRecord) error {
	data, err := next.encode()
	if err != nil || len(data) > rexLimit || !next.valid(s.b) || !utf8.ValidString(next.Home) || !utf8.ValidString(next.Path) || !utf8.ValidString(next.Endpoint) || !s.current() {
		return errRexRecord
	}
	dir := int(s.d.Fd())
	name := s.b.file()
	replace := old != (rexRecord{})
	if replace {
		name = ".rex-" + meeting.NewID()
	}
	fd, err := unix.Openat(dir, name, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return err
	}
	if replace {
		defer unix.Unlinkat(dir, name, 0)
	}
	f := os.NewFile(uintptr(fd), name)
	_, err = f.Write(data)
	if err = errors.Join(err, f.Sync(), f.Close()); err != nil {
		return err
	}
	if replace {
		if now, err := s.read(); err != nil || now != old {
			return errRexRecord
		}
		if err := unix.Renameat(dir, name, dir, s.b.file()); err != nil {
			return err
		}
	}
	if err := s.d.Sync(); err != nil {
		return err
	}
	if now, err := s.read(); err != nil || now != next {
		return errRexRecord
	}
	return nil
}
