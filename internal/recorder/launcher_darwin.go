package recorder

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const activationTimeout = 3 * time.Second

var noLauncher = errors.New("launcher_unavailable: check the adjacent launcher, home and workspace")

type launcherBinding struct {
	p                         paths
	cli, helper, dir, request string
}

func launcherConfig() (launcherBinding, error) {
	if !safeAbsolute(os.Getenv("HOME")) {
		return launcherBinding{}, noLauncher
	}
	if socket, _, _ := strings.Cut(os.Getenv("TMUX"), ","); os.Getenv("TMUX") != "" && !safeAbsolute(socket) {
		return launcherBinding{}, noLauncher
	}
	p, err := config()
	if err != nil || os.Getuid() != os.Geteuid() {
		return launcherBinding{}, noLauncher
	}
	if h, ok := os.LookupEnv("TRAILMIX_HOME"); ok && h != p.home {
		return launcherBinding{}, noLauncher
	}
	exe, err := os.Executable()
	if err != nil {
		return launcherBinding{}, noLauncher
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return launcherBinding{}, noLauncher
	}
	base := filepath.Dir(exe)
	b := launcherBinding{p: p, cli: filepath.Join(base, "trailmix"), helper: filepath.Join(base, "trailmix-launcher"), dir: fmt.Sprintf("/private/tmp/trailmix-launcher-%d", os.Geteuid())}
	b.request = b.identity()
	if b.request == "" {
		return launcherBinding{}, noLauncher
	}
	return b, nil
}

// Both executables derive the binding independently. A resident picker must
// not reuse another terminal's tmux, settings or executable after an upgrade.
func (b launcherBinding) identity() string {
	d, problem := openCatalogDir(b.p.home)
	if problem != "" {
		return ""
	}
	defer d.Close()
	var st unix.Stat_t
	if unix.Fstat(int(d.Fd()), &st) != nil || int(st.Uid) != os.Geteuid() || st.Mode&0022 != 0 {
		return ""
	}
	h := sha256.New()
	fmt.Fprintf(h, "%q %d %d", b.p.home, st.Dev, st.Ino)
	for _, path := range []string{filepath.Dir(b.cli), b.cli, b.helper} {
		if unix.Lstat(path, &st) != nil || (int(st.Uid) != os.Geteuid() && st.Uid != 0) || st.Mode&0022 != 0 {
			return ""
		}
		if path == filepath.Dir(b.cli) {
			if st.Mode&unix.S_IFMT != unix.S_IFDIR {
				return ""
			}
		} else if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Mode&0111 == 0 {
			return ""
		}
		fmt.Fprintf(h, " %q %d %d", path, st.Dev, st.Ino)
	}
	for _, key := range []string{"HOME", "PATH", "XDG_CONFIG_HOME", "XDG_DATA_HOME", "XDG_STATE_HOME", "XDG_CACHE_HOME", "XDG_RUNTIME_DIR", "TMUX", "TMUX_PANE", "TMUX_TMPDIR", "TRAILMIX_TMUX_CLIENT", "TZ", "TRAILMIX_DISABLE_LAUNCHER_ACTIONS", "TRAILMIX_CAPTURE_HELPER"} {
		fmt.Fprintf(h, " %q", os.Getenv(key))
	}
	return fmt.Sprintf("raise.v1 %x\n", h.Sum(nil))
}

func (b launcherBinding) bound() bool    { return b.request != "" && b.identity() == b.request }
func (b launcherBinding) socket() string { return b.dir + "/panel.sock" }

// A private directory under sticky /private/tmp keeps the path short. The
// panel owns its flock for life, independent of every recorder/navigation lock.
func (b launcherBinding) endpoint() (bool, error) {
	var st unix.Stat_t
	err := unix.Lstat(b.dir, &st)
	if err == unix.ENOENT {
		return false, nil
	}
	if err != nil || st.Mode&07777 != 0700 || st.Mode&unix.S_IFMT != unix.S_IFDIR || int(st.Uid) != os.Geteuid() {
		return false, noLauncher
	}
	err = unix.Lstat(b.socket(), &st)
	if err == unix.ENOENT {
		return false, nil
	}
	if err != nil || st.Mode&unix.S_IFMT != unix.S_IFSOCK || st.Nlink != 1 || int(st.Uid) != os.Geteuid() {
		return false, noLauncher
	}
	return true, nil
}

