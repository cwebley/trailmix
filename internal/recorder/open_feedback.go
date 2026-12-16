package recorder

import (
	"fmt"
	"io"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// The CLI may print paths, titles or tool errors. Never forward those
// strings to AppKit. Only project a successful, verified manual target.
var rexReadyLine = regexp.MustCompile(`^Rex editor ready for "(?:[^"\\\r\n]|\\.)*" \((trailmix-[0-9]{4}-[0-9]{2}-[0-9]{2})\); tab selection unavailable\. In Rex, select session session:([a-f0-9-]+) and tab window:([a-f0-9-]+) manually$`)

var tmuxReadyLine = regexp.MustCompile(`^Existing tmux editor ready for "(?:[^"\\\r\n]|\\.)*"; select trailmix-[0-9]{4}-[0-9]{2}-[0-9]{2} window \$[0-9]+:@[0-9]+ pane %[0-9]+ manually$`)

const openContextChanged = "Could not open notes. Launch context changed. Quit and relaunch."
const openFailed = "Could not open notes. Check the workspace with trailmix doctor."

const openUnspecified = "Notes opened. Check the workspace for the meeting tab."

const openClosed = "Rex editor confirmed closed. Another Open may create a replacement."

// Exact historical Open reports the same path twice, first quoted, then raw.
func confirmedClosure(line, id string) bool {
	if strings.ContainsAny(line, "\r\n") {
		return false
	}
	body, ok := strings.CutPrefix(line, "trailmix: navigation_failed: meeting "+id+" at ")
	if !ok {
		return false
	}
	quoted, err := strconv.QuotedPrefix(body)
	if err != nil {
		return false
	}
	path, err := strconv.Unquote(quoted)
	return err == nil && strings.HasPrefix(path, "/") &&
		body == fmt.Sprintf("%q: Rex editor confirmed closed; retry to open; note: %s; retry with trailmix open --meeting %s", path, path, id)
}

type openDiagnostic struct {
	rexOutput
	complete bool
}

// A nonzero CLI exit masks WaitDelay and pipe errors. Track EOF in the
// stderr copy itself before trusting a confirmed-closure diagnostic.
func (d *openDiagnostic) ReadFrom(r io.Reader) (int64, error) {
	n, err := io.Copy(&d.rexOutput, r)
	d.complete = err == nil
	return n, err
}

func openFeedback(cmd *exec.Cmd, id string) string {
	var diagnostic openDiagnostic
	cmd.Stderr = &diagnostic
	// A terminal descendant retaining stderr must not keep the UI busy forever.
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	line := strings.TrimSuffix(diagnostic.buf.String(), "\n")
	if err == exec.ErrWaitDelay {
		// The CLI succeeded, but the diagnostic may be incomplete.
		return openUnspecified
	}
	if err != nil {
		if exit, ok := err.(*exec.ExitError); ok && exit.ExitCode() == 1 && diagnostic.complete && !diagnostic.overflow && confirmedClosure(line, id) {
			return openClosed
		}
		return openFailed
	}
	if diagnostic.complete && !diagnostic.overflow {
		if line == "" {
			return "Notes opened"
		}
		if parts := rexReadyLine.FindStringSubmatch(line); parts != nil && rexUUID.MatchString(parts[2]) && rexUUID.MatchString(parts[3]) {
			return "In Rex, select " + parts[1] + " tab " + parts[3] + " manually."
		}
		if tmuxReadyLine.MatchString(line) {
			return "Select the existing meeting pane in tmux manually."
		}
	}
	return openUnspecified
}
