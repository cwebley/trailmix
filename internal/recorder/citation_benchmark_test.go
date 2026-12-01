package recorder

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/assistant"
	"github.com/cwebley/trailmix/internal/settings"
)

var (
	citationBenchmarkOut             = flag.String("citation-out", "", "new directory for synthetic citation benchmark artifacts")
	citationBenchmarkModel           = flag.String("citation-model", "", "explicit OpenCode provider/model; omit to stay offline")
	citationBenchmarkTrials          = flag.Int("citation-trials", 0, "hosted trials per fixture and citation format")
	citationBenchmarkFixtureName     = flag.String("citation-fixture", "", "optional fixture name; see docs/features/citation-benchmark.md")
	citationBenchmarkClaimItems      = flag.Bool("citation-claim-items", false, "compare current short citations to claim items on recap fixtures")
	citationBenchmarkOpenQuestions   = flag.Bool("citation-open-questions", false, "compare current short citations to an open-questions-only prompt on recap fixtures")
	citationBenchmarkQuestionParts   = flag.Bool("citation-question-parts", false, "compare the shipped recap prompt to a per-question check for settled and open parts")
	citationBenchmarkQuestionRecords = flag.Bool("citation-question-records", false, "compare Markdown follow-up to validated question records on fresh synthetic fixtures")
)

var citationBenchmarkVersions = []struct {
	name    string
	version int
}{
	{"long", legacyCitations}, {"short", aliasCitationsV1},
}

func isRecapBenchmark(name string) bool {
	return name == "recap" || strings.HasPrefix(name, "recap-")
}

func (f citationBenchmarkFixture) prompt(t *testing.T, e citationEvidence, version int) string {
	t.Helper()
	var prompt string
	var err error
	var current, baseline string
	switch {
	case f.name == "ask":
		prompt, err = questionPrompt(askInput{Question: f.question, Notes: &f.notes}, f.snapshot, e)
		current = "[[passage:REF]], replacing REF with the exact short ID from finalized_passages. Multiple citations are allowed."
		baseline = "[[passage:EXACT_PASSAGE_ID]]. Use only IDs supplied below. Multiple supporting citations are allowed."
	case isRecapBenchmark(f.name):
		prompt, err = recapPrompt(recapInput{Notes: &f.notes}, f.snapshot, e)
		current = "using [[passage:REF]], replacing REF with the exact short ID from transcript.passages.\nNever invent timestamps, sources, or references."
		baseline = "using [[passage:EXACT_PASSAGE_ID]]. Use only the supplied IDs, never invent timestamps or sources."
	default:
		t.Fatalf("unknown fixture %q", f.name)
	}
	if err != nil {
		t.Fatal(err)
	}
	if version == legacyCitations {
		// Use the citation instructions from 63b524f. With no selections or
		// historical anchors, its context JSON has the same shape as today.
		if strings.Count(prompt, current) != 1 {
			t.Fatalf("%s: citation instructions changed; check baseline parity", f.name)
		}
		prompt = strings.Replace(prompt, current, baseline, 1)
	}
	return prompt
}

type citationTrial struct {
	Fixture            string   `json:"fixture"`
	Format             string   `json:"format"`
	Trial              int      `json:"trial"`
	PromptBytes        int      `json:"prompt_bytes"`
	ElapsedMS          int64    `json:"elapsed_ms"`
	RunnerError        string   `json:"runner_error,omitempty"`
	ValidationError    string   `json:"validation_error,omitempty"`
	ValidOccurrences   int      `json:"valid_occurrences"`
	UnknownOccurrences int      `json:"unknown_occurrences"`
	MalformedPrefixes  int      `json:"malformed_prefixes"`
	FollowUpPrefixes   *int     `json:"follow_up_citation_prefixes,omitempty"`
	UniqueStableIDs    []string `json:"unique_stable_ids"`
	// Citation presence is a triage hint only; it does not measure whether
	// the matching claim was stated or whether the reference was attached to it.
	NoKeyIDsFor []string `json:"no_complete_key_support_set_for,omitempty"`
}

func citationTrialText(text string, row *citationTrial) string {
	if !isRecapBenchmark(row.Fixture) {
		return text
	}
	// Audit the decoded text the validator sees, including escaped tokens.
	keys := []string{"suggested_title", "summary", "observations", "questions_to_follow_up", "my_commitments"}
	fields, err := recapStrings([]byte(text), keys...)
	if err != nil {
		return text // Keep unparseable output available for inspection.
	}
	followUpPrefixes := strings.Count(fields["questions_to_follow_up"], citationPrefix)
	row.FollowUpPrefixes = &followUpPrefixes
	var out strings.Builder
	for _, key := range keys {
		fmt.Fprintf(&out, "## %s\n\n%s\n\n", key, fields[key])
	}
	return out.String()
}

