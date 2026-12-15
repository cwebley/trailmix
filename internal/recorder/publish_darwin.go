package recorder

import "golang.org/x/sys/unix"

func publishExclusive(dir int, tmp, name string) error {
	return unix.RenameatxNp(dir, tmp, dir, name, unix.RENAME_EXCL)
}
