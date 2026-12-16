package recorder

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const simulatedMac = "client:01a10cf3-2655-7e48-9b9c-43dd6612bef8"

func simulatedSelection(action func(rexOwner) error, owner rexOwner) *rexSelection {
	return &rexSelection{
		instance: "original",
		valid: func(instance string, c rexClient) bool {
			return instance == "original" && c.ID == simulatedMac && c.LocalConnection == "attested connection"
		},
		clients: func(context.Context) rexClients {
			return rexClients{"original", true, true, []rexClient{
				{simulatedMac, "desk", "attested connection", true},
				{"client:01a10cf3-2655-7e48-9b9c-43dd6612bef9", "phone", "", false},
				{"client:01a10cf3-2655-7e48-9b9c-43dd6612bef0", "cli", "", false},
			}}
		},
		schema: func(context.Context, string) map[string]string {
			return map[string]string{"session_id": "string", "window_id": "string"}
		},
		send: func(ctx context.Context, client, session, window string) error {
			if _, ok := ctx.Deadline(); !ok || client != simulatedMac || session != owner.Session || window != owner.Window {
				return errors.New("wrong target or unbounded action")
			}
			return action(owner)
		},
	}
}

func TestRexSelectionProof(t *testing.T) {
	for _, fault := range []string{"no app", "phone", "cli", "duplicate label", "two Macs", "unproven", "unsupported", "partial", "schema", "restart", "reconnect", "recycled", "cancel", "moved", "lost during skip", "lost during foreground", "recycled during verify", "denied", "late", "requested"} {
		t.Run(fault, func(t *testing.T) {
			f := newRexFixture(t)
			s := f.selection
			s.label = "desk"
			if fault == "phone" || fault == "cli" {
				s.label = fault
			}
			if fault == "two Macs" {
				s.label = ""
			}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			list := s.clients
			calls := 0
			generation := "attested connection"
			s.valid = func(_ string, c rexClient) bool { return c.LocalConnection == generation }
			inspect := f.inspect
			f.inspect = func(r rexRecord) (rexEvidence, error) {
				if calls == 2 && fault == "recycled during verify" {
					generation = "replacement"
				}
				return inspect(r)
			}
			f.ready = func(rexRecord, bool) {
				if fault == "lost during skip" {
					t.Fatal("stale directions")
				}
			}
			s.clients = func(ctx context.Context) rexClients {
				calls++
				v := list(ctx)
				v.All[0].LocalConnection = generation
				switch fault {
				case "lost during skip":
					f.owner.Editor.Start++
					v.All = nil
				case "no app":
					v.All = nil

				case "duplicate label":
					v.All[1].Label = s.label
				case "two Macs":
					v.All[1].MacApp = true
				case "unproven":
					v.All[0].LocalConnection = ""
				case "unsupported":
					v.CommandSupported = false
				case "partial":
					v.Complete = false
				}
				if calls == 2 {
					switch fault {
					case "restart":
						v.Instance = "replacement"
					case "reconnect":
						v.All[0].ID = "client:01a10cf3-2655-7e48-9b9c-43dd6612bef1"
					case "recycled":
						v.All[0].LocalConnection = "different"
					case "cancel":
						cancel()
					case "moved":
						f.owner.Editor.Start++
					}
				}
				return v
			}
			if fault == "schema" {
				s.schema = func(context.Context, string) map[string]string { return map[string]string{"session_id": "string"} }
			}
			send := s.send
			s.send = func(ctx context.Context, c, s, w string) error {
				if err := send(ctx, c, s, w); err != nil {
					t.Fatal(err)
				}
				switch fault {
				case "denied":
					return errRexDenied
				case "late":
					return context.DeadlineExceeded
				}
				return nil
			}
			if fault == "lost during foreground" {
				s.invocation = rexForeground{Local: true, OtherInstance: "browser"}
				s.foreground = func(context.Context) func() rexForeground {
					f.owner.Editor.Start++
					return func() rexForeground { return s.invocation }
				}
			}
			err := f.run(ctx, paths{home: f.Home}, f.rexBinding, fault != "lost during foreground")
			want := 0
			switch fault {
			case "cancel":
				if !errors.Is(err, context.Canceled) {
					t.Fatal(err)
				}
			case "moved", "lost during skip", "lost during foreground":
				if !errors.Is(err, errRexUncertain) {
					t.Fatal(err)
				}
			case "denied":
				want = 1
				if err == nil || !strings.Contains(err.Error(), "refused") {
					t.Fatal(err)
				}
			case "late":
				want = 1
				if err == nil || !strings.Contains(err.Error(), "may arrive late") {
					t.Fatal(err)
				}
			default:
				if fault == "requested" {
					want = 1
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if f.selections != want || f.launches != 1 || f.record(t).State != "verified" {
				t.Fatal(f.selections, f.launches)
			}
		})
	}
}
