package transcription

import (
	"errors"
	"flag"
	"strings"
	"unicode"
)

var fixturePhrasesPath = flag.String("replay-phrases", "", "explicit JSON with short, time-aligned phrases per track")

type fixturePhrase struct {
	Text string  `json:"text"`
	End  float64 `json:"end_seconds"`
}

type fixturePhraseResult struct {
	fixturePhrase
	FinalOccurrences   int      `json:"exact_final_occurrences"`
	StoredPreviewDelay *float64 `json:"first_matching_stored_preview_delay_seconds"`
}

// Match complete words, case-insensitively. Punctuation separates words;
// spelled-out and digit forms are intentionally not treated as equivalent.
func fixtureWords(text string) []string {
	return strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}

func fixturePhraseCount(words, phrase []string) int {
	n := 0
	for i := 0; len(phrase) > 0 && i+len(phrase) <= len(words); i++ {
		match := true
		for j, w := range phrase {
			if words[i+j] != w {
				match = false
				break
			}
		}
		if match {
			n++
		}
	}
	return n
}

func loadFixturePhrases(path string, tracks map[string]fixtureReplayTrack, report *fixtureReplayReport) error {
	data, err := readFixtureJSON(path)
	if err != nil {
		return err
	}
	if decodeFixtureJSON(data, &report.Phrases) != nil || len(report.Phrases) != 2 {
		return errors.New("phrases must contain a microphone and system list")
	}
	for _, name := range fixtureTracks {
		phrases := report.Phrases[name]
		if len(phrases) < 1 || len(phrases) > 16 {
			return errors.New("expected one to sixteen aligned phrases per track")
		}
		reference := fixtureWords(report.Reference[name])
		seen := make(map[string]bool, len(phrases))
		for _, phrase := range phrases {
			words := fixtureWords(phrase.Text)
			key := strings.Join(words, " ")
			covered := false
			for _, row := range tracks[name].rows {
				if phrase.End > row.Start && phrase.End <= row.End {
					covered = true
					break
				}
			}
			if !covered || len(words) == 0 || len(words) > 16 || seen[key] || fixturePhraseCount(reference, words) != 1 {
				return errors.New("each aligned phrase needs a unique reference match and an end inside captured audio")
			}
			seen[key] = true
		}
	}
	report.PhrasesSHA256 = fixtureDigest(data)
	return nil
}

type fixturePhraseObserver struct {
	byTrack map[string][]*fixtureObservedPhrase
}

type fixtureObservedPhrase struct {
	fixturePhrase
	words []string
	delay *float64
}

func newFixturePhraseObserver(phrases map[string][]fixturePhrase) *fixturePhraseObserver {
	o := &fixturePhraseObserver{byTrack: map[string][]*fixtureObservedPhrase{}}
	for name, entries := range phrases {
		for _, p := range entries {
			o.byTrack[name] = append(o.byTrack[name], &fixtureObservedPhrase{fixturePhrase: p, words: fixtureWords(p.Text)})
		}
	}
	return o
}

func (o *fixturePhraseObserver) preview(track, text string, elapsed float64) {
	var words []string
	for _, p := range o.byTrack[track] {
		if p.delay != nil || elapsed < p.End {
			continue
		}
		if words == nil {
			words = fixtureWords(text)
		}
		if fixturePhraseCount(words, p.words) != 0 {
			delay := elapsed - p.End
			p.delay = &delay
		}
	}
}

func (o *fixturePhraseObserver) results(track, text string) []fixturePhraseResult {
	var out []fixturePhraseResult
	words := fixtureWords(text)
	for _, p := range o.byTrack[track] {
		out = append(out, fixturePhraseResult{p.fixturePhrase, fixturePhraseCount(words, p.words), p.delay})
	}
	return out
}
