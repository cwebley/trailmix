package recorder

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/cwebley/trailmix/internal/cliout"
	"github.com/cwebley/trailmix/internal/meeting"
)

// Help groups some variants. Expand those rows independently of the generator
// so a changed command, missing variant or unreviewed effect fails CI.
func TestSkillContract(t *testing.T) {
	expanded := map[string][]string{
		"start [--meeting ID] [--backend openai|deepgram] [--open|--no-open]":                             {"start [--backend openai|deepgram] [--open|--no-open]", "start --meeting ID [--backend openai|deepgram] [--open|--no-open]"},
		"record [--mic ID] [--output DIR] [--transcribe [--backend openai|deepgram]] [--max-duration 3h]": {"record [--mic ID] [--output DIR] [--max-duration 3h]", "record [--mic ID] [--output DIR] [--max-duration 3h] --transcribe [--backend openai|deepgram]"},
		"toggle":                                            {"toggle", "toggle"},
		"config [show | set KEY VALUE]":                     {"config [show]", "config set KEY VALUE"},
		"meetings show ID [--coverage] [--json]":            {"meetings show ID [--json]", "meetings show ID --coverage [--json]"},
		"transcript [--meeting ID | --output DIR] [--json]": {"transcript [--json]", "transcript --meeting ID [--json]", "transcript --output DIR [--json]"},
		"ask --meeting ID [--question TEXT]":                {"ask --meeting ID", "ask --meeting ID --question TEXT"},
		"recap --meeting ID [--stdin | --latest]":           {"recap --meeting ID", "recap --meeting ID --stdin", "recap --meeting ID --latest"},
	}
	var want, got []string
	for _, line := range strings.Split(usage, "\n") {
		if row, ok := strings.CutPrefix(line, "  trailmix "); ok {
			pattern, _, _ := strings.Cut(row, "  ")
			if variants, ok := expanded[pattern]; ok {
				want = append(want, variants...)
			} else {
				want = append(want, pattern)
			}
		}
	}
	const paid = "content_read local_mutation external_transfer potential_charge"
	byEffect := map[string]string{
		"metadata_read":                                "help version skill auth.openai.help auth.openai.status auth.deepgram.help auth.deepgram.status config.show devices doctor meetings.list meetings.show meetings.coverage meetings.pick meetings.upcoming usage.meeting usage.since status.identity status.brief",
		"local_mutation":                               "auth.openai.save auth.openai.logout auth.deepgram.save auth.deepgram.logout",
		"metadata_read local_mutation":                 "config.set meetings.reschedule status.tmux",
		"metadata_read content_read local_mutation":    "status recap.status recap.cancel",
		"content_read":                                 "transcript transcript.output recap.show",
		"content_read local_mutation":                  "new title title.pending transcript.current transcript.export answers recap.latest recap.recover",
		"content_read local_mutation local_navigation": "new.open open open.meeting recap.apply",
		"recording_control local_mutation":             "record",
		paid:                                           "retry ask.question ask.stdin recap.generate recap.stdin recap.auto recap.enqueue",
		paid + " recording_control":                    "quick record.transcribe stop stop.targeted toggle.stop",
		paid + " recording_control local_navigation":   "launcher start start.prepared toggle.start",
	}
	expected := map[string]string{}
	for effects, keys := range byEffect {
		for _, key := range strings.Fields(keys) {
			expected[key] = effects
		}
	}
	m := installedSkill("fixture")
	if m.Version != 1 || cliout.SchemaVersion != 1 {
		t.Fatal("review manifest and CLI compatibility")
	}
	for _, op := range m.Operations {
		got = append(got, op.Pattern)
		if expected[op.Key] == "" || expected[op.Key] != strings.Join(op.Effects, " ") || op.MinimumCLI != "fixture" || op.Output == "" || op.Input == "" || op.Requires == "" || op.Downstream == "" || op.Recovery == "" || len(op.Example) == 0 {
			t.Fatalf("unreviewed or incomplete operation: %+v", op)
		}
		delete(expected, op.Key)
		if (op.Example[0] == "toggle" || op.Key == "meetings.pick" || op.Key == "launcher" || strings.HasSuffix(op.Key, ".save")) != op.HumanOnly {
			t.Fatal(op.Key)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) || len(expected) > 0 {
		t.Fatalf("help: %q\nmanifest: %q\nmissing: %v", want, got, expected)
	}
}

func skillProcess(t *testing.T, p paths, args ...string) *exec.Cmd {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	bin := p.home + "/bin"
	cmd := exec.CommandContext(ctx, bin+"/trailmix", args...)
	cmd.Dir = p.home
	cmd.Env = []string{"HOME=" + p.home, "TRAILMIX_HOME=" + p.home, "XDG_CONFIG_HOME=" + p.home + "/config", "XDG_CACHE_HOME=" + p.home, "XDG_DATA_HOME=" + p.home, "XDG_STATE_HOME=" + p.home, "PATH=" + bin, "TRAILMIX_CAPTURE_HELPER=" + bin + "/capture", "TZ=UTC"}
	return cmd
}

func TestSkillRendering(t *testing.T) {
	p := testPaths(t)
	catalogOK(t, os.Mkdir(p.home+"/bin", 0700))
	build := exec.Command("go", "build", "-ldflags", "-X main.version=fixture-008", "-o", p.home+"/bin/trailmix", "./cmd/trailmix")
	build.Dir = "../.."
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v %s", err, out)
	}
	root, err := filepath.EvalSymlinks(p.home)
	catalogOK(t, err)
	putCatalog(t, root+"/history/meetings/invalid.json", "PRIVATE")
	putCatalog(t, root+"/config/trailmix/settings.json", "PRIVATE")
	run := func(fail bool, args ...string) string {
		t.Helper()
		before := catalogTree(t, root)
		cmd := skillProcess(t, p, append([]string{"skill"}, args...)...)
		cmd.Env = append(cmd.Env, "TRAILMIX_HOME="+root+"/history")
		if runtime.GOOS == "darwin" {
			profile := fmt.Sprintf(`(version 1)(allow default)
 (deny network* process-fork (with send-signal SIGKILL))
 (deny file-write* (subpath %q) (with send-signal SIGKILL))
 (deny file-read* (subpath %q) (subpath %q) (with send-signal SIGKILL))`, root, root+"/history", root+"/config")
			cmd.Path = "/usr/bin/sandbox-exec"
			cmd.Args = append([]string{cmd.Path, "-p", profile}, cmd.Args...)
		}
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if before != catalogTree(t, root) || bytes.Contains(out, []byte("PRIVATE")) || fail && (err == nil || cmd.ProcessState.ExitCode() != 1 || len(out) != 0 || stderr.String() != "trailmix: usage: trailmix skill [--json]\n") || !fail && (err != nil || stderr.Len() != 0) {
			t.Fatalf("%v: %v %s", args, err, stderr.String())
		}
		return string(out)
	}
	help, err := skillProcess(t, p, "help").CombinedOutput()
	if err != nil || string(help) != usage {
		t.Fatalf("built CLI help differs from operation contract: %v %s", err, help)
	}
	md, raw := run(false), run(false, "--json")
	var m skillManifest
	catalogOK(t, json.Unmarshal([]byte(raw), &m))
	if !strings.HasPrefix(raw, "{\n  \"schema_version\": 1,") || !reflect.DeepEqual(m, installedSkill("fixture-008")) || !strings.Contains(md, "CLI `fixture-008`") || !strings.Contains(md, "Never automate toggle") || strings.Contains(raw, "_record\"") || strings.Contains(raw, "_recap-worker") || strings.Contains(raw, "_title-worker") {
		t.Fatal("unexpected contract")
	}
	if strings.Count(md, "\n## ") != len(m.Operations) {
		t.Fatal("unexpected Markdown operation count")
	}
	for _, rule := range m.Rules {
		if !strings.Contains(md, rule) {
			t.Fatal(rule)
		}
	}
	for _, op := range m.Operations {
		for _, fragment := range []string{"## " + op.Key + "\n", op.Pattern, op.Input, op.Output, strings.Join(op.Effects, ", "), op.Requires, op.Downstream, op.Recovery, strings.Join(op.Example, " "), op.Stdin} {
			if !strings.Contains(md, fragment) {
				t.Fatal(op.Key, fragment)
			}
		}
	}
	run(true, "install")
	run(true, "--json", "--json")

	// With neither socket nor writer guard, the observer cannot claim idle.
	// Trap attempts to consult settings, read history, launch or repair.
	putCatalog(t, root+"/last.json", "PRIVATE")
	before := catalogTree(t, root)
	cmd := skillProcess(t, p, "status", "--brief", "--json")
	if runtime.GOOS == "darwin" {
		profile := fmt.Sprintf(`(version 1)(allow default)
 (deny process-fork (with send-signal SIGKILL))
 (deny network-outbound (remote ip "*:*") (with send-signal SIGKILL))
 (deny file-write* (subpath %q) (with send-signal SIGKILL))
 (deny file-read* (literal %q) (subpath %q) (with send-signal SIGKILL))`, root, root+"/last.json", root+"/config")
		cmd.Path = "/usr/bin/sandbox-exec"
		cmd.Args = append([]string{cmd.Path, "-p", profile}, cmd.Args...)
	}
	out, err := cmd.CombinedOutput()
	if err != nil || string(out) != "{\"schema_version\":1,\"observer_version\":1,\"phase\":\"unknown\",\"reason\":\"unverified_guard\"}\n" || before != catalogTree(t, root) {
		t.Fatalf("brief: %v %s", err, out)
	}
}

