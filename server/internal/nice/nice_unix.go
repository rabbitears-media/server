//go:build !windows

// Package nice runs programs at the lowest CPU priority, so background work
// such as thumbnails never slows live playback.
package nice

import (
	"context"
	"os/exec"
)

// Command is exec.CommandContext(ctx, name, args...) under nice -n 19.
func Command(ctx context.Context, name string, args ...string) *exec.Cmd {
	//nolint:gosec // callers pass a fixed program and their own arguments
	return exec.CommandContext(ctx, "nice", append([]string{"-n", "19", name}, args...)...)
}
