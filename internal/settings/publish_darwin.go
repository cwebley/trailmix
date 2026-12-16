package settings

import "golang.org/x/sys/unix"

// Don't displace a file or link created after the last absence check.
func publishNew(fd int, tmp string, dir int, name string) error {
	return unix.RenameatxNp(fd, tmp, dir, name, unix.RENAME_EXCL)
}
