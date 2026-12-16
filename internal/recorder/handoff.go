package recorder

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
)

var transition = errors.New("recorder_transition: check trailmix status before another action")

// One private stream per proposed start. No durable intent, polling for an
// arbitrary replacement socket, or authorization to start on parent death.
type attempt struct {
	net.Conn
	identity writerIdentity
}

type launchPlan struct {
	Output, Microphone, Backend, MeetingID, Reservation string
	Transcribe                                          bool
	Duration                                            time.Duration
}

// Serialize the idle decision through the child's ownership acknowledgement,
// not permission prompts, settings, device discovery or editor work.
func beginStart(p paths, toggle bool) (*attempt, status, error) {
	guard, err := lifecycleLock(p)
	if err != nil {
		return nil, status{}, err
	}
	defer guard.Close()
	owner, s, err := recorderState(p)
	if err != nil {
		return nil, status{}, err
	}
	if s.Live {
		if p.tab != tabDefault {
			return nil, status{}, errors.New("cannot override tab selection while a recording is active; check trailmix status")
		}
		if toggle {
			// Pin before releasing the decision lock. Never redial.
			conn, err := net.DialTimeout("unix", p.socket, time.Second)
			if err != nil {
				return nil, status{}, transition
			}
			defer conn.Close()
			guard.Close()
			stopped, err := requestOn(conn, "stop")
			if err != nil || stopped.State != "stopped" && stopped.State != "failed" {
				return nil, status{}, transition
			}
			return nil, stopped, nil
		}
		guard.Close()
		// Join, never restart after cancellation.
		if s.State == "pending" {
			deadline := time.Now().Add(15 * time.Second)
			id := s.MeetingID
			for s.State == "pending" && time.Now().Before(deadline) {
				time.Sleep(25 * time.Millisecond)
				s, err = request(p.socket, "status")
				if err != nil || s.MeetingID != id {
					return nil, status{}, transition
				}
			}
			if s.State != "starting" && s.State != "recording" {
				return nil, status{}, transition
			}
			s.joined = true
		}
		return nil, s, nil
	}
	defer owner.Close()
	a, err := reserveWriter(p, owner)
	return a, s, err
}

func reserveWriter(p paths, owner *os.File) (*attempt, error) {
	executable, err := os.Executable()
	if err != nil {
		return nil, err
	}
	log, err := os.CreateTemp(p.home, "launch-*.log")
	if err != nil {
		return nil, err
	}
	defer log.Close()
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return nil, err
	}
	syscall.CloseOnExec(pair[0])
	syscall.CloseOnExec(pair[1])
	parent, child := os.NewFile(uintptr(pair[0]), "parent"), os.NewFile(uintptr(pair[1]), "child")
	defer child.Close()
	conn, err := net.FileConn(parent)
	parent.Close()
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(executable, "_reserve", p.meetingID)
	cmd.ExtraFiles = []*os.File{child, owner}
	cmd.Env = append(os.Environ(), "TRAILMIX_HOME="+p.home, "TRAILMIX_CAPTURE_HELPER="+p.helper)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		conn.Close()
		return nil, err
	}
	child.Close()
	go func() { _ = cmd.Wait() }()
	a := &attempt{Conn: conn}
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if json.NewDecoder(conn).Decode(&a.identity) != nil || !a.identity.valid() || p.meetingID != "" && p.meetingID != a.identity.MeetingID {
		conn.Close()
		return nil, transition
	}
	return a, nil
}

func (a *attempt) current(p paths) bool {
	if exchangeControl(p.socket, nil, controlTimeout).writerIdentity != a.identity {
		return false
	}
	s, err := request(p.socket, "status")
	return err == nil && s.MeetingID == a.identity.MeetingID && s.State == "pending"
}

func (a *attempt) launch(p paths, output, mic string) (status, error) {
	_ = a.SetDeadline(time.Now().Add(5 * time.Second))
	plan := launchPlan{output, mic, p.backend, p.meetingID, p.reservation, p.transcribe, p.maxDuration}
	var s status
	if json.NewEncoder(a).Encode(plan) != nil || json.NewDecoder(a).Decode(&s) != nil {
		return status{}, transition
	}
	if s.Error != "" {
		return status{}, errors.New(s.Error)
	}
	if s.MeetingID != a.identity.MeetingID || s.Directory == "" {
		return status{}, transition
	}
	s.Live = true
	fmt.Fprintln(os.Stderr, "Recorder running. Use trailmix status to check both tracks; trailmix stop to finish.")
	return s, nil
}

func serveReserved(p paths, id string) error {
	if id != "" && !meeting.ValidID(id) {
		return transition
	}
	file := os.NewFile(3, "handoff")
	conn, err := net.FileConn(file)
	file.Close()
	if err != nil {
		return err
	}
	defer conn.Close()
	p.handoff = conn
	p.meetingID = id
	return serve(p, "", "")
}

func (s *session) plan(conn net.Conn) (launchPlan, error) {
	_ = conn.SetDeadline(time.Now().Add(time.Minute))
	if err := json.NewEncoder(conn).Encode(s.identity); err != nil {
		return launchPlan{}, err
	}
	plans := make(chan launchPlan, 1)
	go func() {
		var plan launchPlan
		if json.NewDecoder(conn).Decode(&plan) == nil {
			plans <- plan
		}
		close(plans)
	}()
	select {
	case <-s.stop:
		return launchPlan{}, transition
	case plan := <-plans:
		if s.stopping() || plan.Duration <= 0 || plan.MeetingID != "" && plan.MeetingID != s.identity.MeetingID {
			return launchPlan{}, transition
		}
		return plan, nil
	}
}

func (s *session) stopping() bool {
	select {
	case <-s.stop:
		return true
	default:
		return false
	}
}

// The listener stays bound to this session from reservation through drain.
func (s *session) listen(p paths) (func(), error) {
	if err := os.Remove(p.socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	listener, err := net.Listen("unix", p.socket)
	if err != nil {
		return nil, err
	}
	if err := os.Chmod(p.socket, 0600); err != nil {
		listener.Close()
		return nil, err
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		var clients sync.WaitGroup
		defer clients.Wait()
		for {
			conn, err := listener.Accept()
			if err != nil {
				return
			}
			clients.Go(func() { defer conn.Close(); s.handleControl(conn) })
		}
	}()
	return sync.OnceFunc(func() { listener.Close(); close(s.finished); <-done }), nil
}
