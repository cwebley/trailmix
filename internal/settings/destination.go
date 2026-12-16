package settings

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

const filename = "settings.json"
const lockname = filename + ".lock"

var stale = errors.New("settings changed since preview; review the current settings")

func manual(err error) error {
	return fmt.Errorf("cannot safely update settings; edit settings.json manually at its managed source: %w", err)
}

type directory struct {
	*os.File
	info    os.FileInfo
	missing int
}

// Keep operations relative to pinned directories. Only Apply supplies an
// expected snapshot and may create missing directories. On macOS /var and
// /tmp are system aliases, not user-managed configuration links.
func walk(path string, expected *snapshot) (*directory, error) {
	parts := strings.Split(strings.TrimPrefix(filepath.Dir(path), "/"), "/")
	if runtime.GOOS == "darwin" && (parts[0] == "var" || parts[0] == "tmp") {
		parts = append([]string{"private"}, parts...)
	}
	f, err := os.Open("/")
	if err != nil {
		return nil, err
	}
	defer func() {
		if f != nil {
			f.Close()
		}
	}()
	for i := 0; ; i++ {
		info, err := f.Stat()
		if err != nil {
			return nil, manual(err)
		}
		uid := int(info.Sys().(*syscall.Stat_t).Uid)
		owned := uid == os.Geteuid()
		shared := info.Mode().Perm()&0022 != 0
		if (!owned && uid != 0) || (shared && info.Mode()&os.ModeSticky == 0) {
			return nil, manual(errors.New("unsafe directory ownership or permissions"))
		}
		if err := checkACL(f); err != nil {
			return nil, manual(err)
		}
		left := len(parts) - i
		if expected != nil && left == expected.missing && !os.SameFile(info, expected.parent) {
			return nil, stale
		}
		if left == 0 {
			if !owned || shared || info.Mode().Perm()&0300 != 0300 {
				return nil, manual(errors.New("unsafe or read-only settings directory"))
			}
			d := &directory{f, info, 0}
			f = nil
			return d, nil
		}
		fd := int(f.Fd())
		open := func() (int, error) {
			return unix.Openat(fd, parts[i], unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		}
		next, err := open()
		if errors.Is(err, unix.ENOENT) {
			if expected == nil {
				d := &directory{f, info, left}
				f = nil
				return d, nil
			}
			if left > expected.missing {
				return nil, stale
			}
			if err := unix.Mkdirat(fd, parts[i], 0700); err != nil {
				return nil, manual(err)
			}
			// Check before descending: a restrictive umask can even deny
			// opening this directory. Never chmod an existing path.
			var created unix.Stat_t
			if err := unix.Fstatat(fd, parts[i], &created, unix.AT_SYMLINK_NOFOLLOW); err != nil {
				return nil, manual(err)
			}
			if created.Mode&unix.S_IFMT != unix.S_IFDIR || int(created.Uid) != os.Geteuid() {
				return nil, stale
			}
			if created.Mode&0777 != 0700 {
				return nil, manual(errors.Join(errors.New("new settings directory requires mode 0700; check umask"),
					unix.Unlinkat(fd, parts[i], unix.AT_REMOVEDIR)))
			}
			if err := f.Sync(); err != nil {
				return nil, manual(err)
			}
			next, err = open()
		} else if err == nil && expected != nil && left <= expected.missing {
			unix.Close(next)
			return nil, stale
		}
		if err != nil {
			return nil, manual(err)
		}
		f.Close()
		f = os.NewFile(uintptr(next), parts[i])
	}
}

// Never open a device or wait on a FIFO. Check the opened descriptor too.
func (d *directory) regular(name string, create bool) (*os.File, error) {
	fd := int(d.Fd())
	var st unix.Stat_t
	err := unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW)
	flags := unix.O_RDWR | unix.O_NOFOLLOW | unix.O_NONBLOCK | unix.O_CLOEXEC
	if errors.Is(err, unix.ENOENT) {
		if !create {
			return nil, nil
		}
		flags |= unix.O_CREAT | unix.O_EXCL
	} else if err != nil {
		return nil, manual(err)
	} else if !safe(&st) {
		return nil, manual(errors.New("linked, unsafe or read-only " + name))
	}
	n, err := unix.Openat(fd, name, flags, 0600)
	if errors.Is(err, unix.EEXIST) && flags&unix.O_EXCL != 0 {
		// Another writer won creation. Join its lock, never replace it.
		lock, err := d.regular(name, false)
		if err == nil && lock == nil {
			return nil, stale
		}
		return lock, err
	}
	if err != nil {
		return nil, manual(err)
	}
	f := os.NewFile(uintptr(n), name)
	if flags&unix.O_EXCL != 0 {
		// Only the creator may restore owner permissions masked by umask.
		if err := f.Chmod(0600); err != nil {
			return nil, manual(errors.Join(err, f.Close()))
		}
	}
	if err := unix.Fstat(n, &st); err != nil || !safe(&st) {
		f.Close()
		return nil, manual(errors.New("unsafe " + name))
	}
	if err := checkACL(f); err != nil {
		f.Close()
		return nil, manual(err)
	}
	return f, nil
}

func safe(st *unix.Stat_t) bool {
	return st.Mode&unix.S_IFMT == unix.S_IFREG && st.Nlink == 1 && int(st.Uid) == os.Geteuid() && st.Mode&0622 == 0600
}

func (d *directory) read() (snapshot, error) {
	s := snapshot{parent: d.info, missing: d.missing}
	if d.missing != 0 {
		return s, nil
	}
	f, err := d.regular(filename, false)
	if err != nil || f == nil {
		return s, err
	}
	defer f.Close()
	s.file, err = f.Stat()
	if err != nil {
		return s, err
	}
	s.data, err = io.ReadAll(f)
	return s, err
}
