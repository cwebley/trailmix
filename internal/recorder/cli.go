package recorder

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/cwebley/trailmix/internal/auth"
	"github.com/cwebley/trailmix/internal/cliout"
	"github.com/cwebley/trailmix/internal/settings"
	"github.com/cwebley/trailmix/internal/transcription"
)

const usage = `TrailMix meeting capture, transcription, and notes (macOS 15+)

  trailmix help                         Show command help
  trailmix skill [--json]               Print the agent guide or versioned operation manifest
  trailmix auth                         Enter or replace the saved OpenAI API key
  trailmix auth status                  Show whether a key is saved
  trailmix auth logout                  Remove the saved key
  trailmix auth help                    Show credential help
  trailmix auth deepgram                Enter or replace the saved Deepgram API key
  trailmix auth deepgram status         Show whether a Deepgram key is saved
  trailmix auth deepgram logout         Remove the saved Deepgram key
  trailmix auth deepgram help           Show credential help
  trailmix devices                      List microphone IDs
  trailmix doctor [--json]              Check the installation, permissions, and settings
  trailmix quick                        Record an untitled meeting without opening an editor
                                        Hosted transcription and automatic recap may incur charges
  trailmix start [--meeting ID] [--backend openai|deepgram] [--open|--no-open]  Record a new or prepared meeting
                                        Hosted transcription and automatic recap may incur charges
  trailmix record [--mic ID] [--output DIR] [--transcribe [--backend openai|deepgram]] [--max-duration 3h]  Low-level background capture
  trailmix toggle                       Start a meeting, or stop active capture
  trailmix open                         Open active or most recent meeting notes
  trailmix open --meeting ID            Open one saved note without recording
  trailmix launcher                     Raise the optional macOS picker without recording
                                        Separate actions can prepare, record, open or stop
  trailmix meetings pick                Print full ID only; terminal menu on stderr, cancel exits 1
  trailmix recap show ID [--json]       Print saved Markdown or JSON without generation
  trailmix recap apply ID               Restore in a managed buffer without saving or generating
  trailmix new TITLE [schedule] [--agenda-stdin] [--request-id ID] [--json]  Prepare a local note
  trailmix new TITLE [schedule] [--agenda-stdin] [--request-id ID] --open [--json]  Prepare then Open once
                                        A saved result survives Open failure. Replay skips Open.
  trailmix meetings reschedule ID schedule [--json]  Replace local schedule only
    schedule: --date YYYY-MM-DD|today|tomorrow [--timezone Area/City [--time HH:MM [--duration 45m]]]
  trailmix meetings upcoming [--json]  List upcoming prepared meetings
  trailmix meetings list [--since 7d] [--json]  List saved metadata (local calendar days)
  trailmix meetings show ID [--coverage] [--json]  Inspect saved metadata by full meeting ID
  trailmix usage --meeting ID [--json]  Estimate saved transcription usage without a key
  trailmix usage --since 30d [--json]   Filter by local meeting date, not attempt date
  trailmix title --meeting ID TITLE      Rename a stopped meeting's note and sidecars
  trailmix title --meeting ID --pending  Retry a saved automatic title without generating
  trailmix config [show | set KEY VALUE]  Configure notes, workspace, microphone, recap, and transcription.backend
    workspace.backend tmux|rex          Default tmux. Rex needs a running local 1.0.1 server and Neovim.
    workspace.rex_socket PATH           Absolute override; use '' for the standard socket.
                                        Rex Record may create a background tab. Select it manually.
                                        Rex-only start flags request or suppress tab selection, not editor creation.
                                        Selection is disabled. Select the tab manually.
                                        Open restores the note and prints tab directions.
  trailmix status                       Show active or last recording as JSON
  trailmix status --tmux                Short recording label for a tmux status line
  trailmix status --brief --json        Read observer state without repair or history
  trailmix status --identity            Probe the live writer as JSON
  trailmix stop                         Cancel pending startup or stop and finalize local tracks
  trailmix stop --meeting ID --instance TOKEN [--json]  Request stop of that writer only
  trailmix transcript [--meeting ID | --output DIR] [--json]  Read a meeting's transcript
  trailmix transcript --meeting ID --export [--json]  Write the transcript beside its note
  trailmix ask --meeting ID [--question TEXT]  Ask the configured assistant; otherwise reads JSON stdin
  trailmix answers --meeting ID          Read saved AI answers as JSON
  trailmix recap --meeting ID [--stdin | --latest]  Generate or read a saved meeting recap
  trailmix recap --meeting ID --stdin --auto  Reuse an existing recap or generate once
  trailmix recap --meeting ID --status   Inspect background recap state without generating
  trailmix recap --meeting ID --enqueue  Queue or retry a background recap explicitly
  trailmix recap --meeting ID --cancel   Cancel the current background recap job
  trailmix recap --meeting ID --recover REQUEST_ID  Revalidate a retained response without generation
  trailmix retry [--output DIR]          Retry transcription after stop using the original backend
  trailmix version                      Print the version

For record, --output must be a new directory. The default is under TrailMix's recordings directory.
The first recording may ask for Microphone and Screen & System Audio Recording access.
Transcribed recordings use transcription.backend (OpenAI if unset). Use --backend with start or record --transcribe to override it for one recording.
Credentials use $XDG_CONFIG_HOME/trailmix or ~/.config/trailmix on macOS and Linux.
`

