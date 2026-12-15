//go:build !darwin

package recorder

import "errors"

func activateLauncher() error { return errors.New("launcher_unavailable: requires macOS") }
