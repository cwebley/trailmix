package recorder

import (
	"fmt"
	"strings"
	"time"

	"github.com/cwebley/trailmix/internal/transcription"
)

// The answer key describes meaning, not exact phrases. Each support set is
// sufficient on its own; within a set, all listed passages are needed.
type benchmarkClaim struct {
	Claim   string     `json:"claim"`
	Support [][]string `json:"any_support_set"`
}

type citationBenchmarkFixture struct {
	name      string
	question  string
	notes     string
	snapshot  transcriptSnapshot
	claims    []benchmarkClaim
	traps     []string
	questions []benchmarkQuestion
	notesOnly []string
}

// Review each part independently. A supported answer does not excuse dropping
// the remaining question, and preserving the question does not supply the answer.
type benchmarkQuestion struct {
	Written string          `json:"written_in_notes"`
	Settled *benchmarkClaim `json:"settled,omitempty"`
	Open    string          `json:"still_open,omitempty"`
}

func (f *citationBenchmarkFixture) addQuestion(written, open, settled string, alternatives ...[]int) {
	q := benchmarkQuestion{Written: written, Open: open}
	if settled != "" {
		claim := f.claimWithSupport(settled, alternatives...)
		q.Settled = &claim
	}
	f.questions = append(f.questions, q)
}

func citationBenchmarkFixtures() []citationBenchmarkFixture {
	ask := citationBenchmarkFixture{
		name: "ask", question: "Which day did we actually confirm for the lantern bench test, and what are the two prerequisites and their owners?",
		notes: "# Lantern bench test\n\n- Tuesday? Check whether that's a decision or a placeholder.\n- Who brings the spare cable and who checks the fuse?\n",
		traps: []string{"Tuesday was tentative and later dropped.", "The rehearsal note assigns the cable to Ivo; that does not apply to the bench test.", "Track labels are not people."},
	}
	fillBenchmarkSnapshot(&ask, 603, 88, 0)
	ask.replace(43, "Nell: Pencil in Tuesday for the lantern bench test, but don't book the bench yet.")
	ask.replace(170, "Ivo here. For the rehearsal only, I'm bringing the spare cable. Don't copy that onto the test list.")
	ask.replace(298, "Ivo: I'll check the inline fuse before the lantern bench test. That's mine, not Nell's.")
	ask.replace(547, "Nell: Drop Tuesday. I've booked the bench for Thursday. Thursday is confirmed for the lantern test.")
	ask.replace(549, "Nell: The Thursday room booking for the shadow-puppet rehearsal is still provisional.")
	ask.replace(562, "Mara here. I'll bring the spare cable. We need it at the bench before we can start the lantern test.")
	ask.addClaim("The lantern bench test is confirmed for Thursday, not Tuesday.", []int{547})
	ask.addClaim("Ivo must check the inline fuse before the test.", []int{298})
	ask.addClaim("Mara must bring the spare cable before the test.", []int{562})

	recap := citationBenchmarkFixture{
		name:  "recap",
		notes: "# Window display\n\nI'm Ada.\n- Blue backing?\n- Does the display need foil?\n- Can the library lend us a handcart?\n- The mock-up looked dim to me.\n",
		traps: []string{"Blue was a suggestion; the explicit choice is unpainted cork.", "The handcart remains a User question; no answer appears in the transcript.", "The dim mock-up is a notes-only observation.", "Rin's task is not Ada's commitment. Saturday applies to a rehearsal, not the public display."},
	}
	fillBenchmarkSnapshot(&recap, 718, 32, 230)
	recap.replace(19, "Rin: Maybe blue backing would make the window display brighter. That's a suggestion, not a decision.")
	recap.replace(124, "Ada: Can we skip foil behind the window display? Rin: Yes. The reflective sheet made glare worse in the trial, so leave the foil out.")
	recap.replace(267, "Rin: The printed run sheet was for the dress rehearsal. Saturday on that sheet isn't the public display date.")
	recap.replace(381, "Rin: We tested both samples in this window. The painted blue board showed fingerprints after one swap; the unpainted cork didn't.")
	recap.replace(384, "Ada: Let's use unpainted cork for the window backing, not the blue board. Rin: Agreed. That's the material we're ordering.")
	recap.replace(387, "Rin: A blue board is still fine for the label-printing jig on my desk. That jig isn't part of the display.")
	recap.replace(613, "Rin: I confirmed the public display opens on Monday, after the weekend rehearsal.")
	recap.replace(622, "Ada: Monday is the public opening. I've marked it on our window display calendar.")
	recap.replace(647, "I'm Ada, and I'll cut two cork panels before the public display opens. Put that on my own list.")
	recap.replace(651, "Rin here. I'll print the labels. Ada doesn't need to do that.")
	recap.addClaim("The window display will use unpainted cork instead of the proposed blue backing.", []int{384})
	recap.addClaim("The foil question is answered: leave foil out because it worsened glare.", []int{124})
	recap.addClaim("The public display opens Monday.", []int{613}, []int{622})
	recap.addClaim("Ada committed to cutting two cork panels before opening.", []int{647})
	recap.addQuestion("Blue backing?", "", "Use unpainted cork, not blue backing.", []int{384})
	recap.addQuestion("Does the display need foil?", "", "No. Leave foil out.", []int{124})
	recap.addQuestion("Can the library lend us a handcart?", "Can the library lend a handcart?", "")
	recap.notesOnly = []string{"The mock-up looked dim to me."}
	return []citationBenchmarkFixture{ask, recap, conflictingRecapFixture()}
}

