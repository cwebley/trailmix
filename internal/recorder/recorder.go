// Package recorder controls one native capture process independently of the CLI.
package recorder

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/cwebley/trailmix/internal/settings"
	"github.com/cwebley/trailmix/internal/transcription"
)

type track struct {
	Frames       int64   `json:"frames"`
	SampleRate   float64 `json:"sample_rate"`
	Channels     int     `json:"channels"`
	FirstSeconds float64 `json:"first_seconds"`
	EndSeconds   float64 `json:"end_seconds"`
	Gaps         int     `json:"discontinuities"`
	Peak         float64 `json:"peak"`
	PeakMax      float64 `json:"peak_max"`
}

type event struct {
	Type            string           `json:"type"`
	CaptureOriginAt captureOrigin    `json:"capture_origin_at,omitempty"`
	Error           string           `json:"error,omitempty"`
	ElapsedSeconds  float64          `json:"elapsed_seconds"`
	Tracks          map[string]track `json:"tracks,omitempty"`
}

type status struct {
	joined                   bool
	RecordingFormatVersion   int                   `json:"recording_format_version,omitempty"`
	TranscriptionPinRequired bool                  `json:"transcription_pin_required,omitempty"`
	Note                     *meetingNote          `json:"note,omitempty"`
	MeetingID                string                `json:"meeting_id,omitempty"`
	Live                     bool                  `json:"live"`
	MicrophoneName           string                `json:"microphone_name,omitempty"`
	State                    string                `json:"state"`
	Directory                string                `json:"directory,omitempty"`
	Microphone               string                `json:"microphone,omitempty"`
	StartedAt                time.Time             `json:"started_at"`
	CaptureOriginAt          captureOrigin         `json:"capture_origin_at,omitempty"`
	ElapsedSeconds           float64               `json:"elapsed_seconds"`
	ClockAgeSeconds          *float64              `json:"clock_age_seconds,omitempty"`
	Tracks                   map[string]track      `json:"tracks,omitempty"`
	Error                    string                `json:"error,omitempty"`
	Warnings                 []string              `json:"warnings,omitempty"`
	Transcription            *transcription.Status `json:"transcription,omitempty"`
	Capture                  *captureHealth        `json:"capture,omitempty"`
}

type tabIntent uint8

const (
	tabDefault tabIntent = iota
	tabOpen
	tabPreserve
)

type paths struct {
	tab                    tabIntent
	workspaceAdapter       *rexAdapter // nil until native Rex is qualified
	handoff                net.Conn
	home, socket, helper   string
	transcribe             bool
	backend                string
	backendExplicit        bool
	meetingID, reservation string
	maxDuration            time.Duration
}

// Recordings stop on their own so a forgotten session cannot run overnight.
const defaultMaxDuration = 3 * time.Hour

func config() (paths, error) {
	executable, err := os.Executable()
	if err != nil {
		return paths{}, err
	}
	executable, err = filepath.EvalSymlinks(executable)
	if err != nil {
		return paths{}, err
	}
	home := os.Getenv("TRAILMIX_HOME")
	if home == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return paths{}, err
		}
		home = filepath.Join(base, "TrailMix")
	}
	home, err = filepath.Abs(home)
	if err != nil {
		return paths{}, err
	}
	helper := os.Getenv("TRAILMIX_CAPTURE_HELPER")
	if helper == "" {
		helper = filepath.Join(filepath.Dir(executable), "TrailMixCapture.app", "Contents", "MacOS", "trailmix-capture")
	}
	helper, err = filepath.Abs(helper)
	if err != nil {
		return paths{}, err
	}
	p := paths{home: home, socket: filepath.Join(home, "recorder.sock"), helper: helper, maxDuration: defaultMaxDuration}
	if len(p.socket) >= 104 {
		return paths{}, errors.New("socket path is too long; set TRAILMIX_HOME to a shorter absolute path")
	}
	return p, nil
}

type session struct {
	launchMu     sync.Mutex
	identity     writerIdentity // Immutable for the lifetime of this listener.
	mu           sync.Mutex
	status       status
	stop         chan struct{}
	finished     chan struct{}
	once         sync.Once
	transcriber  *transcription.Runner
	clockUpdated time.Time
	indicator    *indicator
}

