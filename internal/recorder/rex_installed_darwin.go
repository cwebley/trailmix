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
	return resolveLocalRex(binary, &endpoint, nvim)
}
