package thumbs

import (
	"testing"

	"github.com/rabbitears-media/server/server/internal/faketool"
)

// Windows has no nice: ffmpeg alone on PATH makes a thumbnail.
func TestChapterNeedsOnlyFFmpeg(t *testing.T) {
	faketool.OnlyOnPath(t, "ffmpeg")
	TestFFmpegOnFixture(t)
}

func TestPreviewsNeedOnlyFFmpeg(t *testing.T) {
	faketool.OnlyOnPath(t, "ffmpeg")
	TestPreviewsOnFixture(t)
}