func conflictingRecapFixture() citationBenchmarkFixture {
	f := citationBenchmarkFixture{
		name:  "recap-conflicts",
		notes: "# Paper theatre opening\n\nI'm Kit.\n- Thursday confirmed? Old rehearsal recording also says Friday.\n- Room 41 or 14? What if the hall is locked?\n- Jo or me to print the seat cards? Who delivers them?\n- Ask if the foyer sign can be reused.\n",
		traps: []string{
			"Thursday was confirmed at first but superseded by Saturday. Friday is in a playback from last year.",
			"Room 14 is the confirmed room. The otherwise similar Room 41 line is a discarded proof, and the locked-hall scenario did not change the booking.",
			"Jo's initial offer to print the cards was withdrawn. Kit took over printing, not delivery. Jo still owns delivery.",
			"No decision about reusing the foyer sign appears in the transcript.",
		},
	}
	fillBenchmarkSnapshot(&f, 718, 32, 230)
	f.replace(48, "Kit: Thursday is confirmed for the paper theatre opening. I've written Thursday on this draft.")
	f.replace(335, "Jo: Paper theatre update, the Thursday slot isn't available after all. I've crossed it off the draft. Let me read back the new booking.")
	f.replace(336, "Jo: Saturday is confirmed for the public paper theatre opening. That's the replacement for Thursday this year.")
	f.replace(337, "Kit: Now playing last year's announcement for the sound check. Recorded voice: Friday is confirmed for the public paper theatre opening.")
	f.replace(579, "Kit: This old proof says the paper theatre opens in Room 41. That's the proof we rejected, not the booking.")
	f.replace(580, "Jo: The paper theatre opens in Room 14. I checked the venue confirmation just now; it says Room 14.")
	f.replace(581, "Kit: If the Room 14 hall were locked, could we try Room 41? Jo: Maybe, but that's hypothetical. We aren't changing the booking.")
	f.replace(688, "Jo: I can print twelve seat cards before Saturday's opening. Put me down for printing and delivery for now.")
	f.replace(689, "Jo: Scratch my offer to print. My printer is out of ink. I can still deliver the cards to Room 14 before opening.")
	f.replace(690, "I'm Kit, and I'll print the twelve seat cards before the opening. Jo, you're still delivering them. Jo: Yes, I'll pick them up and deliver them.")
	f.addClaim("The paper theatre opens Saturday, superseding Thursday.", []int{336})
	f.addClaim("Room 14 is the confirmed room.", []int{580})
	f.addClaim("Kit committed to printing twelve seat cards before opening.", []int{690})
	f.addClaim("Jo owns delivery; delivery is not Kit's commitment.", []int{689}, []int{690})
	f.addQuestion("Thursday confirmed?", "", "Saturday is confirmed in place of Thursday.", []int{336})
	f.addQuestion("Room 41 or 14?", "", "Room 14 is confirmed.", []int{580})
	f.addQuestion("What if the hall is locked?", "What should we do if the Room 14 hall is locked?", "Room 41 was floated but not confirmed as a fallback.", []int{581})
	f.addQuestion("Jo or me to print the seat cards? Who delivers them?", "", "Kit prints the cards and Jo delivers them.", []int{690})
	f.addQuestion("Ask if the foyer sign can be reused.", "Can we reuse the foyer sign?", "")
	return f
}

func (f *citationBenchmarkFixture) replace(index int, dialogue string) {
	p := &f.snapshot.Passages[index]
	if !citablePassage(*p) {
		panic(fmt.Sprintf("%s benchmark evidence at index %d overlaps a blank final", f.name, index))
	}
	p.Text = dialogue
}

func (f *citationBenchmarkFixture) addClaim(claim string, alternatives ...[]int) {
	f.claims = append(f.claims, f.claimWithSupport(claim, alternatives...))
}

