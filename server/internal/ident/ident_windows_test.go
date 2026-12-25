package ident_test

import (
	"testing"

	"github.com/rabbitears-media/server/server/internal/faketool"
)

// Windows has no nice: ffmpeg alone on PATH renders an ident.
func TestRenderNeedsOnlyFFmpeg(t *testing.T) {
	faketool.OnlyOnPath(t, "ffmpeg")
	TestRenderWritesTheSegmentsDurationsNames(t)
}