func localPeer(c *net.UnixConn) bool {
	raw, err := c.SyscallConn()
	if err != nil {
		return false
	}
	ok := false
	err = raw.Control(func(fd uintptr) {
		cred, e := unix.GetsockoptXucred(int(fd), unix.SOL_LOCAL, unix.LOCAL_PEERCRED)
		ok = e == nil && int(cred.Uid) == os.Geteuid()
	})
	return err == nil && ok
}

func exactMessage(r io.Reader, want string) bool {
	data, err := io.ReadAll(io.LimitReader(r, int64(len(want)+1)))
	return err == nil && string(data) == want
}

func activateLauncher() error {
	if os.Getenv("TRAILMIX_DISABLE_LAUNCHER") != "" {
		return noLauncher
	}
	b, err := launcherConfig()
	if err != nil {
		return err
	}
	return b.activate(time.Now().Add(activationTimeout), func() error {
		cmd := exec.Command(b.helper)
		cmd.Dir = filepath.Dir(b.cli)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if cmd.Start() != nil {
			return noLauncher
		}
		return cmd.Process.Release()
	})
}

// Retry only until connected. Never replay an uncertain activation.
func (b launcherBinding) activate(deadline time.Time, start func() error) error {
	for time.Now().Before(deadline) {
		exists, err := b.endpoint()
		if err != nil {
			return err
		}
		if exists {
			c, err := net.DialTimeout("unix", b.socket(), time.Until(deadline))
			if err == nil {
				defer c.Close()
				u := c.(*net.UnixConn)
				if u.SetDeadline(deadline) != nil || !localPeer(u) || !b.bound() {
					return noLauncher
				}
				if _, err = io.WriteString(u, b.request); err != nil || u.CloseWrite() != nil || !exactMessage(u, "raised.v1\n") {
					return noLauncher
				}
				return nil
			}
			if !errors.Is(err, syscall.ECONNREFUSED) && !errors.Is(err, syscall.ENOENT) {
				return noLauncher
			}
		}
		if start != nil {
			if start() != nil {
				return noLauncher
			}
			start = nil
		}
		time.Sleep(min(25*time.Millisecond, time.Until(deadline)))
	}
	return noLauncher
}

type activation struct {
	done    chan bool
	expires time.Time
}

type panelServer struct {
	guard    catalogDir
	listener *net.UnixListener
	requests chan activation
}

func (b launcherBinding) listen() (*panelServer, error) {
	if err := os.Mkdir(b.dir, 0700); err != nil && !os.IsExist(err) {
		return nil, noLauncher
	}
	if _, err := b.endpoint(); err != nil {
		return nil, err
	}
	d, problem := openCatalogDir(b.dir)
	if problem != "" {
		return nil, noLauncher
	}
	keep := false
	defer func() {
		if !keep {
			d.Close()
		}
	}()
	if unix.Flock(int(d.Fd()), unix.LOCK_EX|unix.LOCK_NB) != nil {
		return nil, noLauncher
	}
	exists, err := b.endpoint()
	if err != nil {
		return nil, err
	}
	if exists {
		// Only reclaim a crashed listener, never a live incompatible peer.
		c, err := net.DialTimeout("unix", b.socket(), 200*time.Millisecond)
		if err == nil {
			c.Close()
			return nil, noLauncher
		}
		if !errors.Is(err, syscall.ECONNREFUSED) || os.Remove(b.socket()) != nil {
			return nil, noLauncher
		}
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: b.socket(), Net: "unix"})
	if err != nil {
		return nil, noLauncher
	}
	keep = true
	s := &panelServer{d, l, make(chan activation, 8)}
	go func() {
		for {
			c, err := l.AcceptUnix()
			if err != nil {
				return
			}
			go b.serve(c, s.requests)
		}
	}()
	return s, nil
}

func (b launcherBinding) serve(c *net.UnixConn, requests chan<- activation) {
	defer c.Close()
	deadline := time.Now().Add(2 * time.Second)
	if c.SetDeadline(deadline) != nil || !localPeer(c) || !exactMessage(c, b.request) || !b.bound() {
		return
	}
	a := activation{make(chan bool, 1), deadline}
	select {
	case requests <- a:
	default:
		return
	}
	select {
	case ok := <-a.done:
		if ok {
			io.WriteString(c, "raised.v1\n")
		}
	case <-time.After(time.Until(deadline)):
	}
}
