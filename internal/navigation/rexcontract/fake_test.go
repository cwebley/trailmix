// Package rexcontract tests a proposed CLI contract, not a Rex implementation.
package rexcontract

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"
)

// The test executable doubles as Rex. Even a broken command builder cannot
// resolve an installed executable. stdin carries only the fake's script.
type reply struct {
	Body            string
	Exit            int
	Elapsed         time.Duration
	LoseAfterCreate bool
}

func TestMain(m *testing.M) {
	if os.Getenv("TRAILMIX_FAKE_REX") != "1" || len(os.Args) < 2 || os.Args[1] != "--autostart=false" {
		os.Exit(m.Run())
	}
	var r reply
	if json.NewDecoder(os.Stdin).Decode(&r) != nil {
		os.Exit(90)
	}
	log, err := os.OpenFile("argv", os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil || json.NewEncoder(log).Encode(os.Args[1:]) != nil || log.Close() != nil {
		os.Exit(91)
	}
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "REX_") {
			os.Exit(92)
		}
	}
	if r.LoseAfterCreate {
		// Commit the simulated effect before signalling the deadline barrier.
		if os.WriteFile("created", []byte(r.Body), 0600) != nil {
			os.Exit(93)
		}
		fmt.Fprint(os.Stderr, "!")
		time.Sleep(time.Minute)
		os.Exit(94)
	}
	fmt.Print(r.Body)
	os.Exit(r.Exit)
}

const limit = 16 << 10

type bounded struct{ buf bytes.Buffer }

func (b *bounded) Write(p []byte) (int, error) {
	if len(p) > limit-b.buf.Len() {
		return 0, fmt.Errorf("oversize")
	}
	return b.buf.Write(p)
}

// Advance virtual time on a blocked call without racing process startup.
type barrier func()

func (b barrier) Write(p []byte) (int, error) { b(); return len(p), nil }

type step struct {
	want  []string
	reply reply
}

func expect(body string, argv ...string) step { return step{argv, reply{Body: body}} }

type rig struct {
	t       *testing.T
	dir     string
	steps   []step
	n       int
	elapsed time.Duration
}

func script(t *testing.T, steps ...step) *rig {
	t.Helper()
	for _, key := range []string{"REX_SERVER", "REX_CLIENT", "REX_BLOCK"} {
		t.Setenv(key, "foreign")
	}
	r := &rig{t: t, dir: t.TempDir(), steps: steps}
	t.Cleanup(func() {
		if r.n != len(steps) {
			t.Errorf("called %d of %d steps", r.n, len(steps))
		}
		data, err := os.ReadFile(r.dir + "/argv")
		if err != nil && !(len(steps) == 0 && os.IsNotExist(err)) {
			t.Fatal(err)
		}
		var want bytes.Buffer
		for _, s := range steps {
			json.NewEncoder(&want).Encode(append([]string{"--autostart=false", "--timeout=1s"}, s.want...))
		}
		if !bytes.Equal(data, want.Bytes()) {
			t.Errorf("argv log %s; want %s", data, want.Bytes())
		}
	})
	return r
}

func (r *rig) call(argv ...string) (string, bool) {
	r.t.Helper()
	// Reserve the full CLI timeout before starting even a read-only call.
	if 4*time.Second-r.elapsed < time.Second {
		return "", false
	}
	if r.n >= len(r.steps) {
		r.t.Fatalf("unscripted call %q", argv)
	}
	s := r.steps[r.n]
	r.n++
	if !slices.Equal(argv, s.want) {
		r.t.Fatalf("got %q; want %q", argv, s.want)
	}
	exe, err := os.Executable()
	if err != nil {
		r.t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(r.t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, append([]string{"--autostart=false", "--timeout=1s"}, argv...)...)
	cmd.Dir = r.dir
	cmd.Env = []string{"TRAILMIX_FAKE_REX=1", "HOME=" + r.dir, "LANG=en_US.UTF-8", "GORACE=atexit_sleep_ms=0"}
	input, err := json.Marshal(s.reply)
	if err != nil {
		r.t.Fatal(err)
	}
	cmd.Stdin = bytes.NewReader(input)
	var out bounded
	cmd.Stdout = &out
	cmd.Stderr = barrier(func() { r.elapsed += time.Second; cancel() })
	err = cmd.Run()
	if ctx.Err() == context.DeadlineExceeded {
		r.t.Fatal("real watchdog expired")
	}
	if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() >= 90 {
		r.t.Fatalf("fake failed: %v", err)
	}
	if ctx.Err() == nil {
		r.elapsed += min(s.reply.Elapsed, time.Second)
	}
	return out.buf.String(), err == nil && s.reply.Elapsed < time.Second && r.elapsed < 4*time.Second
}

// Deliberately accept only the pinned examples, not a guessed wire decoder.
func (r *rig) matches(want string, argv ...string) bool {
	body, ok := r.call(argv...)
	var compact bytes.Buffer
	return ok && json.Compact(&compact, []byte(body)) == nil && compact.String() == want
}