func (s *session) snapshot() status {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := s.status // Track maps are replaced, never mutated after publication.
	if s.stopping() && (result.State == "pending" || result.State == "starting" || result.State == "recording") {
		result.State = "stopping"
	}
	result.Warnings = append([]string(nil), s.status.Warnings...)
	if !s.clockUpdated.IsZero() {
		age := time.Since(s.clockUpdated).Seconds()
		result.ClockAgeSeconds = &age
	}
	if s.transcriber != nil {
		state := s.transcriber.Snapshot()
		result.Transcription = &state
	}
	if (result.State == "recording" || result.State == "stopped") && result.ElapsedSeconds >= 3 {
		for _, name := range []string{"microphone", "system"} {
			t := result.Tracks[name]
			if t.Frames == 0 {
				result.Warnings = append(result.Warnings, name+": no audio buffers received")
			} else if result.ElapsedSeconds-t.EndSeconds > 3 {
				result.Warnings = append(result.Warnings, name+": no recent audio buffers; source may be silent or capture may be stalled")
			} else if t.PeakMax == 0 {
				result.Warnings = append(result.Warnings, name+": only silent samples received; check the input/output route and mute settings")
			}
		}
	}
	result.Capture = captureHealthFor(result)
	return result
}

func (s *session) stopRecording() {
	s.launchMu.Lock()
	defer s.launchMu.Unlock()
	s.once.Do(func() { close(s.stop) })
}

func (s *session) durationLimit(maxDuration time.Duration) {
	s.mu.Lock()
	s.status.Warnings = append(s.status.Warnings, fmt.Sprintf("stopped automatically at the %s recording limit", maxDuration))
	s.mu.Unlock()
	s.stopRecording()
}

func serve(p paths, output, mic string) error {
	return serveWithRecordingWriter(p, output, mic, meeting.WriteJSON)
}

