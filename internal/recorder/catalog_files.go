package recorder

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/sys/unix"
)

// Catalog readers only accept individual child names below pinned directory
// descriptors. Never resolve an association path relative to the process cwd.
type catalogDir struct{ *os.File }

func fileProblem(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, unix.ENOENT):
		return "missing"
	case errors.Is(err, unix.ELOOP), errors.Is(err, unix.ENOTDIR), errors.Is(err, unix.EINVAL):
		return "invalid"
	default:
		return "unavailable"
	}
}

func safeAbsolute(path string) bool {
	return filepath.IsAbs(path) && path != "/" && filepath.Clean(path) == path && !strings.ContainsRune(path, 0)
}

func openCatalogDir(path string) (catalogDir, string) {
	if !safeAbsolute(path) {
		return catalogDir{}, "invalid"
	}
	// Standard macOS aliases used by temporary homes. Don't follow the links.
	if runtime.GOOS == "darwin" && (strings.HasPrefix(path, "/tmp/") || strings.HasPrefix(path, "/var/") || path == "/tmp" || path == "/var") {
		path = "/private" + path
	}
	f, err := os.Open("/")
	if err != nil {
		return catalogDir{}, fileProblem(err)
	}
	d := catalogDir{f}
	for _, part := range strings.Split(path[1:], "/") {
		next, problem := d.child(part)
		d.Close()
		if problem != "" {
			return catalogDir{}, problem
		}
		d = next
	}
	return d, ""
}

func (d catalogDir) child(name string) (catalogDir, string) {
	fd, err := unix.Openat(int(d.Fd()), name, unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC|unix.O_RDONLY, 0)
	runtime.KeepAlive(d)
	if err != nil {
		return catalogDir{}, fileProblem(err)
	}
	return catalogDir{os.NewFile(uintptr(fd), name)}, ""
}

func (d catalogDir) regular(name string) (unix.Stat_t, string) {
	var st unix.Stat_t
	err := unix.Fstatat(int(d.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW)
	runtime.KeepAlive(d)
	if err != nil {
		return st, fileProblem(err)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1 {
		return st, "invalid"
	}
	return st, ""
}

// Check type before opening and verify the same regular file afterwards.
// Nonblocking open also protects against a FIFO substituted between checks.
func (d catalogDir) read(name string, limit int64) ([]byte, string) {
	before, problem := d.regular(name)
	if problem != "" {
		return nil, problem
	}
	if before.Size > limit {
		return nil, "invalid"
	}
	fd, err := unix.Openat(int(d.Fd()), name, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC|unix.O_NOCTTY, 0)
	runtime.KeepAlive(d)
	if err != nil {
		return nil, fileProblem(err)
	}
	f := os.NewFile(uintptr(fd), name)
	defer f.Close()
	var after unix.Stat_t
	if unix.Fstat(fd, &after) != nil || after.Dev != before.Dev || after.Ino != before.Ino || after.Mode&unix.S_IFMT != unix.S_IFREG || after.Nlink != 1 {
		return nil, "invalid"
	}
	data, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, "unavailable"
	}
	if int64(len(data)) > limit {
		return nil, "invalid"
	}
	return data, ""
}

// encoding/json merges duplicate fields (including case variants). Reject
// ambiguous metadata before projecting. No projected field is inside an array.
type ignoredValue struct{}

func (*ignoredValue) UnmarshalJSON([]byte) error { return nil }

// Pick the smallest member of encoding/json's simple-fold class (including
// the Kelvin sign for K). Also reject dotted-I lookalikes of identity keys.
func catalogKeyRune(r rune) rune {
	if r == 'İ' {
		return 'I'
	}
	for {
		next := unicode.SimpleFold(r)
		if next <= r {
			return next
		}
		r = next
	}
}

func uniqueObject(dec *json.Decoder, depth int) bool {
	if depth > 32 {
		return false
	}
	seen := map[string]bool{}
	for dec.More() {
		key, err := dec.Token()
		if err != nil {
			return false
		}
		k, ok := key.(string)
		if !ok {
			return false
		}
		k = strings.Map(catalogKeyRune, k)
		if seen[k] {
			return false
		}
		seen[k] = true
		value, err := dec.Token()
		if err != nil {
			return false
		}
		switch value {
		case json.Delim('{'):
			if !uniqueObject(dec, depth+1) {
				return false
			}
		case json.Delim('['):
			for dec.More() {
				if dec.Decode(&ignoredValue{}) != nil {
					return false
				}
			}
			if _, err := dec.Token(); err != nil {
				return false
			}
		}
	}
	end, err := dec.Token()
	return err == nil && end == json.Delim('}')
}

func decodeCatalog(data []byte, out any) bool {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	start, err := dec.Token()
	return err == nil && start == json.Delim('{') && utf8.Valid(data) && uniqueObject(dec, 0) && json.Unmarshal(data, out) == nil
}

func (d catalogDir) metadata(name string, out any) string {
	limit := int64(1 << 20)
	if name == "recovered.json" {
		limit = 32 << 20
	}
	data, problem := d.read(name, limit)
	if problem == "" && !decodeCatalog(data, out) {
		return "invalid"
	}
	return problem
}
