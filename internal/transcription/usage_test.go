package transcription

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestUsageWriteFailureBoundaries(t *testing.T) {
	failure := errors.New("injected usage persistence failure")
	for _, stage := range []string{"reserve", "local write", "confirm", "confirm after rename"} {
		t.Run(stage, func(t *testing.T) {
			root := t.TempDir()
			u, err := beginUsage(root, OpenAIIntent(fixtureID), false)
			if err != nil {
				t.Fatal(err)
			}
			u.write = func(path string, value any) error {
				next := value.(usageData)
				c := next.Attempts[0].Microphone
				if stage == "reserve" && c.Uncertain != 0 || stage == "confirm" && c.Written != 0 {
					return failure
				}
				if err := atomicJSON(path, value); err != nil {
					return err
				}
				if stage == "confirm after rename" && c.Written != 0 {
					return failure
				}
				return nil
			}
			sent := false
			err = u.submit("microphone", 2400, func() error {
				sent = true
				onDisk, err := readUsage(root)
				if err != nil || onDisk.Attempts[0].Microphone != (usageCounters{Uncertain: 2400}) {
					t.Fatalf("audio sent without a durable reservation: %+v, %v", onDisk, err)
				}
				if stage == "local write" {
					return failure
				}
				return nil
			})
			if !errors.Is(err, failure) || sent != (stage != "reserve") {
				t.Fatalf("unexpected result: sent=%t, %v", sent, err)
			}
			if stage == "local write" {
				if err := u.finish(); err != nil {
					t.Fatal(err)
				}
			} else {
				if err := u.finish(); !errors.Is(err, failure) {
					t.Fatalf("failed ledger permitted another write: %v", err)
				}
			}
			reopened, err := beginUsage(root, OpenAIIntent(fixtureID), false)
			if err != nil {
				t.Fatal(err)
			}
			want := usageCounters{Uncertain: 2400}
			if stage == "reserve" {
				want = usageCounters{}
			} else if stage == "confirm after rename" {
				want = usageCounters{Written: 2400}
			}
			old := reopened.data.Attempts[0]
			if old.Microphone != want || old.State == "active" || reopened.data.Attempts[1].ID == old.ID {
				t.Fatalf("restart lost or reused a failed attempt: %+v", reopened.data)
			}
		})
	}
}