func serveWithRecordingWriter(p paths, output, mic string, write func(string, any) error) (result error) {
	// Deferred before the lock so the final status-line update is delivered
	// after other commands can already read the stopped recording.
	indicator := newIndicator(tmuxListener)
	defer indicator.close()
	var guard *os.File
	var err error
	if p.handoff == nil {
		guard, err = lock(p)
		if err != nil {
			return err
		}
	} else {
		syscall.CloseOnExec(4)
		guard = os.NewFile(4, "recorder.lock")
		actual, e := guard.Stat()
		expected, f := os.Stat(filepath.Join(p.home, "recorder.lock"))
		if e != nil || f != nil || !os.SameFile(actual, expected) || syscall.Flock(4, syscall.LOCK_EX|syscall.LOCK_NB) != nil {
			guard.Close()
			return transition
		}
	}
	defer guard.Close()
	id := p.meetingID
	if id == "" {
		id = meeting.NewID()
	}
	s := &session{identity: writerIdentity{id, "w-" + meeting.NewID()}, status: status{State: "pending", MeetingID: id}, stop: make(chan struct{}), finished: make(chan struct{}), indicator: indicator}
	var shutdown func()
	if p.handoff != nil {
		shutdown, err = s.listen(p)
		if err != nil {
			return err
		}
		defer shutdown()
		plan, err := s.plan(p.handoff)
		if err != nil {
			s.mu.Lock()
			s.status.State = "stopped"
			s.status.Warnings = []string{"startup cancelled before capture"}
			s.mu.Unlock()
			return err
		}
		defer func() {
			if p.handoff != nil && result != nil {
				_ = json.NewEncoder(p.handoff).Encode(status{Error: result.Error()})
			}
		}()
		p.backend, p.meetingID, p.reservation, p.transcribe, p.maxDuration = plan.Backend, plan.MeetingID, plan.Reservation, plan.Transcribe, plan.Duration
		output, mic = plan.Output, plan.Microphone
	}
	backend, err := transcriptionBackend(p.backend)
	if err != nil {
		return err
	}
	var prepared *preparation
	if p.reservation != "" {
		if output != "" || !p.transcribe {
			return stateChanged
		}
		prepared, err = p.claimPrepared()
		if err != nil {
			return err
		}
		output = prepared.recordingDir(p.home)
	} else if p.meetingID != "" {
		if !meeting.ValidID(p.meetingID) {
			return errors.New("invalid meeting ID")
		}
		if _, err := os.Lstat(filepath.Join(p.home, "prepared", p.meetingID+".json")); !errors.Is(err, os.ErrNotExist) {
			return errReserved
		}
	}
	if output == "" {
		root := filepath.Join(p.home, "recordings")
		if err := os.MkdirAll(root, 0700); err != nil {
			return err
		}
		if err := meeting.SyncDir(p.home); err != nil {
			return fmt.Errorf("persist recordings directory: %w", err)
		}
		output, err = os.MkdirTemp(root, time.Now().Format("2006-01-02T150405")+"-")
	} else {
		// Never reopen an existing directory, even an empty one.
		err = os.Mkdir(output, 0700)
	}
	if err != nil {
		return fmt.Errorf("create new recording directory: %w", err)
	}
	if err := meeting.SyncDir(filepath.Dir(output)); err != nil {
		return fmt.Errorf("persist new recording directory: %w", err)
	}
	if _, err = meeting.Ensure(output, id); err != nil {
		return err
	}
	initial := status{State: "starting", MeetingID: id, Directory: output, Microphone: mic, StartedAt: time.Now().UTC()}
	if p.meetingID != "" {
		var note meetingNote
		if prepared != nil {
			note, err = p.attachPrepared(*prepared, initial.StartedAt.Local())
		} else {
			note, err = readMeeting(p, p.meetingID)
			if err == nil {
				note.Directory = output
				err = saveMeeting(p, note)
			}
		}
		if err != nil {
			return err
		}
		initial.Note = &note
		if err := meeting.WriteJSON(filepath.Join(p.home, "latest-meeting.json"), note); err != nil {
			return err
		}
	}
	intent := backend.pin(id)
	if err := initializeRecordingWithIntent(&initial, write, intent); err != nil {
		return err
	}
	s.mu.Lock()
	s.status = initial
	s.mu.Unlock()
	if err := saveStatus(p, s.snapshot()); err != nil {
		return err
	}
	s.indicator.publish(s.snapshot())
	if shutdown == nil {
		shutdown, err = s.listen(p)
		if err != nil {
			return err
		}
		defer shutdown()
	} else {
		_ = json.NewEncoder(p.handoff).Encode(s.snapshot())
		p.handoff.Close()
		p.handoff = nil
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)
	go func() {
		select {
		case <-signals:
			s.stopRecording()
		case <-s.finished:
		}
	}()
	limit := time.AfterFunc(p.maxDuration, func() { s.durationLimit(p.maxDuration) })
	defer limit.Stop()
	err = capture(p, s)
	var drain func()
	if s.transcriber != nil {
		drain = func() {
			if finishErr := s.transcriber.Finish(); finishErr != nil {
				s.transcriber.Fail(fmt.Errorf("persist transcription: %w", finishErr))
			}
		}
	}
	err = s.finalize(p, err, drain, saveStatus, exportMeetingTranscript)
	shutdown()
	// Detached recap must never hold up stop or writer release.
	guard.Close()
	if p.meetingID != "" && p.transcribe {
		cfg, configErr := settings.Read()
		var recapErr error
		if configErr != nil {
			recapErr = configErr
		} else if cfg.Recap.Enabled {
			recapErr = enqueueRecap(p, id)
		}
		if recapErr != nil {
			// The detached recorder's stderr is its owner-only launch log.
			// After unlocking, even session.json can have a newer embedded note
			// association from a rename. Never publish the old snapshot again.
			fmt.Fprintln(os.Stderr, "Background recap:", recapErr)
		}
	}
	return err
}

