package transcription

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/cwebley/trailmix/internal/meeting"
)

const (
	RecordingFormatVersion      = 2
	RecordingMarkerFile         = "recording-format.json"
	IntentFile                  = "transcription-pin.json"
	segmentationVersion         = 1
	deepgramSegmentationVersion = 2
)

// Intent pins the supported OpenAI wire policy, including automatic language
// detection. This is recording metadata, not a provider selection setting.
type Intent struct {
	Version             int    `json:"version"`
	MeetingID           string `json:"meeting_id"`
	Backend             string `json:"backend"`
	Model               string `json:"model"`
	SegmentationVersion int    `json:"segmentation_version"`
}

func OpenAIIntent(id string) Intent {
	return Intent{Version: 1, MeetingID: id, Backend: "openai", Model: Model, SegmentationVersion: segmentationVersion}
}

// DeepgramIntent selects the Nova streaming final-span policy for new captures.
func DeepgramIntent(id string) Intent {
	return Intent{Version: 1, MeetingID: id, Backend: "deepgram", Model: DeepgramModel, SegmentationVersion: deepgramSegmentationVersion}
}

type recordingFormat struct {
	MeetingID                string `json:"meeting_id"`
	RecordingFormatVersion   int    `json:"recording_format_version"`
	TranscriptionPinRequired bool   `json:"transcription_pin_required"`
}

type transcriptionMetadata struct {
	ID                  string `json:"id"`
	SegmentationVersion int    `json:"segmentation_version"`
}

type metadata map[string]json.RawMessage

// readMetadata returns nil only for an absent file. Unlike unmarshalling into
// a struct, it cannot silently accept duplicate keys, case aliases or null objects.
func readMetadata(dir, name string) (metadata, error) {
	path := filepath.Join(dir, name)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", name)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	invalid := fmt.Errorf("invalid %s", name)
	if !utf8.Valid(data) || !json.Valid(data) {
		return nil, invalid
	}
	d := json.NewDecoder(bytes.NewReader(data))
	if tok, _ := d.Token(); tok != json.Delim('{') {
		return nil, invalid
	}
	obj := make(metadata)
	for d.More() {
		tok, err := d.Token()
		key, ok := tok.(string)
		if err != nil || !ok || key != strings.ToLower(key) || obj[key] != nil {
			return nil, invalid
		}
		var value json.RawMessage
		if err := d.Decode(&value); err != nil {
			return nil, invalid
		}
		obj[key] = value
	}
	return obj, nil
}

func (m metadata) field(name string, dest any) bool {
	v := m[name]
	return v != nil && !bytes.Equal(v, []byte("null")) && json.Unmarshal(v, dest) == nil
}

func (m metadata) format(id string) bool {
	var f recordingFormat
	return m.field("meeting_id", &f.MeetingID) && f.MeetingID == id &&
		m.field("recording_format_version", &f.RecordingFormatVersion) && f.RecordingFormatVersion == RecordingFormatVersion &&
		m.field("transcription_pin_required", &f.TranscriptionPinRequired) && f.TranscriptionPinRequired
}

