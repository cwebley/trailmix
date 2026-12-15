package recorder

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/cwebley/trailmix/internal/cliout"
	"github.com/cwebley/trailmix/internal/meeting"
)

// Release 1 ignores extra fields on stop. Never use that verb with selectors.
const legacyRejection = `{"live":false,"state":"error","started_at":"0001-01-01T00:00:00Z","elapsed_seconds":0,"error":"unknown recorder command"}`

const (
	probeVerb      = "identity.v1"
	stopVerb       = "stop-targeted.v1"
	controlLimit   = 4096
	controlTimeout = 2 * time.Second
)

type writerIdentity struct {
	MeetingID string `json:"meeting_id,omitempty"`
	Instance  string `json:"instance,omitempty"`
}

func (id writerIdentity) valid() bool {
	token, ok := strings.CutPrefix(id.Instance, "w-")
	return meeting.ValidID(id.MeetingID) && ok && meeting.ValidID(token) && token == strings.ToLower(token)
}

type controlResult struct {
	Result string `json:"result"`
	writerIdentity
}

// A normal struct decode accepts duplicate keys, case aliases and null.
// The control grammar is one flat object of exact, unique string fields.
func controlFields(data []byte) map[string]string {
	dec := json.NewDecoder(bytes.NewReader(data))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil
	}
	fields := make(map[string]string)
	for dec.More() {
		key, err := dec.Token()
		name, ok := key.(string)
		if err != nil || !ok || fields[name] != "" {
			return nil
		}
		var value string
		if dec.Decode(&value) != nil || value == "" {
			return nil
		}
		fields[name] = value
	}
	if tok, err := dec.Token(); err != nil || tok != json.Delim('}') {
		return nil
	}
	if _, err := dec.Token(); err != io.EOF {
		return nil
	}
	return fields
}

func (s *session) handleControl(conn net.Conn) {
	if conn.SetDeadline(time.Now().Add(controlTimeout)) != nil {
		return
	}
	// Legacy clients send one newline-delimited frame and wait for a reply.
	r := bufio.NewReaderSize(conn, controlLimit)
	line, err := r.ReadSlice('\n')
	if err != nil {
		return
	}
	fields := controlFields(line)
	enc := json.NewEncoder(conn)
	switch fields["command"] {
	case "status", "stop":
		if len(fields) != 1 {
			return
		}
		if fields["command"] == "stop" {
			s.stopRecording()
			<-s.finished
		}
		_ = conn.SetWriteDeadline(time.Now().Add(40 * time.Second))
		_ = enc.Encode(s.snapshot())
	case probeVerb, stopVerb, briefVerb:
		// v1 clients half-close. Reject any trailing data before latching.
		if _, err := r.ReadByte(); err != io.EOF {
			return
		}
		if fields["command"] == briefVerb {
			if len(fields) == 1 {
				_ = enc.Encode(s.brief())
			}
			return
		}
		if fields["command"] == probeVerb {
			if len(fields) == 1 {
				_ = enc.Encode(controlResult{probeVerb, s.identity})
			}
			return
		}
		want := writerIdentity{fields["meeting_id"], fields["instance"]}
		if len(fields) != 3 || !want.valid() {
			return
		}
		if want != s.identity {
			_ = enc.Encode(controlResult{Result: "target_mismatch"})
			return
		}
		s.stopRecording()
		_ = enc.Encode(controlResult{"accepted.v1", want})
	default:
		_ = enc.Encode(status{State: "error", Error: "unknown recorder command"})
	}
}

// A nil target is a live probe. No lock, disk fallback, negotiation or retry.
func exchangeControl(socket string, target *writerIdentity, timeout time.Duration) controlResult {
	failure := controlResult{Result: "no_verified_writer"}
	deadline := time.Now().Add(timeout)
	conn, err := net.DialTimeout("unix", socket, timeout)
	if err != nil {
		return failure
	}
	defer conn.Close()
	if conn.SetDeadline(deadline) != nil {
		return failure
	}
	req := map[string]string{"command": probeVerb}
	if target != nil {
		req = map[string]string{"command": stopVerb, "meeting_id": target.MeetingID, "instance": target.Instance}
		failure.Result = "indeterminate_delivery"
	}
	if json.NewEncoder(conn).Encode(req) != nil {
		return failure
	}
	// A legacy peer can already have sent its rejection and closed.
	// Still read the reply if the half-close races that shutdown.
	_ = conn.(*net.UnixConn).CloseWrite()
	data, err := io.ReadAll(io.LimitReader(conn, controlLimit+1))
	if err != nil || len(data) > controlLimit {
		return failure
	}
	// Recognize the exact Release 1 rejection, not a generic error or EOF.
	if string(bytes.TrimSpace(data)) == legacyRejection {
		return controlResult{Result: "unsupported_recorder"}
	}
	fields := controlFields(data)
	if target != nil && len(fields) == 1 && fields["result"] == "target_mismatch" {
		return controlResult{Result: "target_mismatch"}
	}
	id := writerIdentity{fields["meeting_id"], fields["instance"]}
	if len(fields) != 3 || !id.valid() {
		return failure
	}
	if target == nil && fields["result"] == probeVerb {
		return controlResult{"identity", id}
	}
	if target != nil && fields["result"] == "accepted.v1" && id == *target {
		return controlResult{"accepted", id}
	}
	return failure
}

func controlCommand(socket string, args []string) error {
	var target *writerIdentity
	asJSON := args == nil
	if args != nil {
		usageErr := errors.New("usage: trailmix stop --meeting ID --instance TOKEN [--json]")
		target = &writerIdentity{}
		for len(args) > 0 {
			switch {
			case args[0] == "--json" && !asJSON:
				asJSON = true
				args = args[1:]
			case len(args) > 1 && args[0] == "--meeting" && meeting.ValidID(args[1]) && target.MeetingID == "":
				target.MeetingID = args[1]
				args = args[2:]
			case len(args) > 1 && args[0] == "--instance" && args[1] != "" && target.Instance == "":
				target.Instance = args[1]
				args = args[2:]
			default:
				return usageErr
			}
		}
		if !target.valid() {
			return usageErr
		}
	}
	result := exchangeControl(socket, target, controlTimeout)
	if asJSON {
		if err := cliout.JSON(result, false); err != nil {
			return err
		}
	}
	if result.Result != "identity" && result.Result != "accepted" {
		return errors.New(result.Result)
	}
	if !asJSON {
		fmt.Println("Stop accepted. Finalization is not confirmed.")
	}
	return nil
}