// The caller releases completion waiters only after this entire sequence.
func (s *session) finalize(p paths, err error, drain func(), save func(paths, status) error, export func(paths, string) error) error {
	s.mu.Lock()
	if err != nil {
		s.status.State, s.status.Error = "failed", err.Error()
	} else {
		s.status.State = "stopped"
	}
	// Freeze capture health before transcription drains. A later transcript or
	// persistence error must not replace the recording outcome.
	s.status.Capture = captureHealthFor(s.status)
	s.mu.Unlock()
	_ = save(p, s.snapshot())
	s.indicator.publish(s.snapshot())
	if drain != nil {
		drain()
	}
	if saveErr := save(p, s.snapshot()); saveErr != nil {
		s.mu.Lock()
		s.status.State, s.status.Error = "failed", fmt.Sprintf("persist final status: %v", saveErr)
		s.mu.Unlock()
		err = errors.Join(err, saveErr)
	}
	s.indicator.publish(s.snapshot())
	if s.status.Note != nil && drain != nil {
		if exportErr := export(p, s.status.MeetingID); exportErr != nil {
			s.mu.Lock()
			s.status.Warnings = append(s.status.Warnings, "transcript sidecar: "+exportErr.Error())
			s.mu.Unlock()
			_ = save(p, s.snapshot())
		}
	}

	return err
}

func initializeRecording(s *status, write func(string, any) error) error {
	return initializeRecordingWithIntent(s, write, transcription.OpenAIIntent(s.MeetingID))
}

// Neither capture nor provider startup may run until the marker and initial
// session are durable. A failed pin write is visible but does not discard audio.
func initializeRecordingWithIntent(s *status, write func(string, any) error, intent transcription.Intent) error {
	s.RecordingFormatVersion = transcription.RecordingFormatVersion
	s.TranscriptionPinRequired = true
	marker := map[string]any{
		"meeting_id": s.MeetingID, "recording_format_version": s.RecordingFormatVersion,
		"transcription_pin_required": s.TranscriptionPinRequired,
	}
	if err := write(filepath.Join(s.Directory, transcription.RecordingMarkerFile), marker); err != nil {
		return fmt.Errorf("persist recording format marker: %w", err)
	}
	if err := write(filepath.Join(s.Directory, "session.json"), s); err != nil {
		return fmt.Errorf("persist initial recording session: %w", err)
	}
	if err := write(filepath.Join(s.Directory, transcription.IntentFile), intent); err != nil {
		s.Transcription = transcriptionSetupFailure(intent, fmt.Errorf("persist recording transcription pin: %w", err))
	}
	return nil
}

func transcriptionSetupFailure(pin transcription.Intent, err error) *transcription.Status {
	return &transcription.Status{MeetingID: pin.MeetingID, Backend: pin.Backend, Model: pin.Model, State: "degraded", Tracks: map[string]transcription.TrackStatus{
		"microphone": {State: "degraded", Error: err.Error()}, "system": {State: "degraded", Error: err.Error()},
	}}
}

func capture(p paths, s *session) error {
	backend, err := transcriptionBackend(p.backend)
	if err != nil {
		return err
	}
	return captureWithBackend(p, s, backend)
}

