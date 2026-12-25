//go:build !windows

package main

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/uid"
)

func TestShutsDownCleanlyOnSignal(t *testing.T) {
	for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGINT} {
		t.Run(sig.String(), func(t *testing.T) {
			cmd, exited, addr := serve(t, t.TempDir())
			if err := cmd.Process.Signal(sig); err != nil {
				t.Fatal(err)
			}
			select {
			case err := <-exited:
				if err != nil {
					t.Fatalf("exit: %v", err)
				}
			case <-time.After(10 * time.Second):
				t.Fatal("still running 10 s after the signal")
			}
			if c, err := net.Dial("tcp", addr); err == nil {
				_ = c.Close()
				t.Fatal("still listening")
			}
		})
	}
}

// A conversion's encoder left by a server that died, as one stopped for a
// live transcode is, goes when the next server starts.
func TestStartKillsAnOrphanedConversion(t *testing.T) {
	dir := t.TempDir()
	part := filepath.Join(dir, "cache", "downloads", uid.N(1).String()+".mp4.part")
	if err := os.MkdirAll(filepath.Dir(part), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(part, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	orphan := exec.Command("tail", "-f", part) //nolint:gosec // temp path
	if err := orphan.Start(); err != nil {
		t.Fatal(err)
	}
	gone := make(chan struct{})
	go func() { _ = orphan.Wait(); close(gone) }()
	t.Cleanup(func() { _ = orphan.Process.Kill(); <-gone })
	if err := orphan.Process.Signal(syscall.SIGSTOP); err != nil {
		t.Fatal(err)
	}
	serve(t, dir)
	select {
	case <-gone:
	case <-time.After(5 * time.Second):
		t.Fatal("the orphaned conversion survived the next start")
	}
}
