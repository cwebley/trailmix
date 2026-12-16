package navigation

import (
	"errors"
	"net"
	"os"
	"testing"
)

func TestTmuxOwnerWithoutExecutable(t *testing.T) {
	home, err := os.MkdirTemp("/tmp", "owner-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(home)
	for _, key := range []string{"TMUX", "TMUX_PANE", "TRAILMIX_TMUX_CLIENT"} {
		t.Setenv(key, "")
	}
	t.Setenv("PATH", home)
	check := func(want error) {
		t.Helper()
		reuse, err := tmuxOwner(home, Target{ID: "synthetic", Path: home + "/note.md"}, func() bool { return true }, func(string) (*Navigator, error) { return nil, nil })
		if reuse != nil || !errors.Is(err, want) {
			t.Fatal("unexpected clearance", err)
		}
	}
	check(nil)
	l, err := net.Listen("unix", home+"/e-test.sock")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	// Isolate unsafe from related and conflict so a title-only check cannot pass.
	if err := os.WriteFile(home+"/nvim", []byte(`#!/bin/sh
echo '{"pid":1234,"generation":1,"related":false,"unsafe":true,"matches":[],"swaps":[]}'
`), 0700); err != nil {
		t.Fatal(err)
	}
	check(errEditor)
}
