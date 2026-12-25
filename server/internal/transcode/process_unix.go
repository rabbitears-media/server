//go:build !windows

package transcode

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"syscall"
)

// pause stops p where it is until resume.
func pause(p *os.Process) error { return p.Signal(syscall.SIGSTOP) }

func resume(p *os.Process) error { return p.Signal(syscall.SIGCONT) }

// lowerPriority gives p the lowest CPU priority.
func lowerPriority(p *os.Process) { _ = syscall.Setpriority(syscall.PRIO_PROCESS, p.Pid, 19) }

// KillOrphans kills every process whose arguments name a path under root:
// the encoders of a server that died without Close, stopped ones included.
func KillOrphans(root string) error {
	pattern := "(^| )" + regexp.QuoteMeta(filepath.Clean(root)+string(filepath.Separator))
	err := exec.Command("pkill", "-KILL", "-f", pattern).Run() //nolint:gosec // the pattern is a quoted server path
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 1 {
		return nil // nothing matched
	}
	return err
}
