package nice

import (
	"context"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

// sleeper is set in the child the test starts, which then idles.
const sleeper = "NICE_TEST_SLEEPER"

func TestMain(m *testing.M) {
	if os.Getenv(sleeper) != "" {
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestCommandStartsAtIdlePriority(t *testing.T) {
	cmd := Command(context.Background(), os.Args[0])
	cmd.Env = append(os.Environ(), sleeper+"=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(cmd.Process.Pid)) //nolint:gosec // a pid is positive
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if class, err := windows.GetPriorityClass(h); err != nil || class != windows.IDLE_PRIORITY_CLASS {
		t.Fatalf("priority class %#x, %v", class, err)
	}
}
