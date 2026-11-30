package recorder

import (
	"errors"
	"fmt"

	"github.com/cwebley/trailmix/internal/auth"
	"github.com/cwebley/trailmix/internal/settings"
	"github.com/cwebley/trailmix/internal/transcription"
)

const deepgramBackend = settings.BackendDeepgram

func (p *paths) selectBackend(name string) error {
	if err := (settings.Transcription{Backend: name}).Validate(); err != nil {
		return errors.New("--backend must be openai or deepgram")
	}
	p.backend, p.backendExplicit = name, true
	return nil
}

// Recording selection is separate from capture, evidence and retry. A future
// local backend can supply an asset check and starter without a credential.
type liveBackend struct {
	label string
	fix   string
	check func() (bool, error)
	pin   func(string) transcription.Intent
	start func(string) (*transcription.Runner, error)
}

func hostedBackend(label, fix string, key func() (string, error), pin func(string) transcription.Intent,
	start func(string, func() (string, error)) (*transcription.Runner, error)) liveBackend {
	return liveBackend{
		label: label, fix: fix, pin: pin,
		check: func() (bool, error) {
			value, err := key()
			return value != "", err
		},
		start: func(dir string) (*transcription.Runner, error) { return start(dir, key) },
	}
}

func transcriptionBackend(name string) (liveBackend, error) {
	switch name {
	case "", settings.BackendOpenAI:
		return hostedBackend("OpenAI key", "trailmix auth", auth.APIKey, transcription.OpenAIIntent, transcription.Start), nil
	case deepgramBackend:
		return hostedBackend("Deepgram key", "trailmix auth deepgram", auth.DeepgramAPIKey, transcription.DeepgramIntent, transcription.StartDeepgram), nil
	default:
		return liveBackend{}, fmt.Errorf("unsupported transcription backend %q", name)
	}
}

func configCommand(args []string) error {
	if len(args) == 3 && args[0] == "set" && args[1] == "transcription.backend" {
		name := args[2]
		if err := (settings.Transcription{Backend: name}).Validate(); err != nil {
			return err
		}
		backend, err := transcriptionBackend(name)
		if err != nil {
			return err
		}
		if ready, err := backend.check(); err != nil || !ready {
			return fmt.Errorf("%s is not configured; run %s before setting this default", backend.label, backend.fix)
		}
	}
	return settings.Run(args)
}