func scoreCitationTrial(text string, e citationEvidence, claims []benchmarkClaim, row *citationTrial) string {
	text = citationTrialText(text, row)
	seen := map[string]bool{}
	row.MalformedPrefixes = strings.Count(text, citationPrefix)
	// Keep the original response untouched. The normalized copy is for
	// review, including any usable refs in a response the app would reject.
	normalized := citationToken.ReplaceAllStringFunc(text, func(token string) string {
		row.MalformedPrefixes--
		ref := token[len(citationPrefix) : len(token)-2]
		p, ok := e.byReference[ref]
		if !ok || !citablePassage(p) {
			row.UnknownOccurrences++
			return "[INVALID REF: " + ref + "]"
		}
		row.ValidOccurrences++
		if !seen[p.ID] {
			seen[p.ID] = true
			row.UniqueStableIDs = append(row.UniqueStableIDs, p.ID)
		}
		return citationPrefix + p.ID + "]]"
	})
	for _, claim := range claims {
		found := slices.ContainsFunc(claim.Support, func(set []string) bool {
			for _, id := range set {
				if !seen[id] {
					return false
				}
			}
			return true
		})
		if !found {
			row.NoKeyIDsFor = append(row.NoKeyIDsFor, claim.Claim)
		}
	}
	return normalized
}

