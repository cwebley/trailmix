package recorder

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/cwebley/trailmix/internal/settings"
)

// The private envelope makes an older CLI fail closed. The ordinary commands
// keep their original output and active-writer behavior. Only this caller
// needs a receipt before launch (even if awaiting capture or navigation fails).
type startConsent struct{ backend, revision string }

func panelStart(p paths, args []string) error {
	if len(args) < 3 || args[0] == "" || os.Getenv("TRAILMIX_DISABLE_LAUNCHER_ACTIONS") != "" {
		return stateChanged
	}
	c := startConsent{args[0], args[1]}
	switch {
	case len(args) == 3 && args[2] == "quick" && c.revision == "":
		return quick(p, c)
	case len(args) == 5 && args[2] == "start" && args[3] == "--meeting" && validPreparedID(args[4]) && c.revision != "":
		p.meetingID = args[4]
		return startPrepared(p, c)
	}
	return stateChanged
}

func (c startConsent) check(cfg settings.Settings, id writerIdentity) error {
	if c.backend == "" {
		return nil
	}
	if cfg.Transcription.Validate() != nil || c.backend != cfg.Transcription.Backend || !id.valid() {
		return stateChanged
	}
	return nil
}

func (c startConsent) receipt(id writerIdentity) error {
	if c.backend == "" {
		return nil
	}
	return json.NewEncoder(os.Stdout).Encode(id)
}

func (a association) panelRevision(upcoming bool) string {
	return fmt.Sprintf("%x%x:%t", a.digest, a.prepDigest, upcoming)
}

func matchesSelection(a association, revision string, now time.Time) bool {
	if a.prep == nil || a.prep.Intent != "prepared" {
		return false
	}
	future, problem := a.prep.Schedule.upcoming(now)
	return problem == "" && revision == a.panelRevision(future)
}