// inspectIntent is read-only. A non-nil result with legacy=true has positive
// historical proof but still needs a durable pin before it can be used.
func inspectIntent(dir string, allowLegacy bool) (pin Intent, legacy bool, err error) {
	session, err := readMetadata(dir, "session.json")
	if err != nil {
		return Intent{}, false, err
	}
	var id, state, directory string
	var started time.Time
	if !session.field("meeting_id", &id) || !meeting.ValidID(id) ||
		!session.field("state", &state) || !session.field("directory", &directory) || strings.TrimSpace(directory) == "" ||
		!session.field("started_at", &started) || started.IsZero() {
		return Intent{}, false, errors.New("missing or invalid recording session")
	}
	switch state {
	case "starting", "recording", "stopping", "stopped", "failed":
	default:
		return Intent{}, false, errors.New("invalid recording session state")
	}

	identity, err := readMetadata(dir, "meeting.json")
	if err != nil {
		return Intent{}, false, err
	}
	var storedID string
	if identity != nil && (len(identity) != 1 || !identity.field("id", &storedID) || storedID != id) {
		return Intent{}, false, errors.New("invalid or conflicting recording identity")
	}
	transcript, err := readMetadata(dir, filepath.Join("transcription", "meeting.json"))
	if err != nil {
		return Intent{}, false, err
	}
	var tm transcriptionMetadata
	if transcript != nil && (len(transcript) != 2 || !transcript.field("id", &tm.ID) || tm.ID != id ||
		!transcript.field("segmentation_version", &tm.SegmentationVersion) ||
		(tm.SegmentationVersion != segmentationVersion && tm.SegmentationVersion != deepgramSegmentationVersion)) {
		return Intent{}, false, errors.New("invalid, conflicting or unsupported transcription metadata")
	}
	if identity == nil && transcript == nil {
		return Intent{}, false, errors.New("missing persisted meeting identity")
	}

	marker, err := readMetadata(dir, RecordingMarkerFile)
	if err != nil {
		return Intent{}, false, err
	}
	isV2 := marker != nil || session["recording_format_version"] != nil || session["transcription_pin_required"] != nil
	if isV2 && (identity == nil || len(marker) != 3 || !marker.format(id) || !session.format(id)) {
		return Intent{}, false, errors.New("missing, conflicting or unsupported recording format metadata")
	}
	if !isV2 && (!allowLegacy || tm.SegmentationVersion == deepgramSegmentationVersion) {
		return Intent{}, false, errors.New("live transcription requires a version 2 recording")
	}

	obj, err := readMetadata(dir, IntentFile)
	if err != nil {
		return Intent{}, false, err
	}
	if obj == nil && !isV2 {
		return OpenAIIntent(id), true, nil
	}
	if len(obj) != 5 || !obj.field("version", &pin.Version) || !obj.field("meeting_id", &pin.MeetingID) ||
		!obj.field("backend", &pin.Backend) || !obj.field("model", &pin.Model) ||
		!obj.field("segmentation_version", &pin.SegmentationVersion) ||
		(pin != OpenAIIntent(id) && (!isV2 || pin != DeepgramIntent(id))) ||
		(transcript != nil && tm.SegmentationVersion != pin.SegmentationVersion) {
		return Intent{}, false, errors.New("missing, conflicting or unsupported transcription pin")
	}
	if allowLegacy && pin.Backend == "deepgram" {
		return Intent{}, false, errors.New("retry is not supported for Deepgram recordings yet; original audio retained")
	}
	return pin, false, nil
}

// admitIntent checks before creating the writer lock, then checks again under
// it. The caller must keep the lock through preparation and runner shutdown.
func admitIntent(dir string, retry bool, write func(string, any) error) (Intent, *os.File, error) {
	pin, guard, err := lockIntent(dir, retry, write)
	if err != nil {
		return Intent{}, nil, fmt.Errorf("cannot resolve recording transcription intent: %w", err)
	}
	return pin, guard, nil
}

func lockIntent(dir string, retry bool, write func(string, any) error) (Intent, *os.File, error) {
	if _, _, err := inspectIntent(dir, retry); err != nil {
		return Intent{}, nil, err
	}
	guard, err := lockWriter(dir)
	if err != nil {
		return Intent{}, nil, err
	}
	pin, legacy, err := inspectIntent(dir, retry)
	if err == nil {
		if legacy {
			err = write(filepath.Join(dir, IntentFile), pin)
		} else {
			// A prior attempt may have renamed the pin but failed directory
			// sync. Confirm the entry is durable before using it.
			err = meeting.SyncDir(dir)
		}
	}
	if err != nil {
		guard.Close()
		return Intent{}, nil, err
	}
	return pin, guard, nil
}