func Run(args []string) error {
	return RunVersion(args, "dev")
}

// RunVersion passes the installed build label through to the agent guide.
func RunVersion(args []string, version string) error {
	if len(args) > 0 && args[0] == "skill" {
		return skillCommand(args[1:], version)
	}
	if len(args) == 0 || args[0] == "help" || args[0] == "--help" || args[0] == "-h" {
		fmt.Print(usage)
		return nil
	}
	if args[0] == "launcher" {
		if len(args) != 1 {
			return errors.New("usage: trailmix launcher")
		}
		return activateLauncher()
	}
	if args[0] == "auth" {
		return auth.Run(args[1:])
	}
	if args[0] == "config" {
		return configCommand(args[1:])
	}
	if args[0] == "meetings" || args[0] == "new" || args[0] == "usage" {
		home := os.Getenv("TRAILMIX_HOME")
		if home == "" {
			base, err := os.UserConfigDir()
			if err != nil {
				return errors.New("history_unavailable")
			}
			home = filepath.Join(base, "TrailMix")
		}
		home, err := filepath.Abs(home)
		if err != nil {
			return errors.New("history_unavailable")
		}
		if args[0] == "usage" {
			return usageCommand(home, args[1:])
		}
		if args[0] == "new" {
			return prepareCommand(home, args[1:], false)
		}
		if len(args) > 1 && args[1] == "reschedule" {
			return prepareCommand(home, args[2:], true)
		}
		if len(args) == 2 && args[1] == "pick" {
			return pickMeeting(home)
		}
		return meetingsCommand(home, args[1:])
	}
	p, err := config()
	if err != nil {
		return err
	}
	if args[0] == "status" && len(args) == 3 && args[1] == "--brief" && args[2] == "--json" {
		return cliout.JSON(readBrief(p, pollDeadline), false)
	}
	if args[0] == "status" && len(args) == 2 && args[1] == "--identity" {
		return controlCommand(p.socket, nil)
	}
	if args[0] == "stop" && len(args) > 1 {
		return controlCommand(p.socket, args[1:])
	}
	// Historical navigation never takes the recorder lifecycle lock.
	if args[0] == "open" && len(args) == 3 && args[1] == "--meeting" {
		return openHistorical(p, args[2])
	}
	if args[0] == "recap" && len(args) > 1 && (args[1] == "show" || args[1] == "apply") {
		return savedRecapCommand(p, args[1:])
	}
	if args[0] == "title" {
		guard, err := lifecycleLock(p)
		if err != nil {
			return err
		}
		defer guard.Close()
	}
	switch args[0] {
	case "recap":
		return runRecap(p, args[1:])
	case "_recap-worker":
		return runRecapWorker(p, args[1:])
	case "_title-worker":
		return runTitleWorker(p, args[1:])
	case "title":
		return titleCommand(p, args[1:])
	case "doctor":
		return doctor(p, args[1:])
	case "ask", "answers":
		return runAnswers(p, args[0], args[1:])
	case "_panel-start":
		return panelStart(p, args[1:])
	case "quick":
		if len(args) != 1 {
			return errors.New("usage: trailmix quick")
		}
		return quick(p, startConsent{})
	case "start":
		flags := flag.NewFlagSet("start", flag.ContinueOnError)
		for name, intent := range map[string]tabIntent{"open": tabOpen, "no-open": tabPreserve} {
			flags.BoolFunc(name, "Rex tab selection", func(value string) error {
				if value != "true" || p.tab != tabDefault {
					return errors.New("choose --open or --no-open once")
				}
				p.tab = intent
				return nil
			})
		}
		flags.Func("meeting", "full prepared meeting ID", func(id string) error {
			if p.meetingID != "" || !validPreparedID(id) {
				return errors.New("invalid_id")
			}
			p.meetingID = id
			return nil
		})
		flags.Func("backend", "transcription backend: openai or deepgram", p.selectBackend)
		if err := flags.Parse(args[1:]); err != nil {
			return err
		}
		if flags.NArg() != 0 {
			return errors.New("usage: trailmix start [--meeting ID] [--backend openai|deepgram] [--open|--no-open]")
		}
		if p.tab != tabDefault {
			// Check before beginStart can create recorder state. Preflight checks again.
			if _, err := planWorkspace(p); err != nil {
				return err
			}
		}
		if p.meetingID != "" {
			return startPrepared(p, startConsent{})
		}
		return workspace(p, "start")
	case "toggle", "open":
		if len(args) != 1 {
			return fmt.Errorf("usage: trailmix %s", args[0])
		}
		return workspace(p, args[0])
	case "devices":
		if len(args) != 1 {
			return errors.New("usage: trailmix devices")
		}
		return devicesCommand(p)
	case "_reserve":
		if len(args) != 2 {
			return transition
		}
		return serveReserved(p, args[1])
	case "record", "_record":
		return recordCommand(p, args)
	case "transcript", "retry":
		return transcriptCommand(p, args)
	case "status", "stop":
		return statusCommand(p, args)
	default:
		return fmt.Errorf("unknown command %q; see trailmix help", args[0])
	}
}

