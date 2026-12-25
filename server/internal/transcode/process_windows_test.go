package transcode

import (
	"os"
	"os/exec"
	"testing"

	"golang.org/x/sys/windows"
)

// A conversion runs at Windows' idle priority, below live transcodes.
func TestLowerPriorityIsIdle(t *testing.T) {
	//nolint:gosec // re-runs this test binary
	cmd := exec.Command(os.Args[0], "-test.run=^TestPauseHoldsAProcessUntilResume$")
	cmd.Env = append(os.Environ(), ticker+"=1")
	must(t, cmd.Start())
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	lowerPriority(cmd.Process)
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(cmd.Process.Pid)) //nolint:gosec // a pid is positive
	must(t, err)
	defer func() { _ = windows.CloseHandle(h) }()
	if class, err := windows.GetPriorityClass(h); err != nil || class != windows.IDLE_PRIORITY_CLASS {
		t.Fatalf("priority class %#x, %v", class, err)
	}
}
