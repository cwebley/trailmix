package recorder

import "golang.org/x/sys/unix"

func publishExclusive(dir int, tmp, name string) error {
	return unix.Renameat2(dir, tmp, dir, name, unix.RENAME_NOREPLACE)
}
