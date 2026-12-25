package sysinfo

import (
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// x/sys/windows wraps neither call.
var (
	getSystemTimes       = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetSystemTimes")
	globalMemoryStatusEx = windows.NewLazySystemDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx")
)

func cpuModel() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer func() { _ = k.Close() }()
	m, _, _ := k.GetStringValue("ProcessorNameString")
	return strings.TrimSpace(m)
}

// memoryStatusEx is kernel32's MEMORYSTATUSEX.
type memoryStatusEx struct {
	length    uint32
	_         uint32 // memory load
	totalPhys uint64
	availPhys uint64
	_         [5]uint64 // page file, virtual and extended virtual
}

func memoryStatus() (memoryStatusEx, error) {
	m := memoryStatusEx{length: uint32(unsafe.Sizeof(memoryStatusEx{}))}
	if ok, _, err := globalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m))); ok == 0 { //nolint:gosec // kernel32 fills the MEMORYSTATUSEX
		return memoryStatusEx{}, err
	}
	return m, nil
}

func memoryTotal() uint64 {
	m, _ := memoryStatus()
	return m.totalPhys
}

func memoryUsed() (uint64, error) {
	m, err := memoryStatus()
	return m.totalPhys - m.availPhys, err
}

// cpuMeter holds the previous GetSystemTimes reading. Windows counts CPU
// time since boot, so the share is of the time between two readings; the
// first reading's is since boot.
type cpuMeter struct{ busy, total uint64 }

func (m *cpuMeter) read(int) (float64, error) {
	var idle, kernel, user windows.Filetime
	if ok, _, err := getSystemTimes.Call(uintptr(unsafe.Pointer(&idle)), uintptr(unsafe.Pointer(&kernel)), uintptr(unsafe.Pointer(&user))); ok == 0 { //nolint:gosec // kernel32 fills the FILETIMEs
		return 0, err
	}
	return m.next(ticks(idle), ticks(kernel), ticks(user)), nil
}

// next takes the times of all cores since boot, the kernel's including
// the idle.
func (m *cpuMeter) next(idle, kernel, user uint64) float64 {
	total := kernel + user
	busy := total - idle
	dBusy, dTotal := busy-m.busy, total-m.total
	m.busy, m.total = busy, total
	if dTotal == 0 {
		return 0
	}
	return min(100*float64(dBusy)/float64(dTotal), 100)
}

func ticks(t windows.Filetime) uint64 {
	return uint64(t.HighDateTime)<<32 | uint64(t.LowDateTime)
}
