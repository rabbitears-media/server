package probe

import (
	"testing"

	"github.com/rabbitears-media/server/server/internal/faketool"
)

// Windows has no nice: ffmpeg alone on PATH fingerprints a file.
func TestFingerprintNeedsOnlyFFmpeg(t *testing.T) {
	faketool.OnlyOnPath(t, "ffmpeg")
	TestFingerprintIsTheStreamsEnds(t)
}
