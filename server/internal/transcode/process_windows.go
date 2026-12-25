package transcode

import (
	"os"

	"golang.org/x/sys/windows"
)

// Windows has no SIGSTOP; ntdll's undocumented but long-stable calls
// suspend and resume every thread of a process instead.
var (
	ntSuspendProcess = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtSuspendProcess")
	ntResumeProcess  = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtResumeProcess")
)

// pause stops p where it is until resume.
func pause(p *os.Process) error { return callNT(ntSuspendProcess, p) }

func resume(p *os.Process) error { return callNT(ntResumeProcess, p) }

func callNT(proc *windows.LazyProc, p *os.Process) error {
	h, err := windows.OpenProcess(windows.PROCESS_SUSPEND_RESUME, false, uint32(p.Pid)) //nolint:gosec // a pid is positive
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if err := proc.Find(); err != nil {
		return err
	}
	if st, _, _ := proc.Call(uintptr(h)); st != 0 {
		return windows.NTStatus(st) //nolint:gosec // an NTSTATUS is 32 bits
	}
	return nil
}

// lowerPriority gives p the lowest CPU priority.
func lowerPriority(p *os.Process) {
	h, err := windows.OpenProcess(windows.PROCESS_SET_INFORMATION, false, uint32(p.Pid)) //nolint:gosec // a pid is positive
	if err != nil {
		return
	}
	defer func() { _ = windows.CloseHandle(h) }()
	_ = windows.SetPriorityClass(h, windows.IDLE_PRIORITY_CLASS)
}

// KillOrphans has nothing to kill on Windows: the server holds its
// processes in a job that Windows ends when the server exits, however it
// exits, so no encoder outlives it.
func KillOrphans(string) error { return nil }