// devicesCommand re-prints the helper's device list as versioned CLI output.
// A helper failure is an ordinary error, not a JSON document on stdout.
func devicesCommand(p paths) error {
	cmd := exec.Command(p.helper, "devices")
	cmd.Env = captureEnvironment()
	cmd.Stderr = os.Stderr
	data, runErr := cmd.Output()
	var result map[string]json.RawMessage
	if err := json.Unmarshal(data, &result); err != nil {
		if runErr != nil {
			return fmt.Errorf("capture helper: %w", runErr)
		}
		return errors.New("capture helper returned an invalid device list")
	}
	if runErr != nil {
		var failure event
		if json.Unmarshal(data, &failure) == nil && failure.Error != "" {
			return errors.New(failure.Error)
		}
		return fmt.Errorf("capture helper: %w", runErr)
	}
	return cliout.JSON(result, true)
}

// recordCommand starts low-level capture, or serves it as the detached recorder.
func recordCommand(p paths, args []string) error {
	var err error
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	mic := flags.String("mic", "", "microphone unique ID; defaults to the system input selected at start")
	output := flags.String("output", "", "new recording directory")
	transcribe := flags.Bool("transcribe", false, "stream both tracks to hosted transcription")
	backend := flags.String("backend", "", "transcription backend: openai or deepgram; requires --transcribe")
	flags.DurationVar(&p.maxDuration, "max-duration", defaultMaxDuration, "stop automatically after this long")
	if args[0] == "_record" {
		flags.StringVar(&p.meetingID, "meeting-id", "", "internal meeting association")
		flags.StringVar(&p.reservation, "reservation", "", "prepared start digest")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	p.transcribe = *transcribe
	var micProvided, backendProvided bool
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "mic":
			micProvided = true
		case "backend":
			backendProvided = true
		}
	})
	if backendProvided {
		if !p.transcribe {
			return errors.New("--backend requires --transcribe")
		}
		if err := p.selectBackend(*backend); err != nil {
			return err
		}
	}
	if p.maxDuration <= 0 {
		return errors.New("--max-duration must be positive")
	}
	if *output != "" {
		*output, err = filepath.Abs(*output)
		if err != nil {
			return err
		}
	}
	if args[0] == "_record" {
		return serve(p, *output, *mic)
	}
	a, current, err := beginStart(p, false)
	if err != nil {
		return err
	}
	if a == nil {
		if p.backendExplicit {
			return errors.New("cannot select --backend while a recording is active; stop it first")
		}
		return printStatus(current)
	}
	defer a.Close()
	preferences, err := settings.Read()
	if err != nil {
		return err
	}
	if _, err := os.Stat(p.helper); err != nil {
		return fmt.Errorf("capture helper not found; run make build: %w", err)
	}
	if !micProvided {
		*mic = preferences.Microphone
	}
	if p.transcribe && !p.backendExplicit {
		p.backend = preferences.Transcription.Backend
	}
	s, err := a.launch(p, *output, *mic)
	if err != nil {
		return err
	}
	return printStatus(s)
}