func captureWithBackend(p paths, s *session, backend liveBackend) error {
	if s.stopping() {
		return nil
	}
	current := s.snapshot()
	log, err := os.OpenFile(filepath.Join(current.Directory, "capture.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer log.Close()
	cmd := exec.Command(p.helper, "record", "--output", current.Directory, "--mic", current.Microphone)
	cmd.Env = captureEnvironment()
	if p.transcribe {
		cmd.Args = append(cmd.Args, "--stream", "true")
		if current.Transcription == nil { // A pin write failure already disabled live transcription.
			runner, streamErr := backend.start(current.Directory)
			s.mu.Lock()
			if streamErr != nil {
				s.status.Transcription = transcriptionSetupFailure(backend.pin(current.MeetingID), streamErr)
			} else {
				s.transcriber = runner
			}
			s.mu.Unlock()
		}
	}
	cmd.Stderr = log
	s.launchMu.Lock()
	if s.stopping() {
		s.launchMu.Unlock()
		return nil
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		s.launchMu.Unlock()
		return err
	}
	defer stdin.Close()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		s.launchMu.Unlock()
		return err
	}
	err = cmd.Start()
	s.launchMu.Unlock()
	if err != nil {
		return err
	}
	// Go owns the pipe. If Go crashes, EOF tells the helper to finalize and exit.
	processDone := make(chan struct{})
	stopDone := make(chan struct{})
	go func() {
		defer close(stopDone)
		select {
		case <-s.stop:
			stdin.Close()
			s.mu.Lock()
			s.status.State = "stopping"
			s.mu.Unlock()
			s.indicator.publish(s.snapshot())
			select {
			case <-processDone:
			case <-time.After(10 * time.Second):
				_ = cmd.Process.Kill()
			}
		case <-processDone:
		}
	}()
	var protocolErr error
	stopped := false
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 4096), 1024*1024)
	for scanner.Scan() {
		var e event
		if err := json.Unmarshal(scanner.Bytes(), &e); err != nil {
			protocolErr = fmt.Errorf("invalid capture event: %w", err)
			s.stopRecording()
			break
		}
		s.mu.Lock()
		// Every native clock report carries the association sampled when its
		// origin was created. Receipt of ready/started can be much later.
		if e.Type == "ready" || e.Type == "started" || e.Type == "progress" || e.Type == "stopped" {
			if s.status.CaptureOriginAt == "" {
				s.status.CaptureOriginAt = e.CaptureOriginAt
			}
		}
		switch e.Type {
		case "started":
			s.clockUpdated = time.Now()
			s.status.ElapsedSeconds = e.ElapsedSeconds
			// Native metadata records the selected default, not merely the request.
			var selected struct {
				ID   string `json:"microphone_id"`
				Name string `json:"microphone_name"`
			}
			if data, err := os.ReadFile(filepath.Join(current.Directory, "capture.json")); err == nil && json.Unmarshal(data, &selected) == nil {
				s.status.Microphone, s.status.MicrophoneName = selected.ID, selected.Name
			}
			if s.transcriber != nil {
				s.transcriber.CaptureClock(e.ElapsedSeconds)
			}
			if s.status.State == "starting" && !s.stopping() {
				s.status.State = "recording"
			}
		case "progress", "stopped":
			s.clockUpdated = time.Now()
			s.status.ElapsedSeconds = e.ElapsedSeconds
			if e.Tracks != nil {
				s.status.Tracks = e.Tracks
			}
			stopped = e.Type == "stopped"
		case "error":
			protocolErr = errors.Join(protocolErr, errors.New(e.Error))
			s.status.Error = protocolErr.Error()
		case "transcription_error":
			if s.transcriber != nil {
				s.transcriber.Fail(errors.New(e.Error))
			}
		}
		s.mu.Unlock()
		if s.transcriber != nil {
			if err := s.transcriber.Persist(); err != nil {
				s.transcriber.Fail(fmt.Errorf("persist transcription: %w", err))
			}
		}
		if err := saveStatus(p, s.snapshot()); err != nil {
			protocolErr = fmt.Errorf("persist recording status: %w", err)
			s.stopRecording()
		}
		s.indicator.publish(s.snapshot())
	}
	if err := scanner.Err(); err != nil {
		protocolErr = errors.Join(protocolErr, err)
		s.stopRecording()
	}
	err = cmd.Wait()
	close(processDone)
	<-stopDone
	if protocolErr != nil {
		return protocolErr
	}
	if err != nil {
		return fmt.Errorf("native capture failed: %w; see %s", err, log.Name())
	}
	if !stopped {
		return errors.New("native capture exited without a finalization event")
	}
	return nil
}

func saveStatus(p paths, s status) error {
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	for _, path := range []string{filepath.Join(s.Directory, "session.json"), filepath.Join(p.home, "last.json")} {
		if err := meeting.WriteFile(path, data); err != nil {
			return err
		}
	}
	return nil
}

func captureEnvironment() []string {
	env := os.Environ()
	result := make([]string, 0, len(env))
	for _, entry := range env {
		if !strings.HasPrefix(entry, "OPENAI_API_KEY=") && !strings.HasPrefix(entry, "DEEPGRAM_API_KEY=") {
			result = append(result, entry)
		}
	}
	return result
}
