package discovery

import (
	"context"
	"os/exec"
	"time"
)

// toolHint says how to install a Bonjour tool.
const toolHint = "put the dns-sd.exe of Apple's Bonjour for Windows on PATH"

// start runs the tool at path with args. Windows has no leash: the server's
// job (lifetime.BindChildren) ends the tool however the server exits.
func start(ctx context.Context, path string, args []string) (cmd *exec.Cmd, release func(), err error) {
	cmd = exec.CommandContext(ctx, path, args...) //nolint:gosec // path is a Bonjour tool and the arguments a server name, port and id
	cmd.WaitDelay = 5 * time.Second
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	return cmd, func() {}, nil
}
