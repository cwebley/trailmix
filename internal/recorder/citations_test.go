package recorder

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/cwebley/trailmix/internal/transcription"
)

func TestCitationDiagnostics(t *testing.T) {
	snapshot := transcriptSnapshot{Passages: []transcription.Passage{
		{Range: transcription.Range{ID: "microphone-000036653280", Start: 763.718, End: 766.538}, Text: "The cutoff is Tuesday."},
		{Range: transcription.Range{ID: "system-000036813120"}, Text: "The owner will check the export."},
		{Range: transcription.Range{ID: "system-000036805920"}, Text: " \t"},
	}}
	for _, tc := range []struct {
		version int
		output  string
		want    string
	}{
		{legacyCitations, "The cutoff is Tuesday. [[passage:microphone-000036763520]] The owner will check the export. [[passage:system-000036813120]]", `citation "microphone-000036763520" was not supplied`},
		{legacyCitations, "[[passage:system-000036805920]]", "refers to ineligible finalized evidence"},
		{aliasCitationsV1, "[[passage:P001]][[passage:PRIVATE_TEXT]]", "was not supplied"},
		{aliasCitationsV1, "[[passage:P001]][[passage:PRIVATE_TEXT\n", "malformed citation tokens (1)"},
		{aliasCitationsV1, "[[passage:system-000036813120]]", "was not supplied"},
	} {
		got, err := newCitationEvidence(snapshot, tc.version).render(tc.output)
		if got != "" || err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "PRIVATE_TEXT") {
			t.Errorf("expected no output and a safe %q diagnosis, got %q, %v", tc.want, got, err)
		}
	}
}

func TestAskCitationsUseFrozenEvidenceWhenTranscriptGrows(t *testing.T) {
	p, note := recapTestFixture(t)
	started, release := filepath.Join(p.home, "started"), filepath.Join(p.home, "release")
	recapTestRunner(t, p, "Friday is tentative. [[passage:P002]]", "touch '"+started+"'\nwhile [ ! -f '"+release+"' ]; do sleep 0.02; done", 10)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct {
		view answersView
		err  error
	}
	done := make(chan result, 1)
	go func() {
		view, err := ask(ctx, p, note, askInput{Question: "Was Friday confirmed?", Selection: "Friday is tentative.", SelectionSource: "transcript", SelectionPassageIDs: []string{"system-1"}})
		done <- result{view, err}
	}()
	recapTestAwait(t, started)
	// A newly finalized passage can sort before already finalized passages,
	// e.g. when the other audio track is catching up.
	late := transcription.Passage{Range: transcription.Range{ID: "system-late", Track: "system", Start: 0, End: 1}, MeetingID: note.ID, Text: "Late arrival not supplied to the model."}
	if err := meeting.WriteJSON(filepath.Join(note.Directory, "transcription", late.ID+".passage.json"), late); err != nil {
		t.Fatal(err)
	}
	current, err := readTranscript(note.Directory, note.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := newCitationEvidence(current, aliasCitationsV1).byStableID["system-1"]; got != "P003" {
		t.Fatalf("late passage did not shift the current alias: %q", got)
	}
	recapTestWrite(t, release, "", 0600)
	got := <-done
	if got.err != nil {
		t.Fatal(got.err)
	}
	link := "[01:02](trailmix://meetings/" + note.ID + "/passages/system-1)"
	if !strings.Contains(got.view.Markdown, "Source: "+link) || !strings.Contains(got.view.Markdown, "Friday is tentative. "+link) {
		t.Fatalf("selection or answer no longer links to the original passage: %s", got.view.Markdown)
	}
	prompt := string(readTitleTest(t, filepath.Join(note.Directory, "answers", got.view.AnswerID, "prompt.txt")))
	if !strings.Contains(prompt, `"selection_passage_ids":["P002"]`) || strings.Contains(prompt, late.Text) {
		t.Fatalf("expected original prompt evidence: %s", prompt)
	}
}
