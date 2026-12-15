package recorder

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

const usageAttemptFixture = `{"id":"` + otherID + `","state":"closed","microphone":{"written_bytes":2880000,"uncertain_bytes":0},"system":{"written_bytes":2880000,"uncertain_bytes":0}}`
const usageFixture = `{"version":1,"meeting_id":"` + catalogID + `","backend":"openai","model":"gpt-live-transcribe","legacy_incomplete":false,"attempts":[` + usageAttemptFixture + `]}`

// Both variants are metadata only. Run under the catalog's no-write, no-key,
// no-network sandbox, with even saved transcript snapshots off limits.
func testUsageCLI(t *testing.T, run func(int, string, ...string) string) {
	t.Helper()
	got := run(0, "", "usage", "--meeting", catalogID, "--json")
	var r usageReport
	catalogOK(t, json.Unmarshal([]byte(got), &r))
	if !strings.HasPrefix(got, `{"schema_version":1,`) || r.Basis != "meeting_date" || r.AttemptDates != "unknown" || r.Assistant != "unavailable" || r.Partial || r.Covered != 1 || r.Subtotal == nil || *r.Subtotal != .034 || len(r.Meetings) != 1 || r.Meetings[0].WrittenMinutes != 2 || !strings.Contains(got, `"replay":false`) {
		t.Fatal(got)
	}
	if got := run(0, "", "usage", "--meeting", catalogID); !strings.Contains(got, "USD 0.034") || !strings.Contains(got, "live closed") {
		t.Fatal(got)
	}
	if got := run(0, "", "usage", "--since", "30d", "--json"); !strings.Contains(got, `"first_date"`) || !strings.Contains(got, "invalid_association") {
		t.Fatal(got)
	}
	run(1, "trailmix: invalid_id\n", "usage", "--meeting", "bad", "--json")
	run(1, "trailmix: not_found\n", "usage", "--meeting", strings.Repeat("c", 32), "--json")
	run(1, "trailmix: invalid_window\n", "usage", "--since", "0d")
	run(1, "trailmix: invalid_arguments\n", "usage", "--meeting", catalogID, "--since", "30d")
}

func TestUsageWindowReplayAndExclusions(t *testing.T) {
	home := t.TempDir()
	n := catalogFixture(t, home)
	live := strings.Replace(usageAttemptFixture, `"closed"`, `"interrupted"`, 1)
	live = strings.Replace(live, `"uncertain_bytes":0`, `"uncertain_bytes":48000`, 1)
	replay := strings.Replace(usageAttemptFixture, otherID, catalogID, 1)
	replay = strings.Replace(replay, `"state"`, `"replay":true,"state"`, 1)
	raw := strings.Replace(usageFixture, usageAttemptFixture, live+","+replay, 1)
	raw = strings.Replace(raw, "false", `true,"legacy_seconds":{"microphone":60}`, 1)
	putCatalog(t, n.Directory+"/transcription/usage.json", raw)
	// Same title and attempt ID in another recording are independent.
	n.ID, n.Directory, n.Date = otherID, home+"/two", "2026-02-08"
	catalogOK(t, saveMeeting(paths{home: home}, n))
	putCatalog(t, n.Directory+"/meeting.json", `{"id":"`+otherID+`"}`)
	dg := strings.NewReplacer(catalogID, otherID, "openai", "deepgram", "gpt-live-transcribe", "nova-3").Replace(usageFixture)
	putCatalog(t, n.Directory+"/transcription/usage.json", dg)
	now := time.Date(2026, 3, 9, 0, 1, 0, 0, time.FixedZone("east", 9*3600))
	q, _, err := parseCatalog(home, []string{"list", "--since", "30d"}, now)
	catalogOK(t, err)
	r, err := reportUsage(q)
	catalogOK(t, err)
	if len(r.Meetings) != 2 || r.Covered != 2 || r.Subtotal == nil || *r.Subtotal != .068 || !r.Partial || len(r.Issues) != 3 || r.Issues[0].Code != "legacy_incomplete" || r.Issues[1].Code != "uncertain_sends" || r.Issues[2].Code != "unknown_rate" {
		t.Fatal(r)
	}
	m := r.Meetings[0]
	if !m.Attempts[1].Replay || m.Attempts[0].Microphone.Uncertain != 48000 || m.LegacySeconds["microphone"] != 60 || r.Meetings[1].Estimate != nil {
		t.Fatal(r)
	}
	for _, date := range []string{"2026-02-07", "2026-03-10", ""} {
		n.Date = date
		catalogOK(t, saveMeeting(paths{home: home}, n))
		r, err = reportUsage(q)
		catalogOK(t, err)
		if len(r.Meetings) != 1 || (date == "") != (len(r.Issues) == 3) {
			t.Fatal(r)
		}
	}
	r, err = reportUsage(catalogQuery{home: home, id: otherID})
	catalogOK(t, err)
	if r.Subtotal != nil || len(r.Meetings) != 1 || r.Issues[0].Code != "unknown_rate" {
		t.Fatal(r)
	}
}

