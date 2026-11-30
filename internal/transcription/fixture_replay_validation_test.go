package transcription

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFixtureReplayValidation(t *testing.T) {
	const first = `{"offset":0,"bytes":480,"start_seconds":0,"end_seconds":0.01,"discontinuity":false}` + "\n"
	const second = `{"offset":480,"bytes":480,"start_seconds":0.02,"end_seconds":0.03,"discontinuity":true}` + "\n"
	for _, tc := range []struct {
		name, timing string
		bytes        int
	}{
		{"gap", first + second, 960},
		{"valid one row", first, 480},
		{"empty", "", 0},
		{"partial last line", strings.TrimSuffix(first, "\n"), 480},
		{"extra PCM", first, 482},
		{"short PCM", first, 478},
		{"odd length", strings.Replace(first, "480", "479", 1), 479},
		{"offset skipped", first + strings.Replace(second, "480", "482", 1), 960},
		{"clock mismatch", strings.Replace(first, "0.01", "0.02", 1), 480},
		{"negative start", strings.Replace(first, "seconds\":0,", "seconds\":-0.001,", 1), 480},
		{"overlap", first + strings.ReplaceAll(strings.Replace(second, "0.02", "0.009", 1), "0.03", "0.019"), 960},
		{"undeclared gap", first + strings.Replace(second, "true", "false", 1), 960},
		{"gap without separation", first + strings.Replace(strings.Replace(second, "0.02", "0.01", 1), "0.03", "0.02", 1), 960},
		{"null", strings.Replace(first, "false", "null", 1), 480},
		{"duplicate key", strings.Replace(first, `"offset":0`, `"offset":0,"offset":0`, 1), 480},
		{"missing key", strings.Replace(first, `,"discontinuity":false`, "", 1), 480},
		{"unknown key", strings.Replace(first, `"discontinuity"`, `"extra"`, 1), 480},
		{"over timeline limit", strings.Replace(strings.Replace(first, ":0,\"end_seconds", ":90,\"end_seconds", 1), "0.01", "90.01", 1), 480},
	} {
		t.Run(tc.name, func(t *testing.T) {
			track, err := parseFixtureTrack(make([]byte, tc.bytes), []byte(tc.timing))
			if tc.name == "gap" || tc.name == "valid one row" {
				if err != nil || track.info.PCMBytes != tc.bytes || track.info.TimingSHA256 != fixtureDigest([]byte(tc.timing)) {
					t.Fatalf("unexpected preflight: %+v, %v", track.info, err)
				}
			} else if err == nil {
				t.Fatal("accepted invalid fixture")
			}
		})
	}
}

func TestFixtureReplayRejectsAliasesAndRecordingTrees(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "original")
	mustWriteReplayFile(t, original, []byte("test"))
	for _, link := range []struct {
		name   string
		create func(string, string) error
	}{{"symlink", os.Symlink}, {"hardlink", os.Link}} {
		t.Run(link.name, func(t *testing.T) {
			alias := filepath.Join(dir, link.name)
			if err := link.create(original, alias); err != nil {
				t.Fatal(err)
			}
			if _, err := readFixtureFile(alias, 1024); err == nil {
				t.Fatal("accepted fixture alias")
			}
		})
	}
	mustWriteReplayFile(t, filepath.Join(dir, RecordingMarkerFile), []byte("never read"))
	child := filepath.Join(dir, "fixture")
	if err := os.Mkdir(child, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := loadReplayFixture(child); err == nil || !strings.Contains(err.Error(), "outside recording directories") {
		t.Fatalf("did not reject recording ancestor before checking inputs: %v", err)
	}
}

func mustWriteReplayFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestFixtureReplayLoopbackComparison(t *testing.T) {
	fixture := t.TempDir()
	for _, tr := range pacedFixture() {
		var pcm, timing bytes.Buffer
		for _, r := range tr.rows {
			pcm.Write(r.pcm)
			if err := json.NewEncoder(&timing).Encode(r.row); err != nil {
				t.Fatal(err)
			}
		}
		mustWriteReplayFile(t, filepath.Join(fixture, tr.name+".stream.pcm"), pcm.Bytes())
		mustWriteReplayFile(t, filepath.Join(fixture, tr.name+".stream.jsonl"), timing.Bytes())
	}
	tracks, err := loadReplayFixture(fixture)
	if err != nil {
		t.Fatal(err)
	}
	out := t.TempDir()
	report := newFixtureReplayReport(tracks)
	if err := compareReplayFixture(t, out, tracks, &report); err != nil {
		t.Fatal(err)
	}
	assertMode := func(path string, want os.FileMode) {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != want {
			t.Fatalf("unexpected permissions for %s: %v, %v", path, info, err)
		}
	}
	assertMode(filepath.Join(out, "comparison.json"), 0600)
	for i, provider := range []string{"openai", "deepgram"} {
		run := report.Runs[i]
		if run.Intent.Backend != provider || run.State != "complete" || run.StopToDrain <= 0 {
			t.Fatalf("unexpected %s result: %+v", provider, run)
		}
		dir := filepath.Join(out, provider)
		assertMode(dir, 0700)
		copied, err := readReplayQueuesForTest(dir)
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range fixtureTracks {
			r := run.Tracks[name]
			wantPadding := int64(0)
			if provider == "openai" && name == "system" {
				wantPadding = 2400
			}
			if copied[name] != tracks[name].info || r.Usage == nil || r.Usage.Written != int64(copied[name].PCMBytes)+wantPadding ||
				r.PaddingBytes != wantPadding || r.Usage.Uncertain != 0 || len(r.Incomplete) != 0 || r.AppendLagP95 == nil ||
				*r.AppendLagP95 < 0 || len(r.Finals) == 0 || r.BacklogAtEnd != 0 || !strings.Contains(r.Text, "scripted") {
				t.Errorf("%s/%s: mismatched fixture or report: %+v", provider, name, r)
			}
			assertMode(filepath.Join(dir, name+".stream.pcm"), 0600)
			assertMode(filepath.Join(dir, name+".stream.jsonl"), 0600)
		}
	}
	if report.Runs[0].Intent.MeetingID == report.Runs[1].Intent.MeetingID ||
		!strings.HasPrefix(report.Accuracy, "unscored") || !strings.HasPrefix(report.ReadablePreview, "unscored") {
		t.Fatal("report must isolate run identities and not score scripted text")
	}
}

func readReplayQueuesForTest(dir string) (map[string]fixtureReplayIdentity, error) {
	out := map[string]fixtureReplayIdentity{}
	for _, name := range fixtureTracks {
		pcm, err := os.ReadFile(filepath.Join(dir, name+".stream.pcm"))
		if err != nil {
			return nil, err
		}
		timing, err := os.ReadFile(filepath.Join(dir, name+".stream.jsonl"))
		if err != nil {
			return nil, err
		}
		tr, err := parseFixtureTrack(pcm, timing)
		if err != nil {
			return nil, err
		}
		out[name] = tr.info
	}
	return out, nil
}