func TestCitationBenchmark(t *testing.T) {
	out, model, trials := *citationBenchmarkOut, *citationBenchmarkModel, *citationBenchmarkTrials
	fixtures := citationBenchmarkFixtures()
	if *citationBenchmarkQuestionParts {
		fixtures = append(fixtures, questionPartsFixtures()...)
	}
	if *citationBenchmarkQuestionRecords {
		fixtures = questionRecordFixtures()
	}
	if name := *citationBenchmarkFixtureName; name != "" {
		i := slices.IndexFunc(fixtures, func(f citationBenchmarkFixture) bool { return f.name == name })
		if i < 0 {
			t.Fatalf("unknown citation fixture %q", name)
		}
		fixtures = fixtures[i : i+1]
	}
	formats := [2]string{"long", "short"}
	var recapVariant func(*testing.T, string) string
	comparisons := 0
	for _, enabled := range []bool{*citationBenchmarkClaimItems, *citationBenchmarkOpenQuestions, *citationBenchmarkQuestionParts, *citationBenchmarkQuestionRecords} {
		if enabled {
			comparisons++
		}
	}
	if comparisons > 1 {
		t.Fatal("choose only one recap comparison")
	}
	switch {
	case *citationBenchmarkQuestionRecords:
		formats = [2]string{"inventory-markdown", "question-records"}
	case *citationBenchmarkQuestionParts:
		formats = [2]string{"short", "question-parts"}
		recapVariant = questionPartsPrompt
	case *citationBenchmarkClaimItems:
		formats = [2]string{"short", "claim-items"}
		recapVariant = claimItemsPrompt
	case *citationBenchmarkOpenQuestions:
		formats = [2]string{"short", "open-questions"}
		recapVariant = openQuestionsPrompt
	}
	if recapVariant != nil {
		fixtures = slices.DeleteFunc(fixtures, func(f citationBenchmarkFixture) bool { return !isRecapBenchmark(f.name) })
		if len(fixtures) == 0 {
			t.Fatal("this comparison requires a recap fixture")
		}
	}
	if model != "" {
		provider, id, ok := strings.Cut(model, "/")
		if out == "" || !ok || provider == "" || id == "" || strings.ContainsAny(model, " \t\n") || trials < 1 || trials > 10 {
			t.Fatal("hosted runs require -citation-out, -citation-model provider/model and -citation-trials 1..10")
		}
	} else if trials != 0 {
		t.Fatal("-citation-trials requires -citation-model")
	}
	if out != "" {
		if err := os.Mkdir(out, 0700); err != nil {
			t.Fatalf("create new benchmark output directory: %v", err)
		}
	}
	cfg := settings.Assistant{
		// Let the production runner probe for --standalone; older builds reject it.
		Command: []string{"opencode", "run", "--format", "json", "--agent", "trailmix-ask", "--model", model},
		Format:  "opencode-json", TimeoutSeconds: 180,
	}
	if model != "" {
		if _, err := assistant.Resolve(cfg); err != nil {
			t.Fatal(err)
		}
		writeCitationBenchmarkJSON(t, filepath.Join(out, "run.json"), struct {
			Runner   settings.Assistant `json:"runner"`
			Trials   int                `json:"trials_per_fixture_format"`
			Fixtures []string           `json:"fixtures"`
			Formats  [2]string          `json:"formats"`
			Started  time.Time          `json:"started_at"`
		}{cfg, trials, benchmarkFixtureNames(fixtures), formats, time.Now().UTC()})
	}
	var rows []citationTrial
	for _, f := range fixtures {
		var prompts [2]string
		var evidence [2]citationEvidence
		dir := filepath.Join(out, f.name)
		if out != "" {
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			writeCitationBenchmarkJSON(t, filepath.Join(dir, "transcript.json"), f.snapshot)
			writeCitationBenchmarkJSON(t, filepath.Join(dir, "answer-key.json"), struct {
				Claims    []benchmarkClaim    `json:"expected_claims"`
				Traps     []string            `json:"review_notes"`
				Questions []benchmarkQuestion `json:"user_questions,omitempty"`
				NotesOnly []string            `json:"notes_only_observations,omitempty"`
			}{f.claims, f.traps, f.questions, f.notesOnly})
		}
		for i, variant := range citationBenchmarkVersions {
			evidence[i] = newCitationEvidence(f.snapshot, variant.version)
			prompts[i] = f.prompt(t, evidence[i], variant.version)
		}
		checkCitationBenchmarkFixture(t, f, prompts, evidence)
		if *citationBenchmarkQuestionRecords {
			prompts = questionRecordPrompts(t, prompts[1], f)
			evidence[0] = evidence[1]
			t.Logf("%s: %d inventory-markdown / %d question-records prompt bytes", f.name, len(prompts[0]), len(prompts[1]))
		} else if recapVariant != nil {
			prompts = [2]string{prompts[1], recapVariant(t, prompts[1])}
			evidence[0] = evidence[1]
			t.Logf("%s: %d short / %d %s prompt bytes", f.name, len(prompts[0]), len(prompts[1]), formats[1])
		}
		if out != "" {
			for i, format := range formats {
				writeCitationBenchmarkFile(t, filepath.Join(dir, format+".prompt.txt"), []byte(prompts[i]))
			}
		}
		for trial := 1; trial <= trials; trial++ {
			// Alternate which prompt goes first to avoid confounding variant
			// with position in the run. No retries or app writers are used.
			for j := range formats {
				i := (trial - 1 + j) % len(formats)
				format := formats[i]
				prefix := filepath.Join(dir, fmt.Sprintf("%s-%02d", format, trial))
				work := t.TempDir() // No answer key, settings or meeting artifacts in the runner's cwd.
				start := time.Now()
				result, err := assistant.Run(t.Context(), cfg, work, prompts[i])
				row := citationTrial{Fixture: f.name, Format: format, Trial: trial, PromptBytes: len(prompts[i]), ElapsedMS: time.Since(start).Milliseconds()}
				writeCitationBenchmarkJSON(t, prefix+".runner.json", result)
				if err != nil {
					row.RunnerError = err.Error()
				} else {
					reviewText := result.Text
					var converted string
					switch format {
					case "claim-items":
						converted, err = claimItemsAsRecap(result.Text)
					case "question-records":
						converted, err = questionRecordsAsRecap(result.Text, len(f.questions))
					}
					if converted != "" {
						reviewText = converted
					}
					if err == nil {
						if isRecapBenchmark(f.name) {
							_, _, err = renderRecap(reviewText, f.snapshot, evidence[i])
						} else {
							_, err = evidence[i].render(reviewText)
						}
					}
					if err != nil {
						row.ValidationError = err.Error()
					}
					normalized := scoreCitationTrial(reviewText, evidence[i], f.claims, &row)
					writeCitationBenchmarkFile(t, prefix+".review.txt", []byte(normalized))
				}
				rows = append(rows, row)
				writeCitationBenchmarkJSON(t, filepath.Join(out, "results.json"), rows)
			}
		}
	}
}

func benchmarkFixtureNames(fixtures []citationBenchmarkFixture) []string {
	names := make([]string, 0, len(fixtures))
	for _, f := range fixtures {
		names = append(names, f.name)
	}
	return names
}

