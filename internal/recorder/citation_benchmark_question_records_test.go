package recorder

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

func benchmarkQuestionID(i int) string { return fmt.Sprintf("q%d", i+1) }

func questionRecordPrompts(t *testing.T, prompt string, f citationBenchmarkFixture) [2]string {
	t.Helper()
	header, context, ok := strings.Cut(questionPartsPrompt(t, prompt), benchmarkContextMarker)
	if !ok || !strings.HasSuffix(context, "}") || len(f.questions) == 0 {
		t.Fatal("question-record comparison needs meeting context and a question inventory")
	}
	var inventory []struct {
		ID   string `json:"id"`
		Text string `json:"text"`
	}
	for i, q := range f.questions {
		inventory = append(inventory, struct {
			ID   string `json:"id"`
			Text string `json:"text"`
		}{benchmarkQuestionID(i), q.Written})
	}
	data, err := json.Marshal(inventory)
	if err != nil {
		t.Fatal(err)
	}
	context = strings.TrimSuffix(context, "}") + `,"notes_question_inventory":` + string(data) + "}"
	shared := `
The notes_question_inventory lists the user's questions. Account for each ID once, including
compound questions. Preserve what the user still needs to know or decide. Do not repeat fully
settled questions in follow-up. A brief reference to a settled part is okay only if needed to
phrase a remaining question; keep any meeting facts in the cited answer instead.`
	const markdownSchema = `Return ONLY one JSON object with exactly these required string fields: suggested_title, summary,
observations, questions_to_follow_up, my_commitments. Each section is Markdown body text, without
headings.`
	const recordSchema = `Return ONLY one JSON object with exactly these fields: suggested_title, summary, observations,
my_commitments, agent_suggestions, question_records. The first five fields are strings. Section
strings are Markdown body text without headings. question_records is an array of objects, each
with exactly question_id (string), settled (array), and still_open (array of strings).`
	if strings.Count(header, markdownSchema) != 1 {
		t.Fatal("recap schema changed; check question-record comparison")
	}
	const recordOutput = `
For each inventory ID, emit exactly one question_records object. Each settled item has exactly
text (single line, no citation tokens) and refs (nonempty array of supporting short IDs).
Each still_open item is a single line containing only the remaining question without a label or
citation. Use [] for a part that doesn't apply. Leave optional agent suggestions in agent_suggestions
with their usual labels, or use an empty string. Do not emit a questions_to_follow_up field.
These records implement the placement rules above: the app renders settled items under Observations
and still_open items under Questions to follow up with the User question label. Do not duplicate
the question answers or remaining questions in the free-text fields just to account for them.
Use normal inline citation tokens for other meeting facts in the free-text fields.`
	return [2]string{
		header + shared + benchmarkContextMarker + context,
		strings.Replace(header, markdownSchema, recordSchema, 1) + shared + recordOutput + benchmarkContextMarker + context,
	}
}