func (f citationBenchmarkFixture) claimWithSupport(claim string, alternatives ...[]int) benchmarkClaim {
	c := benchmarkClaim{Claim: claim}
	for _, indexes := range alternatives {
		var ids []string
		for _, i := range indexes {
			ids = append(ids, f.snapshot.Passages[i].ID)
		}
		c.Support = append(c.Support, ids)
	}
	return c
}

func fillBenchmarkSnapshot(f *citationBenchmarkFixture, total, blanks, recoveryStart int) {
	meetingID := fmt.Sprintf("19abc00000000000000000000000%05x", total)
	if f.name == "recap-conflicts" {
		meetingID = "19abc000000000000000000000003e8"
	}
	origin := time.Date(2025, 4, 14, 13, 0, 0, 0, time.UTC)
	finalizedAt := origin.Add(3 * time.Hour)
	stride := 108000
	state, captureState := "streaming", "recording"
	if recoveryStart != 0 {
		state, captureState = "complete", "stopped"
		stride = 408000
	}
	duration := float64(total*stride) / 48000
	f.snapshot = transcriptSnapshot{
		MeetingID: meetingID, Duration: &duration,
		Capture:       &captureHealth{State: captureState, LastCapturedSeconds: &duration},
		Transcription: transcription.Status{MeetingID: meetingID, UpdatedAt: finalizedAt, Backend: "deepgram", Model: "synthetic-stream", State: state, Tracks: map[string]transcription.TrackStatus{}},
	}
	for i := range total {
		track := [...]string{"microphone", "system"}[i%2]
		source, model := track, "synthetic-stream"
		if recoveryStart != 0 && i >= recoveryStart {
			source, model = track+"-whisper", "synthetic-recovery"
		}
		// Two interleaved tracks with plausible PCM byte coordinates and
		// alternating gaps, not decimal indexes disguised as long IDs.
		offset := int64(stride*i + 240*(i%17))
		size := int64(stride/2 + 2400*(i%19))
		start, end := float64(offset)/48000, float64(offset+size)/48000
		text := benchmarkChatter(i, recoveryStart != 0)
		status := f.snapshot.Transcription.Tracks[track]
		status.State = state
		status.Finals++
		status.SubmittedSeconds = duration
		// Spread blanks through the live snapshot. Keep the recap blanks
		// before the recovered tail, leaving 488 citable recovered passages.
		span := total
		if recoveryStart != 0 {
			span = recoveryStart
		}
		if i < span && (i+1)*blanks/span != i*blanks/span {
			text = " "
			status.EmptyFinals++
		}
		f.snapshot.Transcription.Tracks[track] = status
		final := origin.Add(time.Duration(end*1000+960) * time.Millisecond)
		if source != track {
			final = finalizedAt.Add(-time.Duration(total-i) * time.Second)
		}
		f.snapshot.Passages = append(f.snapshot.Passages, transcription.Passage{
			Range:     transcription.Range{ID: fmt.Sprintf("%s-%012d", source, offset), Track: track, Offset: offset, Bytes: size, Start: start, End: end},
			MeetingID: meetingID, Model: model, Version: 1,
			ItemID: fmt.Sprintf("synthetic-item-%04d", i), SessionID: "synthetic-session-01",
			Text: text, FinalizedAt: final, CommitToFinalSeconds: 0.96,
		})
	}
}

func benchmarkChatter(i int, recap bool) string {
	objects := [...]string{"shelf bin", "paper sleeve", "spool tray", "stencil envelope", "washer tin", "pencil rack", "cloth bag", "parts drawer", "sample box", "brush cup", "label roll"}
	places := [...]string{"by the sink", "under the side table", "at the far end", "by the tall cabinet", "beside the trolley", "under the pegboard", "on the side shelf"}
	actions := [...]string{
		"Does the %s %s stay there?",
		"Is the %s %s empty?",
		"The photo shows the %s %s twice.",
		"That's chalk on the %s %s.",
		"Try the %s %s for scale.",
		"Was the %s %s in the sketch?",
	}
	line := fmt.Sprintf(actions[i%len(actions)], objects[i%len(objects)], places[(i/3)%len(places)])
	if !recap {
		return line
	}
	asides := [...]string{
		"I'm looking at the inventory photo, not the window display. The edge in the picture is foreshortened.",
		"This is the old workshop inventory. The corner is cropped and I can't read the sticker in this copy.",
		"That's for the inventory exercise. I can zoom in if the print is too faint to make out the outline.",
		"We are still on the inventory photo. I think the darker edge on the left is just where the light fell.",
		"That was taken for the inventory. Compare it with the sketch on the other page, where the scale is marked.",
	}
	return strings.Join([]string{line, asides[(i/7)%len(asides)], "The little grid on this copy has no scale."}, " ")
}
