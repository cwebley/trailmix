package settings

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestInheritableRestrictions(t *testing.T) {
	for _, rule := range []string{"everyone deny add_file,directory_inherit,only_inherit", "everyone deny write,file_inherit,only_inherit"} {
		t.Run(rule, func(t *testing.T) {
			path := fixture(t, "")
			parent, missing := os.Getenv("XDG_CONFIG_HOME"), filepath.Dir(path)
			if strings.Contains(rule, "file_inherit") {
				parent, missing = filepath.Dir(path), path+".lock"
			}
			must(t, os.MkdirAll(parent, 0700))
			p, err := Propose(Edit{"microphone", "mic"})
			must(t, err)
			if out, err := exec.Command("/bin/chmod", "+a", rule, parent).CombinedOutput(); err != nil {
				t.Fatalf("chmod: %s: %v", out, err)
			}
			err = p.Apply()
			must(t, exec.Command("/bin/chmod", "-N", parent).Run())
			if err == nil || !strings.Contains(err.Error(), "inheritable restrictions") {
				t.Fatal(err)
			}
			if _, err := os.Lstat(missing); !os.IsNotExist(err) {
				t.Fatal("created restricted destination", err)
			}
			must(t, Run([]string{"set", "microphone", "mic"}))
		})
	}
}

func TestDeniedChildRemoval(t *testing.T) {
	path := fixture(t, "{}")
	dir := filepath.Dir(path)
	p, err := Propose(Edit{"assistant.command", `["SECRET"]`})
	must(t, err)
	must(t, exec.Command("/bin/chmod", "+a", "everyone deny delete_child", dir).Run())
	err = p.Apply()
	must(t, exec.Command("/bin/chmod", "-N", dir).Run())
	if err == nil || !strings.Contains(err.Error(), "removal of children") {
		t.Fatal(err)
	}
	files, err := os.ReadDir(dir)
	must(t, err)
	if len(files) != 1 || content(t, path) != "{}" {
		t.Fatal("unexpected settings files", files)
	}
	must(t, Run([]string{"set", "microphone", "mic"}))
}

func TestManagedACL(t *testing.T) {
	for _, rule := range []string{"everyone allow read,file_inherit", "everyone allow write,file_inherit", "everyone deny delete"} {
		t.Run(rule, func(t *testing.T) {
			path := fixture(t, "{}")
			dir := filepath.Dir(path)
			chmod := func(args ...string) {
				t.Helper()
				if out, err := exec.Command("/bin/chmod", args...).CombinedOutput(); err != nil {
					t.Fatalf("chmod: %s: %v", out, err)
				}
			}
			p, err := Propose(Edit{"microphone", "mic"})
			must(t, err)
			chmod("+a", rule, dir)
			defer chmod("-N", dir)
			if strings.Contains(rule, "deny") {
				must(t, p.Apply())
				return
			}
			// Verify the actual inherited ACL on a mode-0600 file too.
			f, err := os.CreateTemp(dir, "empty-")
			must(t, err)
			defer f.Close()
			if err := checkACL(f); err == nil || !strings.Contains(err.Error(), "grants") {
				t.Fatal("missed inherited grant", err)
			}
			if err := p.Apply(); err == nil || !strings.Contains(err.Error(), "manually") {
				t.Fatal(err)
			}
			if content(t, path) != "{}" {
				t.Fatal("edited ACL-managed source")
			}
			if _, err := os.Stat(path + ".lock"); !os.IsNotExist(err) {
				t.Fatal(err)
			}
		})
	}
}
