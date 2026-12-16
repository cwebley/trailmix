package recorder

import (
	"os"
	"os/exec"
	"path/filepath"

	"github.com/cwebley/trailmix/internal/navigation"
)

// Hotkey launchers may not inherit Rex's PATH addition. Never search a
// relative directory or ask the server to resolve the editor executable.
func rexExecutable(find func(string) (string, error)) (string, error) {
	if path, err := find("rex"); err == nil && safeAbsolute(path) {
		return path, nil
	}
	home, err := os.UserHomeDir()
	if err != nil || !safeAbsolute(home) {
		return "", errLocalRex
	}
	return exec.LookPath(filepath.Join(home, "Library/Application Support/com.superlogical.rex/RexServer/Versions/Current/Rex Server.app/Contents/MacOS/rex"))
}

func installedRex(override *string, expected string) (rexNative, error) {
	endpoint, err := localRexEndpoint(override)
	if err != nil || expected != "" && endpoint != expected {
		return rexNative{}, errLocalRex
	}
	binary, err := rexExecutable(navigation.Find)
	if err != nil {
		return rexNative{}, errLocalRex
	}
	nvim, err := navigation.Find("nvim")
	if err != nil {
		return rexNative{}, err
	}
	x, err := resolveLocalRex(binary, &endpoint, nvim)
	if err != nil {
		return rexNative{}, err
	}
	return backgroundRex(x), nil
}

// The controlled 1.0.1 revision 31 trial covered both creation commands
// independently. It did not establish a local app identity for selection.
func backgroundRex(x rexNative) rexNative {
	x.firstBackground = true
	x.laterBackground = true
	return x
}
