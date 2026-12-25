package sysinfo

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

var defaultTimeZone = windows.NewLazySystemDLL("icu.dll").NewProc("ucal_getDefaultTimeZone")

// TimeZone is the IANA name of the zone Windows keeps local time in, which
// Go follows there whatever TZ says, as Windows' own ICU names it; empty
// where Windows has no ICU (before Windows 10 1903) or ICU fails.
func TimeZone() string {
	if defaultTimeZone.Find() != nil {
		return ""
	}
	var buf [128]uint16
	var status int32
	r, _, _ := defaultTimeZone.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&status))) //nolint:gosec // ICU fills buf and status
	n := int(int32(r))                                                                                                     //nolint:gosec // ICU returns an int32 length
	if status > 0 || n <= 0 || n > len(buf) {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}
