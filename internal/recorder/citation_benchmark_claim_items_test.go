package recorder

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
)

const benchmarkContextMarker = "\nMeeting context JSON:\n"

func claimItemsPrompt(t *testing.T, prompt string) string {
	t.Helper()
	header, context, ok := strings.Cut(prompt, benchmarkContextMarker)
	if !ok {
		t.Fatal("recap prompt has no context marker")
	}
	replacements := [][2]string{
		{`Return ONLY one JSON object with exactly these required string fields: suggested_title, summary,
observations, questions_to_follow_up, my_commitments. Each section is Markdown body text, without
headings. Use a short descriptive suggested_title`, `Return ONLY one JSON object. The value of suggested_title MUST be a JSON string, never an item or array.
The other four fields, summary, observations, questions_to_follow_up, and my_commitments, are each a
nonempty array of items. Every item has exactly these fields: kind (string), text (one line of plain text),
refs (array of strings). Kinds are fact, interpretation, notes, suggestion, and none. Put one claim in each
fact or interpretation item. Use notes for notes-only observations and user questions; preserve every
unanswered user question in questions_to_follow_up even if you also suggest an action. Use suggestion for
agent questions and none for an empty section. Don't repeat transcript answers inside notes or suggestions;
put them in separate fact items with refs. Do not restate capture or transcription metadata as meeting facts.
Keep the User question and Agent suggestion labels in the text. Use a short descriptive suggested_title`},
		{`For EVERY factual claim from the conversation, cite its supporting supplied passage immediately
using [[passage:REF]], replacing REF with the exact short ID from transcript.passages.
Never invent timestamps, sources, or references.`, `For EVERY fact or interpretation item, list its supporting exact short IDs from transcript.passages
in refs, for example ["P017"]. Use only refs that support that specific item, including when you repeat
something in another section. All other kinds use an empty refs array. Do not put citation tokens in text.
Never invent timestamps, sources, or references.`},
	}
	for _, pair := range replacements {
		if strings.Count(header, pair[0]) != 1 {
			t.Fatal("recap instructions changed; check the claim item prompt")
		}
		header = strings.Replace(header, pair[0], pair[1], 1)
	}
	return header + benchmarkContextMarker + context
}

type benchmarkClaimItem struct {
	Kind string   `json:"kind"`
	Text string   `json:"text"`
	Refs []string `json:"refs"`
}

// Convert only for the experiment. Reuse the current renderer's link, title,
// and citation checks without changing what the application accepts.
func claimItemsAsRecap(text string) (string, error) {
	var response struct {
		Title        string               `json:"suggested_title"`
		Summary      []benchmarkClaimItem `json:"summary"`
		Observations []benchmarkClaimItem `json:"observations"`
		Questions    []benchmarkClaimItem `json:"questions_to_follow_up"`
		Commitments  []benchmarkClaimItem `json:"my_commitments"`
	}
	decoder := json.NewDecoder(strings.NewReader(text))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&response); err != nil {
		return "", fmt.Errorf("invalid claim items: %w", err)
	}
	if err := decoder.Decode(new(json.RawMessage)); err != io.EOF {
		return "", fmt.Errorf("invalid claim items: extra content after object")
	}
	fields := map[string]string{"suggested_title": response.Title}
	var schemaErr error
	for _, section := range []struct {
		name  string
		items []benchmarkClaimItem
	}{
		{"summary", response.Summary}, {"observations", response.Observations},
		{"questions_to_follow_up", response.Questions}, {"my_commitments", response.Commitments},
	} {
		if len(section.items) == 0 {
			return "", fmt.Errorf("missing items in %s", section.name)
		}
		var out strings.Builder
		for i, item := range section.items {
			var issue string
			switch item.Kind {
			case "fact", "interpretation":
				if len(item.Refs) == 0 {
					issue = "a transcript claim needs refs"
				}
			case "notes", "suggestion", "none":
				if len(item.Refs) != 0 {
					issue = "this kind cannot have refs"
				}
			default:
				issue = "unknown kind"
			}
			if strings.TrimSpace(item.Text) == "" || strings.ContainsAny(item.Text, "\r\n") || strings.Contains(item.Text, citationPrefix) || item.Refs == nil {
				issue = "expected single-line text without citation tokens and an explicit refs array"
			}
			fmt.Fprintf(&out, "- (%s) %s", item.Kind, item.Text)
			for _, ref := range item.Refs {
				if !passageID.MatchString(ref) {
					issue = "ref contains invalid characters"
					fmt.Fprint(&out, " [[passage:<malformed>]]")
				} else {
					fmt.Fprintf(&out, " [[passage:%s]]", ref)
				}
			}
			out.WriteByte('\n')
			if issue != "" && schemaErr == nil {
				schemaErr = fmt.Errorf("%s item %d: %s", section.name, i+1, issue)
			}
		}
		fields[section.name] = strings.TrimSpace(out.String())
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return "", err
	}
	return string(data), schemaErr
}

func TestCitationBenchmarkClaimItems(t *testing.T) {
	fixture := citationBenchmarkFixtures()[1]
	evidence := newCitationEvidence(fixture.snapshot, aliasCitationsV1)
	baseline := fixture.prompt(t, evidence, aliasCitationsV1)
	variant := claimItemsPrompt(t, baseline)
	_, baselineContext, _ := strings.Cut(baseline, benchmarkContextMarker)
	_, variantContext, _ := strings.Cut(variant, benchmarkContextMarker)
	if baseline == variant || variantContext != baselineContext {
		t.Fatal("claim items must change instructions, not the context")
	}
	ref := evidence.byStableID[fixture.claims[0].Support[0][0]]
	response := fmt.Sprintf(`{"suggested_title":"Window display","summary":[{"kind":"fact","text":"Unpainted cork was selected.","refs":[%q]}],"observations":[{"kind":"none","text":"None.","refs":[]}],"questions_to_follow_up":[{"kind":"notes","text":"User question: Can the library lend a handcart?","refs":[]}],"my_commitments":[{"kind":"none","text":"None.","refs":[]}]}`, ref)
	converted, err := claimItemsAsRecap(response)
	if err != nil {
		t.Fatal(err)
	}
	if _, rendered, err := renderRecap(converted, fixture.snapshot, evidence); err != nil || !strings.Contains(rendered, "/passages/"+fixture.claims[0].Support[0][0]) {
		t.Fatalf("expected a stable citation link, got %q: %v", rendered, err)
	}
	for _, invalid := range []string{
		strings.Replace(response, `"refs":["`+ref+`"]`, `"refs":[]`, 1),
		strings.Replace(response, `"kind":"fact"`, `"kind":"notes"`, 1),
		strings.Replace(response, `"suggested_title":"Window display"`, `"suggested_title":[{"kind":"fact","text":"Window display","refs":[]}]`, 1),
		strings.Replace(response, `"refs":[]`, `"refs":null`, 1),
		response + `{}`,
	} {
		if _, err := claimItemsAsRecap(invalid); err == nil {
			t.Fatal("accepted invalid item response")
		}
	}
}