func TestSkillExamples(t *testing.T) {
	p, _ := startFixture(t)
	ops := map[string]skillOperation{}
	for _, op := range installedSkill("dev").Operations {
		ops[op.Key] = op
	}
	example := func(key string) *exec.Cmd {
		t.Helper()
		op, ok := ops[key]
		if !ok {
			t.Fatal(key)
		}
		delete(ops, key)
		cmd := skillProcess(t, p, op.Example...)
		cmd.Stdin = strings.NewReader(op.Stdin)
		return cmd
	}
	run := func(key string, ok bool) string {
		t.Helper()
		cmd := example(key)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if (err == nil) != ok || !ok && (cmd.ProcessState.ExitCode() != 1 || strings.Contains(stderr.String(), "unknown command") || strings.Contains(stderr.String(), "usage:") || strings.Contains(stderr.String(), "flag provided") || strings.Contains(stderr.String(), "invalid_arguments")) {
			t.Fatalf("%s: %v %s %s", key, err, out, stderr.String())
		}
		return string(out)
	}
	// No terminal, keys, meetings or recordings. Exercise refusals before any provider work.
	for _, key := range strings.Fields("auth.openai.save auth.deepgram.save meetings.pick launcher open open.meeting title title.pending transcript.current retry answers recap.generate recap.stdin recap.auto recap.enqueue recap.cancel recap.recover recap.apply start.prepared") {
		run(key, false)
	}
	for _, key := range strings.Fields("help version skill auth.openai.help auth.deepgram.help auth.openai.status auth.deepgram.status auth.openai.logout auth.deepgram.logout config.show config.set status.tmux meetings.list usage.since") {
		run(key, true)
	}
	// The fake native helper speaks capture events, not device or permission reports.
	run("devices", false)
	if !strings.Contains(run("doctor", false), `"checks"`) {
		t.Fatal("missing diagnostics")
	}
	for _, key := range strings.Fields("new meetings.upcoming meetings.show meetings.coverage meetings.reschedule usage.meeting") {
		if !strings.Contains(run(key, true), catalogID) {
			t.Fatal(key)
		}
	}
	if !strings.Contains(run("new.open", false), "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb") {
		t.Fatal("lost committed preparation on failed Open")
	}
	// Start with fresh fake-helper markers after the diagnostics above.
	p, _ = startFixture(t)
	// Simulate losing the start client during navigation after capture began.
	recovery := ops["start"].Recovery
	start := example("start")
	catalogOK(t, start.Start())
	active := awaitStatus(t, p, func(s status) bool { return s.State == "recording" })
	catalogOK(t, start.Process.Kill())
	if start.Wait() == nil {
		t.Fatal("expected interrupted client")
	}
	var observed status
	catalogOK(t, json.Unmarshal([]byte(run("status", true)), &observed))
	if !observed.Live || observed.MeetingID == "" || observed.MeetingID != active.MeetingID || observed.Directory != active.Directory || observed.State != "recording" || !strings.Contains(recovery, "trailmix status") {
		t.Fatal(observed)
	}
	putCatalog(t, p.home+"/release", "")
	var brief briefStatus
	catalogOK(t, json.Unmarshal([]byte(run("status.brief", true)), &brief))
	if !brief.validLive() || brief.MeetingID != active.MeetingID || brief.Phase != "recording" {
		t.Fatalf("brief: %+v", brief)
	}
	if !strings.Contains(run("status.identity", true), active.MeetingID) || !strings.Contains(run("stop.targeted", false), "target_mismatch") {
		t.Fatal("live identity or targeted refusal missing")
	}
	run("stop", true)
	for _, key := range []string{"record", "record.transcribe", "quick", "toggle.start"} {
		catalogOK(t, os.Remove(p.home+"/recording"))
		// The fake editor fails for toggle.start, but the recorder stays live.
		run(key, key != "toggle.start")
		s := awaitStatus(t, p, func(s status) bool { return s.State == "recording" })
		if (s.Note != nil) != (key == "quick" || key == "toggle.start") || (s.Transcription != nil) != (key != "record") {
			t.Fatal(key, s)
		}
		if key == "toggle.start" {
			run("toggle.stop", true)
		} else {
			catalogOK(t, skillProcess(t, p, "stop").Run())
		}
	}
	// Use a separate history for the synthetic transcript and its sidecar.
	p, _ = startFixture(t)
	n := catalogFixture(t, p.home)
	n.Session = "trailmix-" + n.Date
	catalogOK(t, saveMeeting(p, n))
	putCatalog(t, n.Path, "<!-- trailmix: meeting "+n.ID+" -->\n# Planning\n")
	putCatalog(t, n.Directory+"/transcription/status.json", `{"meeting_id":"`+catalogID+`","state":"complete"}`)
	saved := recapView{MeetingID: n.ID, RecapID: otherID, Markdown: "Saved only", Path: n.Directory + "/recaps/" + otherID + "/result.json"}
	catalogOK(t, meeting.WriteJSON(n.Directory+"/recaps/latest.json", saved))
	assistant := p.home + "/bin/opencode"
	catalogOK(t, os.WriteFile(assistant, []byte("#!/bin/sh\necho called >> "+p.home+"/calls\nexit 1\n"), 0700))
	putCatalog(t, p.home+"/config/trailmix/settings.json", `{"assistant":{"command":["`+assistant+`"]},"recap":{"auto_name":false,"enabled":false}}`)
	before := catalogTree(t, p.home)
	if !strings.Contains(run("recap.show", true), "Saved only") {
		t.Fatal("missing saved result")
	}
	run("transcript", true)
	run("transcript.output", true)
	if before != catalogTree(t, p.home) {
		t.Fatal("display wrote files")
	}
	run("transcript.export", true)
	if _, err := os.Stat(sidecarPath(n, "transcript")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(run("recap.latest", true), "Saved only") || !strings.Contains(run("recap.status", true), "ready") {
		t.Fatal("saved recap or job repair missing")
	}
	if _, err := os.Stat(p.home + "/calls"); !os.IsNotExist(err) {
		t.Fatal("unexpected assistant call")
	}
	run("ask.question", false)
	run("ask.stdin", false)
	calls, err := os.ReadFile(p.home + "/calls")
	if err != nil || string(calls) != "called\ncalled\n" || len(ops) != 0 {
		t.Fatal("assistant calls or remaining examples", string(calls), err, ops)
	}
}
