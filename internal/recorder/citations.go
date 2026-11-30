package recorder

import (
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/cwebley/trailmix/internal/transcription"
)

const (
	legacyCitations  = 0 // Retained requests written before citation versions.
	aliasCitationsV1 = 1
)

const citationPrefix = "[[passage:"

var citationToken = regexp.MustCompile(`\[\[passage:([a-zA-Z0-9_-]+)\]\]`)
var passageID = regexp.MustCompile(`^[a-zA-Z0-9_-]+$`)

// Don't echo arbitrary model text in status or CLI errors. Only show short
// aliases or IDs that look like capture offsets.
var diagnosticReference = regexp.MustCompile(`^(P[0-9]{3,9}|(microphone|system)(-whisper|-deepgram)?-[0-9]{1,18})$`)

func citationError(reason, ref string) error {
	if diagnosticReference.MatchString(ref) {
		return fmt.Errorf("assistant citation %q %s", ref, reason)
	}
	return fmt.Errorf("assistant citation %s (see retained runner output for the reference)", reason)
}

func citablePassage(p transcription.Passage) bool {
	return passageID.MatchString(p.ID) && strings.TrimSpace(p.Text) != ""
}

type citationEvidence struct {
	meetingID   string
	passages    []transcription.Passage // Copies with model-facing IDs, in prompt order.
	byReference map[string]transcription.Passage
	byStableID  map[string]string
}

func newCitationEvidence(snapshot transcriptSnapshot, version int) citationEvidence {
	e := citationEvidence{
		meetingID:   snapshot.MeetingID,
		passages:    make([]transcription.Passage, 0, len(snapshot.Passages)),
		byReference: make(map[string]transcription.Passage, len(snapshot.Passages)),
		byStableID:  make(map[string]string, len(snapshot.Passages)),
	}
	for _, p := range snapshot.Passages {
		if !citablePassage(p) {
			if version == legacyCitations {
				e.byReference[p.ID] = p // Diagnose legacy tokens for excluded passages.
			}
			continue
		}
		ref := p.ID
		if version == aliasCitationsV1 {
			// V1 numbers citable passages in the retained snapshot's slice order,
			// starting at P001. Keep this rule unchanged for offline recovery.
			ref = fmt.Sprintf("P%03d", len(e.passages)+1)
		}
		e.byReference[ref] = p
		e.byStableID[p.ID] = ref
		p.ID = ref
		e.passages = append(e.passages, p)
	}
	return e
}

func (e citationEvidence) link(p transcription.Passage) string {
	return fmt.Sprintf("[%s](trailmix://meetings/%s/passages/%s)", timestamp(p.Start), e.meetingID, p.ID)
}

func (e citationEvidence) render(text string) (string, error) {
	if strings.Contains(text, "trailmix://") || strings.Contains(text, "<!-- trailmix:") {
		return "", errors.New("assistant returned reserved links or metadata instead of citation tokens")
	}
	var invalid error
	count := 0
	answer := citationToken.ReplaceAllStringFunc(text, func(token string) string {
		count++
		if invalid != nil {
			return token
		}
		ref := token[len(citationPrefix) : len(token)-2]
		p, ok := e.byReference[ref]
		if !ok {
			invalid = citationError("was not supplied in this request", ref)
			return token
		}
		if !citablePassage(p) {
			invalid = citationError("refers to ineligible finalized evidence", ref)
			return token
		}
		return e.link(p)
	})
	if malformed := strings.Count(text, citationPrefix) - count; malformed > 0 {
		return "", fmt.Errorf("assistant returned malformed citation tokens (%d); expected [[passage:ID]]", malformed)
	}
	if invalid != nil {
		return "", invalid
	}
	if count == 0 {
		answer += "\n\n_No transcript evidence cited._"
	}
	return answer, nil
}
