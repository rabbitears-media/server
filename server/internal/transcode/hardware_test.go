package transcode

import (
	"testing"

	"github.com/rabbitears-media/server/server/internal/session"
)

// hostEncoder is the encoder a plan on this host converts with first.
func hostEncoder() string {
	if Hardware() {
		return session.EncoderHardware
	}
	return session.EncoderSoftware
}

// needHardware skips a test of the hardware path on a host without it.
func needHardware(t *testing.T) {
	t.Helper()
	if !Hardware() {
		t.Skip("this host has no device that encodes H.264")
	}
}
