// Package nice runs programs at the lowest CPU priority, so background work
// such as thumbnails never slows live playback.
package nice

import (
	"context"
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// Command is exec.CommandContext(ctx, name, args...) started in Windows'
// idle priority class, as Windows has no nice.
func Command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // callers pass a fixed program and their own arguments
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.IDLE_PRIORITY_CLASS}
	return cmd
}
