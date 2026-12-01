package recorder

import (
	"strings"
	"testing"
)

// Keep the current schema and citation syntax. Change only how answered and
// unanswered questions are placed so the comparison doesn't test a new parser.
func openQuestionsPrompt(t *testing.T, prompt string) string {
	t.Helper()
	header, context, ok := strings.Cut(prompt, benchmarkContextMarker)
	if !ok {
		t.Fatal("recap prompt has no context marker")
	}
	const current = `questions_to_follow_up and label them User question. Label any new questions Agent suggestion;
never imply the user asked an agent suggestion. Note which user questions were already answered
and cite the answers rather than listing them as open. Do not invent work.`
	const variant = `questions_to_follow_up and label them User question. Use that section only for questions that are
still open and brief labels, with no meeting facts, partial answers, or transcript citations there.
For a partially answered question, keep only the unresolved part in that section. Report the
answered part in summary or observations with its transcript citation. Put fully answered user
questions and their cited answers there too, not in questions_to_follow_up. If the answer is already
covered there, do not repeat it. Keep notes-only questions separate from cited findings. Label any
new questions Agent suggestion; never imply the user asked them. Do not invent work.`
	if strings.Count(header, current) != 1 {
		t.Fatal("recap instructions changed; check the open-question variant")
	}
	return strings.Replace(header, current, variant, 1) + benchmarkContextMarker + context
}

func TestCitationBenchmarkOpenQuestions(t *testing.T) {
	for _, f := range citationBenchmarkFixtures() {
		if !isRecapBenchmark(f.name) {
			continue
		}
		e := newCitationEvidence(f.snapshot, aliasCitationsV1)
		short := f.prompt(t, e, aliasCitationsV1)
		focused := openQuestionsPrompt(t, short)
		_, shortContext, _ := strings.Cut(short, benchmarkContextMarker)
		_, focusedContext, _ := strings.Cut(focused, benchmarkContextMarker)
		if short == focused || shortContext != focusedContext {
			t.Fatalf("%s: the open-question variant must change only instructions", f.name)
		}
	}
}
