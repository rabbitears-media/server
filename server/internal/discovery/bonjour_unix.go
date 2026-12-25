//go:build !windows

package discovery

import (
	"context"
	"os"
	"os/exec"
	"time"
)

// toolHint says how to install a Bonjour tool.
const toolHint = "on Linux install avahi-utils and run avahi-daemon"

// leash runs its arguments as a command that is terminated once fd 3 reaches
// end of file, which happens when every holder of the pipe's write end has
// closed it or died. A background job's stdin is /dev/null, hence fd 3.
const leash = `"$@" 3<&- &
pid=$!
{ read -r _ <&3; kill "$pid"; } &
watcher=$!
wait "$pid"
kill "$watcher"`

// start runs the tool at path with args on a leash held by this process,
// so it stops however the server exits. release lets go of the leash.
func start(ctx context.Context, path string, args []string) (cmd *exec.Cmd, release func(), err error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	//nolint:gosec // path is a Bonjour tool and the arguments a server name, port and id
	cmd = exec.CommandContext(ctx, "/bin/sh", append([]string{"-c", leash, "sh", path}, args...)...)
	cmd.ExtraFiles = []*os.File{r}
	cmd.Cancel = w.Close
	cmd.WaitDelay = 5 * time.Second
	err = cmd.Start()
	_ = r.Close()
	if err != nil {
		_ = w.Close()
		return nil, nil, err
	}
	return cmd, func() { _ = w.Close() }, nil
}
