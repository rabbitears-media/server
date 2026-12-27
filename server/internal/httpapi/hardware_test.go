package httpapi

import (
	"errors"
	"reflect"
	"testing"

	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/transcode/hwaccel"
)

// Every column and filter row is served in the matrix's order, even one
// the device left out, as an empty cell or an unsupported row.
func TestAccelerators(t *testing.T) {
	sdr8 := hwaccel.Variant{Depth: 8, Chroma: "420"}
	interlaced := hwaccel.Variant{Depth: 8, Chroma: "420", Interlaced: true}
	hdr10 := hwaccel.Variant{Depth: 10, Chroma: "420", HDR: true}
	s := hwaccel.NewState([]hwaccel.Matrix{{
		Device: hwaccel.Device{Adapter: "videotoolbox", ID: "videotoolbox", Name: "VideoToolbox", Vendor: "apple"},
		Decode: map[hwaccel.Codec][]hwaccel.Result{hwaccel.H264: {
			{Variant: sdr8, OK: true, Seconds: 0.25},
			{Variant: interlaced, Seconds: 0.5, Reason: "no decoder"},
		}},
		Encode: map[hwaccel.Codec][]hwaccel.Result{hwaccel.HEVC: {{Variant: hdr10, OK: true, Seconds: 1.5}}},
		Filters: map[hwaccel.Filter]hwaccel.Result{
			hwaccel.Scale:   {OK: true, Seconds: 0.75},
			hwaccel.ToneMap: {Reason: "ssim 0.5"},
		},
	}}, hwaccel.Matrix{})
	s.Fail("videotoolbox", errors.New("x"), "")

	empty := func(c string) api.HardwareCodecCell {
		return api.HardwareCodecCell{Codec: c, Variants: []api.HardwareVariant{}}
	}
	noDecoder, ssim, x := "no decoder", "ssim 0.5", "x"
	want := []api.HardwareAccelerator{{
		Id: "videotoolbox", Mechanism: "videotoolbox", Name: "VideoToolbox", Vendor: "apple",
		Decode: []api.HardwareCodecCell{
			{Codec: "h264", Variants: []api.HardwareVariant{
				{BitDepth: 8, Chroma: "420", Supported: true, Seconds: 0.25},
				{BitDepth: 8, Chroma: "420", Interlaced: true, Seconds: 0.5, Reason: &noDecoder},
			}},
			empty("hevc"), empty("av1"), empty("vp9"), empty("mpeg2video"), empty("prores"),
		},
		Encode: []api.HardwareCodecCell{
			empty("h264"),
			{Codec: "hevc", Variants: []api.HardwareVariant{{BitDepth: 10, Chroma: "420", Hdr: true, Supported: true, Seconds: 1.5}}},
		},
		Filters: []api.HardwareFilterRow{
			{Filter: "scale", Supported: true},
			{Filter: "scale_to_8_bit"},
			{Filter: "tone_map", Reason: &ssim},
			{Filter: "deinterlace"},
			{Filter: "upload"},
			{Filter: "download"},
		},
		FailuresInARow: 1, LastFailure: &x,
	}}
	if got := accelerators(s); !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	if got := accelerators(hwaccel.NewState(nil, hwaccel.Matrix{})); got == nil || len(got) != 0 {
		t.Fatalf("no devices is an empty list, not null: %#v", got)
	}
}
