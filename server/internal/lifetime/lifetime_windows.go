// Package lifetime ties the processes the server starts to its own life.
package lifetime

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// BindChildren puts this process in a job object that Windows ends, with
// every process in it, once its last handle closes: as this process exits,
// however it exits. Processes this one starts from then on join the job, so
// none outlives the server. The handle is left open for that reason, and is
// not inheritable, so no child keeps the job alive.
func BindChildren() error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return err
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{
		BasicLimitInformation: windows.JOBOBJECT_BASIC_LIMIT_INFORMATION{LimitFlags: windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE},
	}
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil { //nolint:gosec // Windows reads the limits from info
		_ = windows.CloseHandle(job)
		return err
	}
	if err := windows.AssignProcessToJobObject(job, windows.CurrentProcess()); err != nil {
		_ = windows.CloseHandle(job)
		return err
	}
	return nil
}