func checkCitationBenchmarkFixture(t *testing.T, f citationBenchmarkFixture, prompts [2]string, evidence [2]citationEvidence) {
	t.Helper()
	total, citable, targetBytes, recovered := 603, 515, 87239, 0
	if isRecapBenchmark(f.name) {
		total, citable, targetBytes, recovered = 718, 686, 397679, 488
	}
	if f.name == "recap-question-draft" || f.name == "recap-records-badges" {
		total, citable, targetBytes, recovered = 6, 6, 0, 3
	}
	if len(f.snapshot.Passages) != total || len(evidence[0].passages) != citable || len(evidence[1].passages) != citable {
		t.Fatalf("%s: unintended fixture size", f.name)
	}
	var tail int
	for i, passage := range evidence[0].passages {
		short := evidence[1].passages[i]
		resolved := evidence[1].byReference[short.ID]
		short.ID = resolved.ID
		if short.ID != passage.ID || short.Text != passage.Text || short.Range != passage.Range || evidence[0].byStableID[passage.ID] != passage.ID {
			t.Fatalf("%s: stable ID mismatch at index %d", f.name, i)
		}
		if strings.Contains(passage.ID, "-whisper-") {
			tail++
		}
	}
	outOfBand := targetBytes > 0 && (len(prompts[0]) < targetBytes*9/10 || len(prompts[0]) > targetBytes*11/10)
	if tail != recovered || outOfBand || len(prompts[1]) >= len(prompts[0]) {
		t.Fatalf("%s: unintended tail/prompt size: %d recovered, %d/%d bytes", f.name, tail, len(prompts[0]), len(prompts[1]))
	}
	checkSupport := func(claim benchmarkClaim) {
		if len(claim.Support) == 0 {
			t.Fatalf("%s: no evidence keyed for %q", f.name, claim.Claim)
		}
		for _, set := range claim.Support {
			if len(set) == 0 {
				t.Fatalf("%s: empty support set for %q", f.name, claim.Claim)
			}
			for _, id := range set {
				if !citablePassage(evidence[0].byReference[id]) {
					t.Fatalf("%s: uncitable key evidence %s", f.name, id)
				}
			}
		}
	}
	for _, claim := range f.claims {
		checkSupport(claim)
	}
	for _, q := range f.questions {
		if q.Written == "" || !strings.Contains(f.notes, q.Written) || (q.Settled == nil && q.Open == "") {
			t.Fatalf("%s: invalid question key %+v", f.name, q)
		}
		if q.Settled != nil {
			checkSupport(*q.Settled)
		}
	}
	for _, observation := range f.notesOnly {
		if observation == "" || !strings.Contains(f.notes, observation) {
			t.Fatalf("%s: observation not in notes: %q", f.name, observation)
		}
	}
	t.Logf("%s: %d/%d citable, %d recovered; %d long / %d short prompt bytes", f.name, citable, total, recovered, len(prompts[0]), len(prompts[1]))
}

func TestCitationBenchmarkScoring(t *testing.T) {
	f := citationBenchmarkFixtures()[1]
	opening := f.claims[2]
	id := opening.Support[1][0] // Accept the alternative corroborating passage.
	for _, variant := range citationBenchmarkVersions {
		evidence := newCitationEvidence(f.snapshot, variant.version)
		ref := evidence.byStableID[id]
		text := fmt.Sprintf(`{"suggested_title":"Display","summary":"Monday. \u005b[passage:%s]][[passage:%s]] [[passage:absent]] [[passage:bad ref]]","observations":"None","questions_to_follow_up":"None","my_commitments":"None"}`, ref, ref)
		row := citationTrial{Fixture: f.name}
		normalized := scoreCitationTrial(text, evidence, f.claims, &row)
		if strings.Count(normalized, "[[passage:"+id+"]]") != 2 || row.ValidOccurrences != 2 || row.UnknownOccurrences != 1 || row.MalformedPrefixes != 1 || !slices.Equal(row.UniqueStableIDs, []string{id}) || len(row.NoKeyIDsFor) != len(f.claims)-1 || slices.Contains(row.NoKeyIDsFor, opening.Claim) {
			t.Errorf("%s: unexpected scores: %+v\n%s", variant.name, row, normalized)
		}
	}
}

func writeCitationBenchmarkJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	writeCitationBenchmarkFile(t, path, append(data, '\n'))
}

func writeCitationBenchmarkFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}
