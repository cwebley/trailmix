package recorder

import (
	"context"
	"errors"
	"strings"
	"time"
)

// No installed transport yet. A snapshot must cover the whole pinned server,
// including apps viewing other sessions. LocalConnection is independent proof
// binding the intended local user's app to this exact connection generation,
// NOT a value asserted by a client or inferred from a label or platform.
type rexClient struct {
	ID, Label, LocalConnection string
	MacApp                     bool
}

type rexClients struct {
	Instance                   string
	Complete, CommandSupported bool
	All                        []rexClient
}

// Only an unambiguous, local, non-launcher application other than Rex has
// a nonempty OtherInstance. Invocation comes from the original caller before
// startup or picker activation, never from a helper's own foreground state.
type rexForeground struct {
	OtherInstance                    string
	Local, Rex, Transient, Ambiguous bool
}

func (f rexForeground) eligible() bool {
	return f.Local && !f.Rex && !f.Transient && !f.Ambiguous && f.OtherInstance != ""
}

type rexSelection struct {
	instance, label string
	invocation      rexForeground
	// Set up a bounded observation, then sample synchronously without waiting.
	foreground func(context.Context) func() rexForeground
	clients    func(context.Context) rexClients
	// Nonblocking proof that the final inventory and connection are still current.
	valid func(instance string, client rexClient) bool
	// The full client's session.select argument schema, or nil if unsupported.
	schema func(context.Context, string) map[string]string
	send   func(ctx context.Context, client, session, window string) error
}

var errRexDenied = errors.New("Rex refused tab selection")

func (s rexSelection) target(ctx context.Context) (rexClient, bool) {
	list := s.clients(ctx)
	var target rexClient
	if !list.Complete || !list.CommandSupported || s.instance == "" || list.Instance != s.instance {
		return target, false
	}
	seen := make(map[string]bool)
	matches := 0
	for _, c := range list.All {
		id, ok := strings.CutPrefix(c.ID, "client:")
		if !ok || !rexUUID.MatchString(id) || seen[c.ID] {
			return rexClient{}, false
		}
		seen[c.ID] = true
		if s.label != "" && c.Label != s.label {
			continue
		}
		if s.label != "" || c.MacApp {
			matches++
			target = c
		}
	}
	return target, matches == 1 && target.MacApp && target.LocalConnection != ""
}

func (s rexSelection) request(parent context.Context, explicit bool, instance string, owner rexOwner, verify func() bool) (bool, error) {
	if s.instance != instance || !explicit && (!s.invocation.eligible() || s.foreground == nil) {
		return false, nil
	}
	ctx, cancel := context.WithTimeout(parent, 2*time.Second)
	defer cancel()
	client, ok := s.target(ctx)
	if !ok || ctx.Err() != nil {
		return false, parent.Err()
	}
	args := s.schema(ctx, client.ID)
	if args["session_id"] != "string" || args["window_id"] != "string" || ctx.Err() != nil {
		return false, parent.Err()
	}
	var sample func() rexForeground
	if !explicit {
		sample = s.foreground(ctx)
		if sample == nil || ctx.Err() != nil {
			return false, parent.Err()
		}
	}
	if again, ok := s.target(ctx); !ok || again != client || ctx.Err() != nil {
		return false, parent.Err()
	}
	if !verify() {
		return false, errRexUncertain
	}
	if ctx.Err() != nil || s.valid == nil || !s.valid(instance, client) {
		return false, parent.Err()
	}
	if !explicit && sample() != s.invocation || ctx.Err() != nil {
		return false, parent.Err()
	}
	// The app may change after this point. Neither a null reply nor a
	// matching server active window confirms what the user can see.
	err := s.send(ctx, client.ID, owner.Session, owner.Window)
	if err == nil {
		err = ctx.Err()
	}
	return true, err
}
