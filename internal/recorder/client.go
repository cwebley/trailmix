package recorder

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
)

// The CLI side of the recorder socket: launching, locking and querying it.

func unavailable(err error) bool {
	return errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED)
}

func request(socket, command string) (status, error) {
	conn, err := net.DialTimeout("unix", socket, time.Second)
	if err != nil {
		return status{}, err
	}
	defer conn.Close()
	return requestOn(conn, command)
}
func requestOn(conn net.Conn, command string) (status, error) {
	timeout := controlTimeout
	if command == "stop" {
		timeout = 40 * time.Second
	}
	_ = conn.SetDeadline(time.Now().Add(timeout))
	if err := json.NewEncoder(conn).Encode(map[string]string{"command": command}); err != nil {
		return status{}, err
	}
	var s status
	err := json.NewDecoder(conn).Decode(&s)
	s.Live = err == nil
	return s, err
}

// flock, rather than a PID file, prevents concurrent launches and stale-PID mistakes.
func lock(p paths) (*os.File, error) {
	if err := os.MkdirAll(p.home, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(p.home, "recorder.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	// A brief reader may be sampling an otherwise free guard. Allow a
	// short grace period without ever blocking on a suspended reader.
	deadline := time.Now().Add(25 * time.Millisecond)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) || !time.Now().Before(deadline) {
			f.Close()
			return nil, fmt.Errorf("another recorder is running: %w", err)
		}
		time.Sleep(time.Millisecond)
	}
}

func lastStatus(p paths) (status, error) {
	// If a recorder holds the lock, a missing socket is a startup/shutdown interval.
	f, err := lock(p)
	if err != nil {
		return status{}, errRecorderTransition
	}
	defer f.Close()
	return readLast(p)
}
func readLast(p paths) (status, error) {
	data, err := os.ReadFile(filepath.Join(p.home, "last.json"))
	if errors.Is(err, os.ErrNotExist) {
		return status{State: "idle"}, nil
	}
	if err != nil {
		return status{}, err
	}
	var s status
	if err := json.Unmarshal(data, &s); err != nil {
		return status{}, err
	}
	s.Live = false
	if s.MeetingID == "" && s.Directory != "" {
		s.MeetingID, err = meeting.Read(s.Directory)
		if err != nil {
			return status{}, err
		}
	}
	interruptStatus(&s)
	s.Capture = captureHealthFor(s)
	return s, nil
}
