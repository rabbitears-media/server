// Package faketool stands in for an external program in tests on every
// system, Windows included, where a shell script cannot: the running test
// binary, copied under the program's name, records each run and lingers.
package faketool

import (
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// marker beside a copy tells Main that the binary runs as the fake.
const marker = ".faketool"

// Install copies the test binary into dir as the program name and returns
// its path. Each run of the copy appends its pid as a line to
// dir/calls.pids and its arguments, each in angle brackets, as a line to
// dir/calls, then sleeps 30 s. The package's TestMain must call Main.
func Install(t testing.TB, dir, name string) string {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	bin := filepath.Join(dir, name)
	src, err := os.Open(self) //nolint:gosec // the test binary
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()
	dst, err := os.OpenFile(bin, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o700) //nolint:gosec // a fake tool must be executable
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, marker), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	return bin
}

// Main runs the fake and exits when this binary is a copy Install made;
// otherwise it returns at once.
func Main() {
	self, err := os.Executable()
	if err != nil {
		return
	}
	dir := filepath.Dir(self)
	if _, err := os.Stat(filepath.Join(dir, marker)); err != nil {
		return
	}
	log := filepath.Join(dir, "calls")
	appendLine(log+".pids", fmt.Sprint(os.Getpid()))
	var b strings.Builder
	for _, a := range os.Args[1:] {
		b.WriteString("<" + a + ">")
	}
	appendLine(log, b.String())
	time.Sleep(30 * time.Second)
	os.Exit(0)
}

func appendLine(path, line string) {
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600) //nolint:gosec // beside the fake
	if err != nil {
		os.Exit(2)
	}
	_, _ = fmt.Fprintln(f, line)
	_ = f.Close()
}

// OnlyOnPath leaves on PATH only the folders of the named programs until
// the test ends, as on a host without the Unix tools a shell such as Git
// Bash adds there; it skips the test when one is not installed.
func OnlyOnPath(t testing.TB, names ...string) {
	t.Helper()
	dirs := make([]string, 0, len(names))
	for _, n := range names {
		p, err := exec.LookPath(n)
		if err != nil {
			t.Skip(n + " not installed")
		}
		dirs = append(dirs, filepath.Dir(p))
	}
	t.Setenv("PATH", strings.Join(dirs, string(os.PathListSeparator)))
}