func TestUsageImportsLegacyEstimateOnce(t *testing.T) {
	root := t.TempDir()
	pin := OpenAIIntent(fixtureID)
	prior := Status{MeetingID: fixtureID, Tracks: map[string]TrackStatus{"microphone": {SubmittedSeconds: 4}}}
	if err := atomicJSON(filepath.Join(root, "status.json"), prior); err != nil {
		t.Fatal(err)
	}
	first, err := beginUsage(root, pin, true)
	if err != nil {
		t.Fatal(err)
	}
	if err := first.submit("microphone", 12000, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := first.finish(); err != nil {
		t.Fatal(err)
	}
	first.apply(&prior)
	if err := atomicJSON(filepath.Join(root, "status.json"), prior); err != nil {
		t.Fatal(err)
	}
	second, err := beginUsage(root, pin, true)
	if err != nil {
		t.Fatal(err)
	}
	var state Status
	second.apply(&state)
	if !state.LegacyUsageIncomplete || state.Tracks["microphone"].SubmittedSeconds != 4.25 {
		t.Fatalf("wrong baseline after retry: %+v", state)
	}
	if err := os.Remove(filepath.Join(root, usageFile)); err != nil {
		t.Fatal(err)
	}
	if _, err := beginUsage(root, pin, true); err == nil {
		t.Fatal("recreated missing ledger despite prior attempt ID")
	}
}

func TestDamagedUsageLedgerDoesNotHideFinalizedEvidence(t *testing.T) {
	dir := t.TempDir()
	s, err := openTestStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	final := turn{Range: Range{ID: "microphone-000000000000", Track: "microphone", Bytes: 4800, End: .1}}
	if err := s.finalize(final, finalResult{text: "retained", committed: time.Now()}); err != nil {
		s.guard.Close()
		t.Fatal(err)
	}
	s.guard.Close()
	path := filepath.Join(s.dir, usageFile)
	if err := os.WriteFile(path, []byte(`{"attempts":`), 0600); err != nil {
		t.Fatal(err)
	}
	passages, state, err := Read(dir)
	if err != nil || !state.UsageUnavailable || len(passages) != 1 || passages[0].ID != final.ID || passages[0].Text != "retained" {
		t.Fatalf("damage hid evidence or fabricated usage: passages=%+v status=%+v err=%v", passages, state, err)
	}
	if retry, err := openTestStore(dir); err == nil {
		retry.guard.Close()
		t.Fatal("retry accepted damaged ledger")
	}
}

func TestUsageCrashChild(t *testing.T) {
	dir := os.Getenv("TRAILMIX_TEST_USAGE_DIR")
	if dir == "" {
		t.Skip("subprocess only")
	}
	stopAt, err := strconv.ParseInt(os.Getenv("TRAILMIX_TEST_USAGE_STOP"), 10, 64)
	if err != nil {
		t.Fatal(err)
	}
	s, err := openTestStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	s.usage.write = func(path string, value any) error {
		next := value.(usageData).Attempts[0].Microphone
		if next.Written == stopAt && next.Uncertain == 0 {
			if err := os.WriteFile(filepath.Join(dir, "ready-to-kill"), nil, 0600); err != nil {
				return err
			}
			for {
				time.Sleep(time.Second) // Parent kills us before the confirmation write.
			}
		}
		return atomicJSON(path, value)
	}
	r := runWithStore(dir, s, openAIBackend{url: os.Getenv("TRAILMIX_TEST_USAGE_URL"), key: "test-key", model: Model}, true)
	<-r.done
	t.Fatalf("did not reach crash boundary: %+v", r.Snapshot())
}

func TestUsageSurvivesProcessDeathAndReplaysOnlyUnfinishedAudio(t *testing.T) {
	for _, afterFinal := range []bool{false, true} {
		t.Run(map[bool]string{false: "after append before confirmation", true: "after final before next confirmation"}[afterFinal], func(t *testing.T) {
			dir := t.TempDir()
			mic := queue(t, dir, "microphone")
			for i := range 5 {
				mic.chunk(t, float64(i)/100, .01, true, false)
			}
			for i := range 20 {
				mic.chunk(t, 2+float64(i)/100, .01, true, i == 0)
			}
			queue(t, dir, "system")
			var connections atomic.Int32
			var received [2]atomic.Int64
			url := testServer(t, func(c *websocket.Conn) {
				index := connections.Add(1) - 1
				if index >= int32(len(received)) {
					t.Error("unexpected provider connection")
					return
				}
				for {
					var msg struct {
						Type, Audio string
						EventID     string `json:"event_id"`
					}
					if err := c.ReadJSON(&msg); err != nil {
						return
					}
					switch msg.Type {
					case "input_audio_buffer.append":
						pcm, err := base64.StdEncoding.DecodeString(msg.Audio)
						if err != nil {
							t.Error(err)
							return
						}
						received[index].Add(int64(len(pcm)))
					case "input_audio_buffer.commit":
						id := fmt.Sprintf("item-%d-%s", index, msg.EventID)
						// An early final is made durable during commit reconciliation,
						// before the adapter can proceed to the next append.
						_ = c.WriteJSON(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "item_id": id, "transcript": "fixture", "usage": map[string]any{"type": "duration", "seconds": 1}})
						_ = c.WriteJSON(map[string]any{"type": "input_audio_buffer.committed", "item_id": id})
					}
				}
			})
			stopAt, confirmed, uncertain, retryBytes := 2400, 0., .05, int64(14400)
			wantFinals := 0
			if afterFinal {
				// The crash leaves the first 80 ms batch uncertain, not the
				// remainder of the open turn. Retry still sends the entire turn.
				stopAt, confirmed, uncertain, retryBytes = 4800+appendBatchBytes, .1, .08, 9600
				wantFinals = 1
			}
			exe, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command(exe, "-test.run=^TestUsageCrashChild$")
			cmd.Env = append(os.Environ(), "TRAILMIX_TEST_USAGE_DIR="+dir, "TRAILMIX_TEST_USAGE_URL="+url, "TRAILMIX_TEST_USAGE_STOP="+strconv.Itoa(stopAt))
			var childLog bytes.Buffer
			cmd.Stdout, cmd.Stderr = &childLog, &childLog
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			var childErr error
			waited := make(chan struct{})
			go func() {
				childErr = cmd.Wait()
				close(waited)
			}()
			defer func() { _ = cmd.Process.Kill(); <-waited }()
			deadline := time.Now().Add(8 * time.Second)
			for {
				if _, err := os.Stat(filepath.Join(dir, "ready-to-kill")); err == nil && received[0].Load() == int64(stopAt) {
					break
				}
				if time.Now().After(deadline) {
					_ = cmd.Process.Kill()
					<-waited
					t.Fatalf("child missed crash boundary: %v, %s", childErr, childLog.String())
				}
				time.Sleep(10 * time.Millisecond)
			}
			if err := cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			<-waited
			if childErr == nil {
				t.Fatal("worker did not die at the crash boundary")
			}

			passages, state, err := Read(dir)
			track := state.Tracks["microphone"]
			if err != nil || len(passages) != wantFinals || state.State != "interrupted" || state.LegacyUsageIncomplete ||
				track.SubmittedSeconds != confirmed || track.UncertainSubmissionSeconds != uncertain {
				t.Fatalf("crash recovery: passages=%v status=%+v error=%v", passages, state, err)
			}
			var existing []byte
			path := filepath.Join(dir, "transcription", "microphone-000000000000.passage.json")
			if afterFinal {
				existing, err = os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
			}
			r, err := start(dir, "test-key", url, true)
			if err != nil {
				t.Fatal(err)
			}
			if err := r.Finish(); err != nil {
				t.Fatal(err)
			}
			finals, finished, err := Read(dir)
			track = finished.Tracks["microphone"]
			if err != nil || len(finals) != 2 || finished.State != "complete" || finished.AttemptID == state.AttemptID ||
				math.Abs(track.SubmittedSeconds-.3) > 1e-9 || track.UncertainSubmissionSeconds != uncertain || received[1].Load() != retryBytes {
				t.Fatalf("bad replay: finals=%v status=%+v wire bytes=%d error=%v", finals, finished, received[1].Load(), err)
			}
			if afterFinal {
				if replayed, err := os.ReadFile(path); err != nil || !bytes.Equal(replayed, existing) {
					t.Fatalf("retry rewrote finalized bytes: %v", err)
				}
			}
		})
	}
}
