package recorder

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/cwebley/trailmix/internal/settings"
)

func TestInstalledRexRestoreRejectsUnverifiedServer(t *testing.T) {
	f := newRexLab(t)
	n := f.note("2026-01-01")
	catalogOK(t, f.open(n, true))
	r := f.record(n)
	if r.State != "verified" {
		t.Fatal(r.State)
	}
	f.p.workspaceAdapter = nil
	guard, err := navigationLock(f.p, false)
	catalogOK(t, err)
	defer guard.Close()
	catalogOK(t, os.Remove(f.p.home+"/nvim")) // remove only the fixture symlink
	for _, name := range []string{"nvim", "tmux", "rex"} {
		catalogOK(t, os.WriteFile(f.p.home+"/"+name, []byte("#!/bin/sh\n: > "+f.p.home+"/unexpected\nexit 1\n"), 0700))
	}
	catalogOK(t, os.Rename(r.Endpoint, r.Endpoint+".moved"))
	catalogOK(t, os.Chmod(r.Endpoint+".moved", 0600))
	for _, path := range []string{r.Endpoint, r.Endpoint + ".moved"} {
		catalogOK(t, settings.Run([]string{"set", "workspace.rex_socket", path}))
		_, err := restoreOwner(f.p, guard, n)
		if !errors.Is(err, errRexUncertain) || !strings.Contains(err.Error(), "trailmix recap apply "+n.ID) || f.record(n) != r {
			t.Fatal(err)
		}
		if _, err := os.Stat(f.p.home + "/unexpected"); !os.IsNotExist(err) {
			t.Fatal("contacted a tool")
		}
	}
}

func TestInstalledRexRoute(t *testing.T) {
	f := newRexLab(t)
	f.p.workspaceAdapter = nil
	n := f.note("2026-01-01")
	for _, key := range []string{"TMUX", "TMUX_PANE", "TRAILMIX_TMUX_CLIENT"} {
		t.Setenv(key, "")
	}
	t.Setenv("TMUX_TMPDIR", f.p.home)
	binary := filepath.Join(f.p.home, "Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex")
	catalogOK(t, os.MkdirAll(filepath.Dir(binary), 0700))
	catalogOK(t, os.WriteFile(binary, []byte("#!/bin/sh\nexit 1\n"), 0700))
	if got, err := rexExecutable(func(string) (string, error) { return "", os.ErrNotExist }); err != nil || got != binary {
		t.Fatal(got, err)
	}
	catalogOK(t, os.Symlink(binary, f.p.home+"/rex"))
	catalogOK(t, settings.Run([]string{"set", "workspace.backend", "rex"}))
	catalogOK(t, settings.Run([]string{"set", "workspace.rex_socket", f.p.home + "/missing.sock"}))
	tmux := f.p.home + "/tmux"
	script := func(body string) { catalogOK(t, os.WriteFile(tmux, []byte("#!/bin/sh\n"+body+"\n"), 0700)) }
	script(`echo "unexpected No such file or directory" >&2; exit 1`)
	if err := openHistorical(f.p, n.ID); err == nil || !strings.Contains(err.Error(), "cannot verify tmux editor") {
		t.Fatal(err)
	}
	script(`echo "no server running on /test" >&2; exit 1`)
	if err := openHistorical(f.p, n.ID); err == nil || !strings.Contains(err.Error(), "local Rex 1.0.1") || !strings.Contains(err.Error(), n.Path) || f.record(n).State != "" {
		t.Fatal(err)
	}
	t.Setenv("TMUX", f.p.home+"/missing-tmux,1,1")
	if err := openHistorical(f.p, n.ID); err == nil || !strings.Contains(err.Error(), "cannot verify tmux editor") {
		t.Fatal(err)
	}
}
