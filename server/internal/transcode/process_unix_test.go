//go:build !windows

package transcode

import (
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/uid"
)

// A server that died without Close left its encoders, most of them stopped;
// the next one kills them, sparing another instance's.
func TestKillOrphansSparesOtherCaches(t *testing.T) {
	base := t.TempDir()
	stopped := func(root string) *exec.Cmd {
		out := filepath.Join(root, uid.N(1).String(), "0-0", "encoder.m3u8")
		must(t, os.MkdirAll(filepath.Dir(out), 0o750))
		must(t, os.WriteFile(out, nil, 0o600))
		cmd := exec.Command("tail", "-f", out) //nolint:gosec // temp path
		must(t, cmd.Start())
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
		must(t, cmd.Process.Signal(syscall.SIGSTOP))
		return cmd
	}
	ours, theirs := stopped(filepath.Join(base, "a")), stopped(filepath.Join(base, "a-demo"))
	must(t, KillOrphans(filepath.Join(base, "a")))
	gone := make(chan struct{})
	go func() { _ = ours.Wait(); close(gone) }()
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Fatal("the stopped orphan survived")
	}
	if theirs.Process.Signal(syscall.Signal(0)) != nil {
		t.Fatal("killed another cache's encoder")
	}
	must(t, KillOrphans(filepath.Join(base, "none")))
}
