//go:build !windows

package faketool

import (
	"errors"
	"syscall"
)

// Alive reports whether the process pid still runs.
func Alive(pid int) bool { return !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) }

// Kill ends the process pid, if it runs.
func Kill(pid int) { _ = syscall.Kill(pid, syscall.SIGKILL) }
