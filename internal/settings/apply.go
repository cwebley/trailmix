package settings

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// Apply commits the confirmed preview. The lock serializes TrailMix writers.
// Editors that ignore it must stay closed during the final check and rename.
func (p *Proposal) Apply() error {
	rename := unix.Renameat
	if p.before.file == nil {
		rename = publishNew
	}
	return p.apply(rename, (*os.File).Sync)
}

type renameFunc func(int, string, int, string) error

func (p *Proposal) apply(rename renameFunc, syncDir func(*os.File) error) (result error) {
	path, err := Path()
	if err != nil || path != p.path || os.Getenv("HOME") != p.home {
		return stale
	}
	if len(p.changes) == 0 {
		return p.checkUnchanged()
	}
	d, err := walk(path, &p.before)
	if err != nil {
		return err
	}
	defer d.Close()
	lock, err := d.regular(lockname, true)
	if err != nil {
		return err
	}
	defer lock.Close()
	if err := unix.Flock(int(lock.Fd()), unix.LOCK_EX); err != nil {
		return err
	}
	check := func() error {
		current, err := p.inspect(d, lock)
		if err != nil {
			return err
		}
		if !p.before.matches(current) {
			return stale
		}
		return nil
	}
	if err := check(); err != nil {
		return err
	}
	fd := int(d.Fd())
	tmp := ".settings-" + rand.Text()
	n, err := unix.Openat(fd, tmp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC, 0600)
	if err != nil {
		return manual(err)
	}
	f := os.NewFile(uintptr(n), tmp)
	info, err := f.Stat()
	if err != nil {
		return errors.Join(err, f.Close(), unix.Unlinkat(fd, tmp, 0))
	}
	defer func() {
		if tmp != "" {
			if err := removeTemp(fd, tmp, info); err != nil {
				result = errors.Join(result, fmt.Errorf("remove temporary settings: %w", err))
			}
		}
	}()
	if info.Mode() != 0600 {
		return manual(errors.Join(errors.New("temporary settings require mode 0600; check umask"), f.Close()))
	}
	if err := checkACL(f); err != nil {
		return manual(errors.Join(err, f.Close()))
	}
	_, err = f.Write(p.next)
	if err == nil {
		err = f.Sync()
	}
	if err := errors.Join(err, f.Close()); err != nil {
		return err
	}
	if !d.same(tmp, info) {
		return stale
	}
	if err := check(); err != nil {
		return err
	}
	if err := rename(fd, tmp, fd, filename); err != nil {
		return p.outcome(d, lock, info, err)
	}
	tmp = ""
	if err := syncDir(d.File); err != nil {
		return p.outcome(d, lock, info, err)
	}
	return p.outcome(d, lock, info, nil)
}

// Cleanup must work even if permissions prevent reopening the temp file.
// A failed rename can also leave the name absent or occupied by another inode.
func removeTemp(fd int, name string, created os.FileInfo) error {
	var current unix.Stat_t
	err := unix.Fstatat(fd, name, &current, unix.AT_SYMLINK_NOFOLLOW)
	if errors.Is(err, unix.ENOENT) {
		return nil
	}
	if err != nil {
		return err
	}
	original := created.Sys().(*syscall.Stat_t)
	if current.Dev != original.Dev || current.Ino != original.Ino {
		return errors.New("temporary settings identity changed")
	}
	return unix.Unlinkat(fd, name, 0)
}

// A no-op still confirms a value. Coordinate with existing writers without
// creating a lock or any missing directory just to verify that value.
func (p *Proposal) checkUnchanged() error {
	d, err := walk(p.path, nil)
	if err != nil {
		return err
	}
	defer d.Close()
	if d.missing != p.before.missing || !os.SameFile(d.info, p.before.parent) {
		return stale
	}
	if d.missing != 0 {
		return nil
	}
	lock, err := d.regular(lockname, false)
	if err != nil {
		return err
	}
	var current snapshot
	if lock != nil {
		defer lock.Close()
		if err := unix.Flock(int(lock.Fd()), unix.LOCK_SH); err != nil {
			return err
		}
		current, err = p.inspect(d, lock)
	} else {
		current, err = d.read()
	}
	if err != nil {
		return err
	}
	if !p.before.matches(current) {
		return stale
	}
	return nil
}

func (d *directory) same(name string, info os.FileInfo) bool {
	f, err := d.regular(name, false)
	if err != nil || f == nil {
		return false
	}
	defer f.Close()
	actual, err := f.Stat()
	return err == nil && os.SameFile(info, actual)
}

func (p *Proposal) inspect(d *directory, lock *os.File) (snapshot, error) {
	live, err := walk(p.path, nil)
	if err != nil {
		return snapshot{}, err
	}
	defer live.Close()
	info, err := lock.Stat()
	if err != nil || live.missing != 0 || !os.SameFile(live.info, d.info) || !live.same(lockname, info) {
		return snapshot{}, stale
	}
	return live.read()
}

// A failed rename or directory sync isn't proof that the old file survived.
// Never roll back over another editor or blindly advise retrying.
func (p *Proposal) outcome(d *directory, lock *os.File, info os.FileInfo, cause error) error {
	current, err := p.inspect(d, lock)
	if err == nil && current.file != nil && os.SameFile(current.file, info) && bytes.Equal(current.data, p.next) {
		if cause == nil {
			return nil
		}
		return fmt.Errorf("new settings visible but durability uncertain: %w", cause)
	}
	if err == nil && cause != nil && p.before.matches(current) {
		return manual(fmt.Errorf("previous settings unchanged: %w", cause))
	}
	return errors.Join(errors.New("settings publication uncertain; check the managed source before another change"), cause, err)
}
