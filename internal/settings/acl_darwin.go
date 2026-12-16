package settings

import (
	"errors"
	"os"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Mode bits don't restrict additional macOS ACL grants. Allow ordinary
// non-inheriting denials. Grants can expose data, and inheritable denials
// can leave even mode-0700 directories unusable after creation. Check the
// pinned descriptor, including for CGO-free builds.
func checkACL(f *os.File) error {
	attrs := unix.Attrlist{Bitmapcount: unix.ATTR_BIT_MAP_COUNT, Commonattr: unix.ATTR_CMN_EXTENDED_SECURITY}
	// sys/attr.h: length, attrreference_t, then the variable kauth_filesec
	// (sys/kauth.h: 11 header words and up to 128 six-word entries).
	var buf [3 + 11 + 128*6]uint32
	_, _, errno := syscall.Syscall6(unix.SYS_FGETATTRLIST, f.Fd(), uintptr(unsafe.Pointer(&attrs)), uintptr(unsafe.Pointer(&buf)), unsafe.Sizeof(buf), unix.FSOPT_REPORT_FULLSIZE, 0)
	runtime.KeepAlive(f)
	if errno != 0 {
		return errno
	}
	invalid := errors.New("cannot verify settings ACL")
	if buf[0] < 12 || buf[0] > uint32(unsafe.Sizeof(buf)) {
		return invalid
	}
	if buf[2] == 0 {
		return nil
	}
	if buf[1] != 8 || buf[2] < 44 || buf[2] > buf[0]-12 || buf[3] != 0x012cc16d {
		return invalid
	}
	count := buf[3+9]
	if count == ^uint32(0) { // KAUTH_FILESEC_NOACL
		return nil
	}
	if count > 128 || buf[2] != 44+24*count {
		return invalid
	}
	for i := uint32(0); i < count; i++ {
		flags := buf[3+11+6*i+4]
		if flags&0xf != 2 { // KAUTH_ACE_KINDMASK, KAUTH_ACE_DENY
			return errors.New("settings ACL contains additional grants")
		}
		const inherit = 1<<5 | 1<<6 // KAUTH_ACE_FILE_INHERIT | KAUTH_ACE_DIRECTORY_INHERIT
		if flags&inherit != 0 {
			return errors.New("settings ACL contains inheritable restrictions")
		}
		// Denying deletion of a directory itself is common on macOS.
		// Denying removal of its children can strand private temp files.
		const deleteChild = 1 << 6 // KAUTH_VNODE_DELETE_CHILD
		rights := buf[3+11+6*i+5]
		if rights&deleteChild != 0 {
			return errors.New("settings ACL restricts removal of children")
		}
	}
	return nil
}
