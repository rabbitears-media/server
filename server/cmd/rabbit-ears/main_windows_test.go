package main

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/windows"

	"github.com/rabbitears-media/server/server/internal/faketool"
)

// A console Ctrl+Break reaches only a process group of its own.
func init() { serveAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NEW_PROCESS_GROUP} }

// Ctrl+Break, or Ctrl+C, at the server's console shuts it down cleanly, as
// SIGINT does elsewhere.
func TestShutsDownCleanlyOnCtrlBreak(t *testing.T) {
	cmd, exited, addr := serve(t, t.TempDir())
	if err := windows.GenerateConsoleCtrlEvent(windows.CTRL_BREAK_EVENT, uint32(cmd.Process.Pid)); err != nil { //nolint:gosec // a pid is positive
		t.Fatal(err)
	}
	select {
	case err := <-exited:
		if err != nil {
			t.Fatalf("exit: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("still running 10 s after Ctrl+Break")
	}
	if c, err := net.Dial("tcp", addr); err == nil {
		_ = c.Close()
		t.Fatal("still listening")
	}
}

// Every process the server starts, its Bonjour advertiser and encoders
// alike, ends with the server however the server ends.
func TestChildrenEndWithTheServer(t *testing.T) {
	bin := t.TempDir()
	faketool.Install(t, bin, "dns-sd")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	cmd, exited, _ := serve(t, t.TempDir())
	pid := 0
	for deadline := time.Now().Add(10 * time.Second); pid == 0; time.Sleep(20 * time.Millisecond) {
		b, _ := os.ReadFile(filepath.Join(bin, "calls.pids")) //nolint:gosec // test temp path
		pid, _ = strconv.Atoi(strings.TrimSpace(string(b)))
		if pid == 0 && time.Now().After(deadline) {
			t.Fatal("the server never started its advertiser")
		}
	}
	t.Cleanup(func() { faketool.Kill(pid) })
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := <-exited; err == nil {
		t.Fatal("the killed server exited cleanly")
	}
	for deadline := time.Now().Add(5 * time.Second); faketool.Alive(pid); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the advertiser outlived the killed server")
		}
	}
}

// The database and the caches beside it live in the local application
// data folder, which Windows never copies between machines.
func TestDBPathIsLocalAppData(t *testing.T) {
	t.Setenv("RABBIT_EARS_DB", "")
	t.Setenv("LOCALAPPDATA", `C:\Users\ada\AppData\Local`)
	t.Setenv("APPDATA", `C:\Users\ada\AppData\Roaming`)
	if got, err := dbPath(); err != nil || got != `C:\Users\ada\AppData\Local\Rabbit Ears\rabbit-ears.db` {
		t.Fatalf("%q %v", got, err)
	}
}
