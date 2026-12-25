package transcode

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"sync"
	"testing"
	"time"
)

// ticker is set in the child TestPauseHoldsAProcessUntilResume starts,
// which then prints until killed.
const ticker = "TRANSCODE_TEST_TICKER"

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Len()
}

// An encoder paused for a live transcode makes no progress until resumed.
func TestPauseHoldsAProcessUntilResume(t *testing.T) {
	if os.Getenv(ticker) != "" {
		for {
			_, _ = os.Stdout.WriteString("tick\n")
			time.Sleep(5 * time.Millisecond)
		}
	}
	//nolint:gosec // re-runs this test binary
	cmd := exec.Command(os.Args[0], "-test.run=^TestPauseHoldsAProcessUntilResume$")
	cmd.Env = append(os.Environ(), ticker+"=1")
	var out lockedBuffer
	cmd.Stdout = &out
	must(t, cmd.Start())
	t.Cleanup(func() { _ = resume(cmd.Process); _ = cmd.Process.Kill(); _ = cmd.Wait() })
	grows := func(from int) bool {
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			if out.Len() > from {
				return true
			}
		}
		return false
	}
	if !grows(0) {
		t.Fatal("the process never ran")
	}
	must(t, pause(cmd.Process))
	time.Sleep(200 * time.Millisecond) // what it wrote before the pause arrives
	held := out.Len()
	time.Sleep(300 * time.Millisecond)
	if n := out.Len(); n != held {
		t.Fatalf("a paused process wrote %d bytes", n-held)
	}
	must(t, resume(cmd.Process))
	if !grows(held) {
		t.Fatal("a resumed process stayed paused")
	}
}

// Once Wait has reaped a process its pid may name another, which pausing
// must leave alone.
func TestPauseAfterWaitTouchesNothing(t *testing.T) {
	cmd := exec.Command(os.Args[0], "-test.run=^$") //nolint:gosec // the test binary itself
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	if err := pause(cmd.Process); !errors.Is(err, os.ErrProcessDone) {
		t.Fatalf("pause: %v", err)
	}
	if err := resume(cmd.Process); !errors.Is(err, os.ErrProcessDone) {
		t.Fatalf("resume: %v", err)
	}
}
