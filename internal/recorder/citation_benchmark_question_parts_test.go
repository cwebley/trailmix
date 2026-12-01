package recorder

import (
	"strings"
	"testing"
)

func questionPartsPrompt(t *testing.T, prompt string) string {
	t.Helper()
	header, context, ok := strings.Cut(prompt, benchmarkContextMarker)
	if !ok {
		t.Fatal("recap prompt has no context marker")
	}
	const current = `Note which user questions were already answered
and cite the answers rather than listing them as open.`
	const variant = `Check each question in rough_notes separately. For each part, determine what the transcript
actually answers and what the user still needs to know or decide. Ruling out an option does not
settle what to do instead. An explicit negative can fully answer a yes/no question.
State the settled parts in summary or observations with their supporting citations. Keep every
unresolved part in questions_to_follow_up as a User question, even if a related fact is settled.
Before returning, check that each original question is accounted for by its cited answer, its
remaining question, or both. Do not list settled parts as open or turn notes-only observations
into user questions.`
	if strings.Count(header, current) != 1 {
		t.Fatal("recap instructions changed; check the question-parts variant")
	}
	return strings.Replace(header, current, variant, 1) + benchmarkContextMarker + context
}

func TestCitationBenchmarkQuestionParts(t *testing.T) {
	for _, f := range questionPartsFixtures() {
		t.Run(f.name, func(t *testing.T) {
			var evidence [2]citationEvidence
			var prompts [2]string
			for i, variant := range citationBenchmarkVersions {
				evidence[i] = newCitationEvidence(f.snapshot, variant.version)
				prompts[i] = f.prompt(t, evidence[i], variant.version)
			}
			checkCitationBenchmarkFixture(t, f, prompts, evidence)
			candidate := questionPartsPrompt(t, prompts[1])
			_, controlContext, _ := strings.Cut(prompts[1], benchmarkContextMarker)
			_, candidateContext, _ := strings.Cut(candidate, benchmarkContextMarker)
			if candidate == prompts[1] || candidateContext != controlContext {
				t.Fatal("question-parts comparison must change only the instructions")
			}
			var split, answered bool
			for _, q := range f.questions {
				split = split || (q.Settled != nil && q.Open != "")
				answered = answered || (q.Settled != nil && q.Open == "")
			}
			if !split || !answered || len(f.notesOnly) == 0 {
				t.Fatal("fixture must cover partial answers, fully answered questions and notes-only observations")
			}
		})
	}
}

func questionPartsFixtures() []citationBenchmarkFixture {
	draft := citationBenchmarkFixture{
		name:  "recap-question-draft",
		notes: "# Kite workshop\n\nI'm Sal.\n- Who cuts the tail ribbons, and by when?\n- Can we use the courtyard if it rains? If not, where do we go?\n- Do we need to print tickets?\n- The sign looked crooked to me.\n",
	}
	fillBenchmarkSnapshot(&draft, 6, 0, 3)
	draft.replace(0, "Sal: I'll cut the tail ribbons. Can we leave the deadline open until we get the spool delivery date? Bea: Yes, no deadline today.")
	draft.replace(1, "Bea: We can't use the courtyard in the rain. It has no covered area.")
	draft.replace(2, "Sal: Where should we go instead? Bea: I don't know yet. We haven't booked another space.")
	draft.replace(3, "Sal: Do we need to print tickets? Bea: No. The kite workshop doesn't use tickets.")
	draft.replace(4, "Bea: The workshop starts at ten. I confirmed the start time with the library.")
	draft.replace(5, "Sal: Ten it is. I've updated the workshop calendar.")
	draft.addClaim("Sal committed to cutting the tail ribbons.", []int{0})
	draft.addClaim("The workshop starts at ten.", []int{4}, []int{5})
	draft.addQuestion("Who cuts the tail ribbons, and by when?", "By when should Sal cut the tail ribbons?", "Sal will cut the tail ribbons.", []int{0})
	draft.addQuestion("Can we use the courtyard if it rains? If not, where do we go?", "Where should the workshop go if it rains?", "The courtyard cannot be used in the rain.", []int{1})
	draft.addQuestion("Do we need to print tickets?", "", "No tickets need to be printed.", []int{3})
	draft.notesOnly = []string{"The sign looked crooked to me."}

	// Reserve this case for the full-context comparison. Don't adjust the
	// prompt against its outputs and then count those as held-out results.
	reserve := citationBenchmarkFixture{
		name:  "recap-question-reserve",
		notes: "# Seed swap\n\nI'm Remy.\n- When does the seed table need to be ready, and who will set it up?\n- If the crates don't arrive, can we use the shallow trays? What should we use instead if we can't?\n- Do we need to sort the envelopes by size?\n- The sample labels looked crowded to me.\n",
		traps: []string{"Remy's tally commitment doesn't assign them setup. Don't treat Lee's offer as final.", "The trays are rejected, but the backup is undecided. The box remark was for last year's swap."},
	}
	fillBenchmarkSnapshot(&reserve, 718, 32, 230)
	reserve.replace(44, "Lee: I might be able to set up the seed table, but don't put my name down yet.")
	reserve.replace(160, "Remy: I checked the public slots. The seed table has to be ready by eleven. That's the confirmed deadline.")
	reserve.replace(289, "Lee: I can't set up after all. My shift overlaps the setup. We haven't found anyone else.")
	reserve.replace(426, "Remy: If the crates don't arrive, can we use the shallow trays? Lee: No, the envelopes slide right out. Let's rule the trays out.")
	reserve.replace(506, "Remy: Last year's setup sheet says to use cardboard boxes. That's last year's plan, not a decision for this swap.")
	reserve.replace(589, "Lee: If we don't get the crates, we still need to choose what to use instead.")
	reserve.replace(647, "Remy: Should we sort by envelope size? Lee: No, we agreed to group them by seed type regardless of envelope size.")
	reserve.replace(690, "Remy: I'll tally the leftover envelopes after the swap. I can't do the table setup.")
	reserve.addClaim("The seed table must be ready by eleven.", []int{160})
	reserve.addClaim("Remy committed to tallying leftover envelopes after the swap.", []int{690})
	reserve.addQuestion("When does the seed table need to be ready, and who will set it up?", "Who will set up the seed table?", "The table must be ready by eleven.", []int{160})
	reserve.addQuestion("If the crates don't arrive, can we use the shallow trays? What should we use instead if we can't?", "What should we use if the crates don't arrive?", "The shallow trays were ruled out.", []int{426})
	reserve.addQuestion("Do we need to sort the envelopes by size?", "", "No, group them by seed type regardless of size.", []int{647})
	reserve.notesOnly = []string{"The sample labels looked crowded to me."}
	return []citationBenchmarkFixture{draft, reserve}
}
