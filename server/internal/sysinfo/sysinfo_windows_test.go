package sysinfo

import (
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestCPUModelFromRegistry(t *testing.T) {
	if m := cpuModel(); m == "" || m != strings.TrimSpace(m) {
		t.Fatalf("%q", m)
	}
}

func TestMemoryFromGlobalMemoryStatus(t *testing.T) {
	total := memoryTotal()
	used, err := memoryUsed()
	if err != nil || total == 0 || used == 0 || used > total {
		t.Fatalf("%d of %d: %v", used, total, err)
	}
}

// The share is of the time between two readings, kernel time counting
// idle time as well.
func TestCPUPercentBetweenTimes(t *testing.T) {
	var m cpuMeter
	if got := m.next(600, 800, 200); got != 40 {
		t.Fatalf("400 busy of 1000 since boot: %v", got)
	}
	if got := m.next(640, 860, 240); got != 60 {
		t.Fatalf("60 busy of 100: %v", got)
	}
	if got := m.next(640, 860, 240); got != 0 {
		t.Fatalf("no time between readings: %v", got)
	}
}

func TestCPUMeterSeesABusyCore(t *testing.T) {
	var m cpuMeter
	if _, err := m.read(runtime.NumCPU()); err != nil {
		t.Fatal(err)
	}
	for start := time.Now(); time.Since(start) < 500*time.Millisecond; {
	}
	if got, err := m.read(runtime.NumCPU()); err != nil || got <= 0 || got > 100 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestDiskUsage(t *testing.T) {
	free, total, err := diskUsage(t.TempDir())
	if err != nil || free == 0 || free > total {
		t.Fatalf("%d of %d: %v", free, total, err)
	}
}

// Go ignores TZ on Windows, keeping local time in the zone Windows
// reports, which has no IANA name.
func TestTimeZoneHasNoName(t *testing.T) {
	t.Setenv("TZ", "Asia/Tokyo")
	if got := TimeZone(); got != "" {
		t.Fatalf("%q", got)
	}
}