// transcriptCommand reads a transcript or retries transcription of a stopped recording.
func transcriptCommand(p paths, args []string) error {
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	output := flags.String("output", "", "recording directory; defaults to current or last")
	var meetingID string
	var asJSON bool
	var export bool
	if args[0] == "transcript" {
		flags.StringVar(&meetingID, "meeting", "", "read the transcript associated with this meeting ID")
		flags.BoolVar(&asJSON, "json", false, "return a structured transcript snapshot")
		flags.BoolVar(&export, "export", false, "write a transcript Markdown file alongside the associated note")
	}
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	meetingProvided := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "meeting" {
			meetingProvided = true
		}
	})
	if meetingProvided {
		if *output != "" {
			return errors.New("choose --meeting or --output, not both")
		}
		note, err := readMeeting(p, meetingID)
		if err != nil {
			return fmt.Errorf("resolve meeting transcript: %w", err)
		}
		if !filepath.IsAbs(note.Directory) {
			return errors.New("meeting has no associated recording directory")
		}
		*output = note.Directory
	}
	if export && !meetingProvided {
		return errors.New("--export requires --meeting")
	}
	if *output == "" {
		s, err := request(p.socket, "status")
		if unavailable(err) {
			s, err = lastStatus(p)
		}
		if err != nil {
			return err
		}
		if s.Directory == "" {
			return errors.New("no recording available")
		}
		*output = s.Directory
	}
	if args[0] == "retry" {
		// Reserve the short interval before capture.lock is acquired, just as
		// launch does. A recap snapshot must not steal this target's native
		// guard after retry has acquired the global recorder lock.
		workspace, err := lifecycleLock(p)
		if err != nil {
			return err
		}
		defer workspace.Close()
		// Keep the recorder lock for the whole retry so capture cannot restart
		// while this command is reading its queues.
		guard, err := lock(p)
		if err != nil {
			return errors.New("stop the active recorder before retrying transcription")
		}
		defer guard.Close()
		ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer cancel()
		nativeGuard, err := os.OpenFile(filepath.Join(*output, "capture.lock"), os.O_RDWR, 0600)
		if err != nil {
			return fmt.Errorf("capture lock unavailable: %w", err)
		}
		defer nativeGuard.Close()
		if err := syscall.Flock(int(nativeGuard.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
			return errors.New("native capture is still finalizing; retry shortly")
		}
		workspace.Close() // Native guard now excludes recap; do not hold this through provider work.
		keys := transcription.RetryKeys{OpenAI: auth.APIKey, Deepgram: auth.DeepgramAPIKey}
		state, err := transcription.Retry(ctx, *output, keys, func(ctx context.Context) error {
			fmt.Fprintln(os.Stderr, "Retry will retranscribe both saved audio tracks from the beginning. The provider may charge for the full replay. Ctrl-C cancels.")
			prepare := exec.CommandContext(ctx, p.helper, "prepare-stream", "--output", *output)
			prepare.Env = captureEnvironment()
			// Repair output is progress. Stdout carries only the final state.
			prepare.Stdout, prepare.Stderr = os.Stderr, os.Stderr
			if err := prepare.Run(); err != nil {
				return fmt.Errorf("prepare transcription audio: %w", err)
			}
			return nil
		})
		if state.MeetingID == "" {
			return err
		}
		if _, readErr := readMeeting(p, state.MeetingID); readErr == nil {
			if exportErr := exportMeetingTranscript(p, state.MeetingID); exportErr != nil {
				fmt.Fprintln(os.Stderr, "Transcript export:", exportErr)
			}
		}
		_ = cliout.JSON(state, false)
		return err
	}
	snapshot, err := readTranscript(*output, meetingID)
	if err != nil {
		return err
	}
	if export {
		note, err := readMeeting(p, meetingID)
		if err != nil {
			return err
		}
		path, err := exportTranscript(p, note)
		if err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "Transcript exported to", path)
	}
	if asJSON {
		return cliout.JSON(struct {
			transcriptSnapshot
			Display healthDisplay         `json:"health_display"`
			Replay  *transcription.Status `json:"published_transcription,omitempty"`
		}{snapshot, snapshot.health(), snapshot.replay}, false)
	}
	passages, state := snapshot.Passages, snapshot.presentationStatus()
	fmt.Printf("Transcription: %s (%s)\n", state.State, state.Model)
	display := displayCoverage(snapshot.Capture, state).Display
	fmt.Println(display.Summary)
	fmt.Print(snapshot.displayCaptureSummary())
	for _, detail := range display.Details {
		fmt.Println(detail)
	}
	shown := false
	for _, passage := range passages {
		if strings.TrimSpace(passage.Text) == "" {
			continue
		}
		shown = true
		fmt.Printf("[%.2f–%.2f %s] %s\n  %s\n", passage.Start, passage.End, passage.Track, passage.Text, passage.ID)
	}
	if !shown {
		fmt.Println(noFinalizedTranscriptText)
	}
	for _, name := range []string{"microphone", "system"} {
		t := state.Tracks[name]
		if t.Error != "" {
			fmt.Printf("%s: %s\n", name, t.Error)
		}
		for _, text := range t.Provisional {
			fmt.Printf("[provisional %s] %s\n", name, text)
		}
	}
	return nil
}

