package recorder

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/cwebley/trailmix/internal/cliout"
	"github.com/cwebley/trailmix/internal/meeting"
	"github.com/cwebley/trailmix/internal/navigation"
	"golang.org/x/term"
)

func pickMeeting(home string) error {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stderr.Fd())) {
		return errors.New("terminal_required: use meetings list --json")
	}
	report, err := (catalogQuery{home: home}).discover()
	if err != nil {
		return err
	}
	id, err := chooseMeeting(report, os.Stdin, os.Stderr)
	if err != nil {
		return err
	}
	if _, err := (catalogQuery{home: home, id: id}).discover(); err != nil {
		return err
	}
	_, err = fmt.Println(id)
	return err
}

func chooseMeeting(report catalogReport, in io.Reader, out io.Writer) (string, error) {
	rows := *report.Meetings
	if len(rows) == 0 {
		return "", errors.New("not_found")
	}
	if report.Partial {
		fmt.Fprintln(out, "Some meeting metadata is incomplete.")
	}
	for i, row := range rows {
		fmt.Fprintf(out, "%d  %s  %s  %s\n", i+1, row.Date, row.ID, row.Title)
	}
	fmt.Fprint(out, "Meeting number (Enter to cancel): ")
	line, err := bufio.NewReader(in).ReadString('\n')
	s := strings.TrimSpace(line)
	if err != nil || s == "" || s == "q" {
		return "", errors.New("cancelled")
	}
	n, err := strconv.Atoi(s)
	if err != nil || n < 1 || n > len(rows) || strconv.Itoa(n) != s {
		return "", errors.New("invalid_selection")
	}
	return rows[n-1].ID, nil
}

func historicalFile(path string) ([]byte, string) {
	d, problem := openCatalogDir(filepath.Dir(path))
	if problem != "" {
		return nil, problem
	}
	defer d.Close()
	return d.read(filepath.Base(path), 32<<20)
}

func historicalNote(home, id string) (meetingNote, string, error) {
	return exactSavedNote(home, id, true)
}

func exactSavedNote(home, id string, requireTmux bool) (meetingNote, string, error) {
	var n meetingNote
	if !meeting.ValidID(id) {
		return n, "", errors.New("invalid_id")
	}
	records, conflicts, _, err := associations(home)
	if err != nil {
		return n, "", err
	}
	a, ok := records[id]
	if conflicts[id] {
		return n, "", errors.New("identity_conflict")
	}
	if !ok {
		return n, "", errors.New("not_found")
	}
	if a.problem != "" {
		return n, "", errors.New(a.problem)
	}
	ref := a.note
	n.Target = navigation.Target{ID: ref.ID, Path: ref.Path, Date: ref.Date, Session: a.session, Window: a.window}
	n.Title, n.Directory, n.StartedAt = ref.Title, ref.Directory, ref.StartedAt
	// Nonlocal JSON offsets can decode to distinct Location pointers.
	n.StartedAt = n.StartedAt.UTC()
	if a.prep != nil && n.Directory == "" {
		n.Session = "trailmix-" + n.Date
		n.Window = a.prep.CreatedAt.Format("15:04")
	}
	if n.Date == "" || (requireTmux && n.Session != "trailmix-"+n.Date) || n.Path == "" || strings.ContainsAny(n.Path, "\r\n\t") {
		return n, "", errors.New("invalid_association")
	}
	data, problem := historicalFile(n.Path)
	if problem == "invalid" {
		return n, "", errors.New("note_path_invalid: need a regular note up to 32 MiB without symbolic or hard links")
	}
	if problem != "" {
		return n, "", errors.New("note_unavailable")
	}
	body := string(data)
	if strings.Count(body, "<!-- trailmix: meeting ") != 1 || !strings.Contains("\n"+body+"\n", "\n<!-- trailmix: meeting "+id+" -->\n") {
		return n, "", errors.New("invalid_note_identity")
	}
	return n, digestText(data), nil
}

