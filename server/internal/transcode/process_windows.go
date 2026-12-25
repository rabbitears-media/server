package transcode

import (
	"errors"
	"os"
	"syscall"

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
	h, err := open(p, windows.PROCESS_SUSPEND_RESUME)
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

// open opens p's process for access, or reports os.ErrProcessDone once
// Wait has reaped p, after which its pid may name another process. Go holds
// p's own handle open until then, so a pid opened before that still
// named p. Signal answers EWINDOWS only while Go holds that handle.
func open(p *os.Process, access uint32) (windows.Handle, error) {
	h, err := windows.OpenProcess(access, false, uint32(p.Pid)) //nolint:gosec // a pid is positive
	if err != nil {
		return 0, err
	}
	if err := p.Signal(syscall.Signal(0)); !errors.Is(err, syscall.EWINDOWS) {
		_ = windows.CloseHandle(h)
		return 0, os.ErrProcessDone
	}
	return h, nil
}

// lowerPriority gives p the lowest CPU priority.
func lowerPriority(p *os.Process) {
	h, err := open(p, windows.PROCESS_SET_INFORMATION)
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