// statusCommand reports, or stops, the active or most recent recording.
func statusCommand(p paths, args []string) error {
	if len(args) == 2 && args[0] == "status" && args[1] == "--tmux" {
		// Runs from a tmux status line; it must stay fast and never fail loudly.
		s, err := request(p.socket, "status")
		if unavailable(err) {
			s, err = lastStatus(p)
		}
		if errors.Is(err, errRecorderTransition) {
			fmt.Println() // Startup/shutdown is not evidence that the flag is stale.
			return nil
		}
		if err != nil {
			s = status{}
		}
		label := tmuxStatus(s)
		if label == "" {
			// A crashed recorder cannot clear its flag; clear it here.
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			_ = tmuxListener(ctx, s)
			cancel()
		}
		fmt.Println(label)
		return nil
	}
	if len(args) != 1 {
		return fmt.Errorf("usage: trailmix %s", args[0])
	}
	s, err := request(p.socket, args[0])
	if args[0] == "stop" && ((err != nil && !unavailable(err)) || err == nil && s.State != "stopped" && s.State != "failed") {
		return transition
	}
	fromDisk := false
	if err != nil {
		if !unavailable(err) {
			return err
		}
		s, err = lastStatus(p)
		fromDisk = true
		if args[0] == "stop" && errors.Is(err, errRecorderTransition) {
			return transition
		}
		if err != nil {
			return err
		}
	}
	if fromDisk {
		if _, latest, readErr := transcription.Read(s.Directory); readErr == nil {
			if s.State == "interrupted" {
				latest.State = "interrupted"
			}
			s.Transcription = preferTranscriptionStatus(s.Transcription, &latest)
		}
	}
	return printStatus(s)
}

func printStatus(s status) error {
	if err := cliout.JSON(s, true); err != nil {
		return err
	}
	if s.Error != "" {
		return errors.New(s.Error)
	}
	return nil
}