func questionRecordsAsRecap(text string, expected int) (string, error) {
	var response struct {
		Title        *string `json:"suggested_title"`
		Summary      *string `json:"summary"`
		Observations *string `json:"observations"`
		Commitments  *string `json:"my_commitments"`
		Suggestions  *string `json:"agent_suggestions"`
		Questions    []struct {
			ID      string `json:"question_id"`
			Settled []struct {
				Text string   `json:"text"`
				Refs []string `json:"refs"`
			} `json:"settled"`
			Open []string `json:"still_open"`
		} `json:"question_records"`
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&response); err != nil {
		return "", fmt.Errorf("invalid question records: %w", err)
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return "", fmt.Errorf("invalid question records: extra content after object")
	}
	if response.Title == nil || response.Summary == nil || response.Observations == nil || response.Commitments == nil || response.Suggestions == nil {
		return "", fmt.Errorf("invalid question records: missing required string field")
	}
	ids := make(map[string]bool, expected)
	for i := range expected {
		ids[benchmarkQuestionID(i)] = false
	}
	var issues []error
	if response.Questions == nil {
		issues = append(issues, fmt.Errorf("missing question_records array"))
	}
	var settled, open []string
	isLine := func(line string) bool {
		return strings.TrimSpace(line) != "" && !strings.ContainsAny(line, "\r\n") && !strings.Contains(line, citationPrefix)
	}
	for _, q := range response.Questions {
		seen, exists := ids[q.ID]
		if !exists || seen {
			issues = append(issues, fmt.Errorf("unexpected or repeated question_id %q", q.ID))
		} else {
			ids[q.ID] = true
		}
		if q.Settled == nil || q.Open == nil || len(q.Settled)+len(q.Open) == 0 {
			issues = append(issues, fmt.Errorf("%s: supply both part arrays with at least one item between them", q.ID))
		}
		for _, answer := range q.Settled {
			if !isLine(answer.Text) || len(answer.Refs) == 0 {
				issues = append(issues, fmt.Errorf("%s: settled part needs single-line text and refs", q.ID))
			}
			line := "- " + answer.Text
			for _, ref := range answer.Refs {
				if !passageID.MatchString(ref) {
					issues = append(issues, fmt.Errorf("%s: malformed ref", q.ID))
					ref = "<malformed>"
				}
				line += " " + citationPrefix + ref + "]]"
			}
			settled = append(settled, line)
		}
		for _, question := range q.Open {
			if !isLine(question) {
				issues = append(issues, fmt.Errorf("%s: open part needs single-line text without citation tokens", q.ID))
			}
			open = append(open, "- User question: "+question)
		}
	}
	for i := range expected {
		id := benchmarkQuestionID(i)
		if !ids[id] {
			issues = append(issues, fmt.Errorf("missing question_id %q", id))
		}
	}
	followUp := strings.TrimSpace(strings.Join(open, "\n") + "\n\n" + *response.Suggestions)
	if followUp == "" {
		followUp = "No open user questions."
	}
	converted, err := json.Marshal(map[string]string{
		"suggested_title":        *response.Title,
		"summary":                *response.Summary,
		"observations":           strings.TrimSpace(*response.Observations + "\n\n" + strings.Join(settled, "\n")),
		"questions_to_follow_up": followUp,
		"my_commitments":         *response.Commitments,
	})
	return string(converted), errors.Join(append(issues, err)...)
}

func TestCitationBenchmarkQuestionRecords(t *testing.T) {
	for _, f := range questionRecordFixtures() {
		e := newCitationEvidence(f.snapshot, aliasCitationsV1)
		prompts := questionRecordPrompts(t, f.prompt(t, e, aliasCitationsV1), f)
		_, controlContext, _ := strings.Cut(prompts[0], benchmarkContextMarker)
		_, candidateContext, _ := strings.Cut(prompts[1], benchmarkContextMarker)
		if controlContext != candidateContext || !json.Valid([]byte(controlContext)) || !strings.Contains(controlContext, `"notes_question_inventory":`) {
			t.Fatalf("%s: expected valid, identical context with inventory", f.name)
		}
	}
	f := questionRecordFixtures()[0]
	e := newCitationEvidence(f.snapshot, aliasCitationsV1)
	stable := f.questions[0].Settled.Support[0][0]
	ref := e.byStableID[stable]
	q1 := fmt.Sprintf(`{"question_id":"q1","settled":[{"text":"Uma will make the badges.","refs":[%q]}],"still_open":["When do the badges need to be ready?"]}`, ref)
	q2 := `{"question_id":"q2","settled":[],"still_open":["Where should we pick up the badges?"]}`
	wrap := func(records string) string {
		return `{"suggested_title":"Badge preparation","summary":"Badge planning","observations":"Notes only.","my_commitments":"None.","agent_suggestions":"","question_records":[` + records + `]}`
	}
	converted, err := questionRecordsAsRecap(wrap(q1+","+q2), 2)
	if err != nil {
		t.Fatal(err)
	}
	_, rendered, err := renderRecap(converted, f.snapshot, e)
	if err != nil || !strings.Contains(rendered, "/passages/"+stable) || !strings.Contains(rendered, "User question: When do the badges need to be ready?") {
		t.Fatalf("expected label and stable link, got %q: %v", rendered, err)
	}
	for _, records := range []string{q1, q1 + "," + q1, q1 + "," + strings.Replace(q2, `"q2"`, `"q99"`, 1), strings.Replace(q1, `"refs":["`+ref+`"]`, `"refs":[]`, 1) + "," + q2, q1 + "," + strings.Replace(q2, `"settled":[]`, `"settled":null`, 1), q1 + "," + strings.Replace(q2, `"Where should we pick up the badges?"`, `""`, 1)} {
		if _, err := questionRecordsAsRecap(wrap(records), 2); err == nil {
			t.Fatalf("accepted invalid records: %s", records)
		}
	}
}