func TestUsageInvalidOrUnavailable(t *testing.T) {
	home := t.TempDir()
	n := catalogFixture(t, home)
	path := n.Directory + "/transcription/usage.json"
	check := func(code string) {
		t.Helper()
		r, err := reportUsage(catalogQuery{home: home, id: n.ID})
		catalogOK(t, err)
		if r.Subtotal != nil || len(r.Meetings) != 0 || !r.Partial || len(r.Issues) != 1 || r.Issues[0].Code != code {
			t.Fatal(r)
		}
	}
	check("ledger_missing")
	catalogOK(t, os.Symlink(n.Path, path))
	check("ledger_invalid")
	catalogOK(t, os.Remove(path))
	for _, pair := range [][2]string{
		{"2880000", `2880000,"written_byteſ":0`},
		{`"closed"`, `"closed","ſtate":"active"`},
		{"2880000", "-2"}, {"2880000", "3"}, {"2880000", "null"}, {"2880000", "9223372036854775808"}, {"2880000", `0,"written_bytes":2`}, {usageAttemptFixture, usageAttemptFixture + "," + usageAttemptFixture}, {`"state"`, `"replay":null,"state"`}, {`"version":1`, `"version":2`},
	} {
		putCatalog(t, path, strings.Replace(usageFixture, pair[0], pair[1], 1))
		check("invalid_ledger")
	}
	putCatalog(t, path, strings.Replace(usageFixture, catalogID, otherID, 1))
	check("identity_conflict")
	putCatalog(t, path, usageFixture)
	putCatalog(t, n.Directory+"/transcription-pin.json", `{}`)
	check("pin_conflict")
}

func TestUsageConcurrentPublication(t *testing.T) {
	home := t.TempDir()
	n := catalogFixture(t, home)
	path := n.Directory + "/transcription/usage.json"
	reserved := strings.NewReplacer("closed", "active", "2880000", "0", `"uncertain_bytes":0`, `"uncertain_bytes":2880000`).Replace(usageFixture)
	putCatalog(t, path, reserved)
	q := catalogQuery{home: home, id: n.ID, beforeRecheck: func() { putCatalog(t, path+".next", usageFixture); catalogOK(t, os.Rename(path+".next", path)) }}
	r, err := reportUsage(q)
	catalogOK(t, err)
	if !r.Partial || r.Subtotal != nil || r.Issues[0].Code != "uncertain_sends" || r.Meetings[0].WrittenMinutes != 0 || r.Meetings[0].Attempts[0].System.Uncertain != 2880000 {
		t.Fatal(r)
	}
	q.beforeRecheck = nil
	r, err = reportUsage(q)
	catalogOK(t, err)
	if r.Partial || r.Covered != 1 || *r.Subtotal != .034 {
		t.Fatal(r)
	}
	q.beforeRecheck = func() { n.Directory = home + "/changed"; catalogOK(t, saveMeeting(paths{home: home}, n)) }
	if _, err := reportUsage(q); err == nil || err.Error() != "state_changed" {
		t.Fatal(err)
	}
}