func openHistorical(p paths, id string) error {
	note, _, err := exactSavedNote(p.home, id, false)
	if err != nil {
		return err
	}
	if err := navigateSaved(p, note); err != nil {
		return err
	}
	return cliout.JSON(note, false)
}

func navigateSaved(p paths, note meetingNote) error {
	id := note.ID
	plan, err := planWorkspace(p)
	if err != nil {
		return err
	}
	guard, err := historicalLock(p, id)
	if err != nil {
		return err
	}
	defer guard.Close()
	if err := plan.navigate(p, note, true, true, nil); err != nil {
		var selection *rexSelectionError
		if errors.As(err, &selection) || errors.Is(err, errRexLaunchUnknown) {
			return fmt.Errorf("navigation_failed: %w", err)
		}
		return fmt.Errorf("navigation_failed: %w; note: %s; retry with trailmix open --meeting %s", err, note.Path, id)
	}
	return nil
}

func historicalLock(p paths, id string) (*os.File, error) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	return artifactLock(ctx, p, id)
}

type savedSelection struct {
	note                       meetingNote
	view                       recapView
	latest, digest, noteDigest string
}

func selectSaved(home, id string) (savedSelection, error) {
	var s savedSelection
	var err error
	s.note, s.noteDigest, err = exactSavedNote(home, id, false)
	if err != nil {
		return s, err
	}
	if s.note.Directory == "" {
		return s, errNoRecap
	}
	root := filepath.Join(s.note.Directory, "recaps")
	s.latest = filepath.Join(root, "latest.json")
	data, problem := historicalFile(s.latest)
	if problem != "" {
		if problem == "missing" {
			return s, errNoRecap
		}
		return s, errors.New("recap_unavailable")
	}
	v := &s.view
	if !decodeCatalog(data, v) || v.MeetingID != id || !meeting.ValidID(v.RecapID) || v.Path != filepath.Join(root, v.RecapID, "result.json") || strings.TrimSpace(v.Markdown) == "" {
		return s, errors.New("invalid_saved_recap")
	}
	// A guarded title change may have moved the note since generation.
	v.NotePath = s.note.Path
	s.digest = digestText(data)
	return s, nil
}

func savedRecapCommand(p paths, args []string) error {
	jsonOutput := len(args) == 3 && args[0] == "show" && args[2] == "--json"
	if len(args) != 2 && !jsonOutput {
		return errors.New("invalid_arguments")
	}
	id := args[1]
	s, err := selectSaved(p.home, id)
	if err != nil {
		return err
	}
	summary := struct {
		MeetingID string `json:"meeting_id"`
		RecapID   string `json:"recap_id"`
		Markdown  string `json:"markdown,omitempty"`
		Applied   bool   `json:"applied,omitempty"`
	}{MeetingID: id, RecapID: s.view.RecapID}
	if args[0] == "show" {
		if jsonOutput {
			summary.Markdown = s.view.Markdown
			return cliout.JSON(summary, false)
		}
		_, err := fmt.Println(s.view.Markdown)
		return err
	}
	navGuard, err := navigationLock(p, false)
	if err != nil {
		return err
	}
	defer navGuard.Close()
	target, err := restoreOwner(p, navGuard, s.note)
	if err != nil {
		return err
	}
	guard, err := historicalLock(p, id)
	if err != nil {
		return err
	}
	defer guard.Close()
	again, err := restoreOwner(p, navGuard, s.note)
	if err != nil {
		return errors.Join(stateChanged, err)
	}
	if again != target {
		return stateChanged
	}
	current, err := selectSaved(p.home, id)
	if err != nil || current != s {
		return stateChanged
	}
	if err := target.Restore(s.note.Target, s.latest, s.digest, s.noteDigest); err != nil {
		return err
	}
	summary.Applied = true
	return cliout.JSON(summary, false)
}
