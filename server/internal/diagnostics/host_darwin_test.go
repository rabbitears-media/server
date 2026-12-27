package diagnostics

import (
	"context"
	"testing"
)

// sysctl's integers are numbers, not the bytes it stores them in.
func TestSysctlIntegersAreNumbers(t *testing.T) {
	sys, _ := platformHardware(context.Background(), nil)["sysctl"].(map[string]any)
	v, ok := sys["hw.optional.arm64"]
	if !ok {
		t.Skip("no hw.optional.arm64 on this Mac")
	}
	if _, ok := v.(uint32); !ok {
		t.Fatalf("%T %q", v, v)
	}
}
