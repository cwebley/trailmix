package recorder

import "golang.org/x/sys/unix"

// Query only the two PIDs under test. A process name, PID or start time
// alone cannot tie a listener to a particular terminal instance.
func rexLocalProcess(pid int) (rexProcess, int) {
	if pid < 2 || int(int32(pid)) != pid {
		return rexProcess{}, 0
	}
	k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
	if err != nil || k == nil || int(k.Proc.P_pid) != pid || k.Proc.P_stat == 5 { // SZOMB
		return rexProcess{}, 0
	}
	return rexProcess{pid, k.Proc.P_starttime.Nano()}, int(k.Eproc.Ppid)
}
