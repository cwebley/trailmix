//go:build !darwin

package settings

import (
	"os"

	"golang.org/x/sys/unix"
)

// macOS extended ACLs don't apply on other platforms.
func checkACL(*os.File) error { return nil }

// On other Unix hosts, use a no-clobber link followed by removal of the
// temporary name. A crash between the two leaves a guarded hard link.
func publishNew(fd int, tmp string, dir int, name string) error {
	if err := unix.Linkat(fd, tmp, dir, name, 0); err != nil {
		return err
	}
	return unix.Unlinkat(fd, tmp, 0)
}
