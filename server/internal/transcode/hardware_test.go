package transcode

import (
	"testing"

	"github.com/rabbitears-media/server/server/internal/session"
	"github.com/rabbitears-media/server/server/internal/transcode/hwaccel"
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

// vt is j on VideoToolbox, decoding there when decode is set, as the
// ranking would pick it on a Mac.
func vt(j Job, decode bool) Job {
	j.Pipeline = hwaccel.Pipeline{Device: &hwaccel.Device{Adapter: "videotoolbox", ID: "videotoolbox", Name: "VideoToolbox"}, Decode: decode}
	return j
}
