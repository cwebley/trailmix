package recorder

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/cwebley/trailmix/internal/cliout"
)

func TestWorkspaceReaders(t *testing.T) {
	home, req := preparationFixture(t)
	_, err := req.apply(home)
	catalogOK(t, err)
	// Same short prefix, different full IDs. Write the d1e575d wire shape
	// directly so current writer changes can't silently update this fixture.
	id := func(i int) string { return fmt.Sprintf("%032x", i) }
	write := func(i int, date, session, extra string) {
		path := home + "/" + id(i) + ".md"
		if i != 2 {
			putCatalog(t, path, "<!-- trailmix: meeting "+id(i)+" -->\n")
		}
		putCatalog(t, home+"/meetings/"+id(i)+".json", fmt.Sprintf(`{"id":%q,"path":%q,"date":%q,"session":%q,"window":"09:45"%s}`, id(i), path, date, session, extra))
	}
	const date, session = "2025-01-02", "trailmix-2025-01-02"
	write(1, date, session, ``)
	write(2, date, session, `,"directory":""`)
	write(3, date, session, `,"directory":"`+home+`/legacy"`)
	putCatalog(t, home+"/legacy/transcription/meeting.json", `{"id":"`+id(3)+`"}`)
	write(4, date, session, `,"started_at":"2025-01-02T09:45:00Z","title":"Later"`)
	write(5, date, session, `,"started_at":"2025-01-02T09:45:00Z","directory":"`+home+`/quick"`)
	putCatalog(t, home+"/quick/meeting.json", `{"id":"`+id(5)+`"}`)
	write(6, "2025-02-30", "trailmix-2025-02-30", ``)
	write(7, date, "trailmix-2025-01-03", ``)
	write(8, date, session, ``)
	putCatalog(t, home+"/meetings/"+id(9)+".json", `{"id":"`+id(8)+`"}`)

	root := filepath.Dir(home)
	before := catalogTree(t, root)
	report, err := (catalogQuery{home: home}).discover()
	catalogOK(t, err)
	var output bytes.Buffer
	catalogOK(t, cliout.Write(&output, report, false))
	want := map[string]string{req.id: "not_recorded", id(1): "unknown", id(2): "unknown", id(3): "present", id(4): "unknown", id(5): "present"}
	if !report.Partial || len(*report.Meetings) != len(want) {
		t.Fatal(report.Issues)
	}
	panel := browseMeetings(home, req.now, true)
	if panel.Status != "Partial history" || len(panel.Upcoming) != 1 || panel.Upcoming[0].ID != req.id || len(panel.Recent) != 5 {
		t.Fatal(panel)
	}
	visible := map[string]bool{}
	for _, row := range append(panel.Recent, panel.Upcoming...) {
		visible[row.ID] = true
	}
	for i, row := range *report.Meetings {
		selected, err := chooseMeeting(report, strings.NewReader(fmt.Sprintln(i+1)), io.Discard)
		catalogOK(t, err)
		show, err := (catalogQuery{home: home, id: row.ID}).discover()
		catalogOK(t, err)
		catalogOK(t, cliout.Write(&output, show, false))
		if selected != row.ID || !visible[row.ID] || row.Recording != want[row.ID] || !reflect.DeepEqual(row, *show.Meeting) {
			t.Fatal(row, selected)
		}
		delete(want, row.ID)
		if row.ID == id(2) {
			if row.Note != "missing" {
				t.Fatal(row)
			}
			continue
		}
		n, _, err := historicalNote(home, row.ID)
		catalogOK(t, err)
		if n.ID != row.ID || n.Title != row.Title || n.Session != "trailmix-"+row.Date || row.ID != req.id && n.Window != "09:45" {
			t.Fatal(n)
		}
		if row.ID == id(4) && (n.Title != "Later" || n.StartedAt.IsZero()) {
			t.Fatal(n)
		}
	}
	if len(want) != 0 {
		t.Fatal(want)
	}
	for i, code := range map[int]string{6: "invalid_association", 7: "invalid_association", 8: "identity_conflict", 9: "identity_conflict"} {
		if _, err := (catalogQuery{home: home, id: id(i)}).discover(); err == nil || err.Error() != code {
			t.Fatal(i, err)
		}
		if _, _, err := historicalNote(home, id(i)); err == nil || err.Error() != code {
			t.Fatal(i, err)
		}
	}
	if _, err := (paths{home: home, meetingID: id(1)}).startCandidate(); err == nil || err.Error() != "not_prepared" {
		t.Fatal(err)
	}
	// Captured from ca2adac: list, then show for each full ID in list order.
	golden, err := os.ReadFile("testdata/workspace-v1")
	catalogOK(t, err)
	if !bytes.Equal(output.Bytes(), golden) {
		t.Fatalf("v1 catalog changed:\n%s", output.Bytes())
	}
	if before != catalogTree(t, root) {
		t.Fatal("changed history")
	}
}
