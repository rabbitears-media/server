package transcode

import (
	"strings"
	"testing"

	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/playback"
	"github.com/rabbitears-media/server/server/internal/session"
	"github.com/rabbitears-media/server/server/internal/transcode/hwaccel"
)

// qsvOpen opens the Quick Sync device on renderD129.
const qsvOpen = "-init_hw_device vaapi=va:/dev/dri/renderD129,driver=iHD -init_hw_device qsv=qs@va -filter_hw_device qs"

// qsvMatrix is the Intel GPU on renderD129 as probed: it decodes 8-bit
// H.264 and 10-bit SDR and HDR10 HEVC, encodes both outputs, scales 8-bit
// and 10-bit frames to 8 bits, and tone-maps when toneMap.
func qsvMatrix(toneMap bool) hwaccel.Matrix {
	return hwaccel.Matrix{
		Device: hwaccel.Device{Adapter: "qsv", ID: "qsv:renderD129", Name: "Intel Quick Sync renderD129", Vendor: "intel", Node: "/dev/dri/renderD129"},
		Decode: map[hwaccel.Codec][]hwaccel.Result{
			hwaccel.H264: {{Variant: sdr8, OK: true, Seconds: 0.01}},
			hwaccel.HEVC: {{Variant: hwaccel.Variant{Depth: 10, Chroma: "420"}, OK: true, Seconds: 0.02}, {Variant: hdr, OK: true, Seconds: 0.02}},
		},
		Encode: map[hwaccel.Codec][]hwaccel.Result{
			hwaccel.H264: {{Variant: sdr8, OK: true, Seconds: 0.1}},
			hwaccel.HEVC: {{Variant: hdr, OK: true, Seconds: 0.2}},
		},
		Filters: map[hwaccel.Filter]hwaccel.Result{hwaccel.Scale: {OK: true}, hwaccel.ScaleTo8Bit: {OK: true}, hwaccel.ToneMap: {OK: toneMap}},
	}
}

// A hardware entry ranked onto an Intel GPU runs on Quick Sync from end to
// end: the device opened on its own node, decoded by its QSV decoder,
// scaled and tone-mapped there, handed on at the encoder's depth, and
// encoded with keyframes a segment may
// start on. Where the device decodes but cannot tone-map, it decodes and
// tone-maps in software and encodes the software frames.
func TestQuickSyncPipelines(t *testing.T) {
	h264 := &mediafile.Track{StreamIndex: 0, Kind: mediafile.Video, Codec: "h264", Width: new(1920), Height: new(804), PixelFormat: "yuv420p"}
	sdr10 := &mediafile.Track{StreamIndex: 0, Kind: mediafile.Video, Codec: "hevc", Width: new(1920), Height: new(804), BitDepth: new(10), PixelFormat: "yuv420p10le"}
	hdr10 := &mediafile.Track{StreamIndex: 0, Kind: mediafile.Video, Codec: "hevc", Width: new(3840), Height: new(1608), BitDepth: new(10), PixelFormat: "yuv420p10le", HDRFormat: "hdr10"}
	const toneMap = "hwmap=derive_device=vaapi,format=vaapi,tonemap_vaapi=format=nv12:p=bt709:t=bt709:m=bt709:extra_hw_frames=32,hwmap=derive_device=qsv,format=qsv"
	const rc = " -preset veryfast -mbbrc 1 -bf 0 -forced_idr 1"
	cases := []struct {
		name    string
		video   *mediafile.Track
		codec   string
		toneMap bool // the device tone-maps
		want    []string
		not     []string
	}{
		{"8-bit H.264 to H.264", h264, "h264", true, []string{
			"-y " + qsvOpen + " -hwaccel qsv -hwaccel_output_format qsv -c:v h264_qsv -ss 12 -copyts -i /in.mkv",
			"-map 0:0 -vf scale_qsv=w=1280:h=536:format=nv12 -c:v h264_qsv" + rc + " -profile:v high -b:v 4000000",
		}, nil},
		{"10-bit SDR to H.264", sdr10, "h264", true, []string{
			"-y " + qsvOpen + " -hwaccel qsv -hwaccel_output_format qsv -c:v hevc_qsv -ss 12",
			"-vf scale_qsv=w=1280:h=536:format=nv12 -c:v h264_qsv" + rc + " -profile:v high",
		}, []string{"p010", "tonemap"}},
		{"HDR10 to SDR H.264", hdr10, "h264", true, []string{
			qsvOpen + " -hwaccel qsv -hwaccel_output_format qsv -c:v hevc_qsv -ss 12",
			"-vf scale_qsv=w=1280:h=536:format=p010," + toneMap + " -c:v h264_qsv" + rc + " -profile:v high",
		}, []string{"out_transfer"}},
		{"HDR10 kept", hdr10, "hevc", true, []string{
			"-c:v hevc_qsv -ss 12",
			"-vf scale_qsv=w=1280:h=536:format=p010 -c:v hevc_qsv" + rc + " -profile:v main10 -tag:v hvc1 -color_primaries bt2020 -color_trc smpte2084 -colorspace bt2020nc",
		}, []string{"tonemap"}},
		{"HDR10 to SDR on a device that cannot tone-map", hdr10, "h264", false, []string{
			"-y " + qsvOpen + " -ss 12",
			"-vf scale=w=1280:h=536:out_transfer=bt709:out_primaries=bt709:out_color_matrix=bt709:intent=perceptual,format=nv12 -c:v h264_qsv" + rc,
		}, []string{"-hwaccel", "scale_qsv"}},
	}
	for _, c := range cases {
		s := hwaccel.NewState([]hwaccel.Matrix{qsvMatrix(c.toneMap)}, hwaccel.Matrix{})
		e := &session.PlanEntry{VideoAction: "convert", AudioAction: "copy", VideoCodec: c.codec, Encoder: session.EncoderHardware, ToneMap: c.video.HDRFormat != "" && c.codec != "hevc"}
		j, err := Job{Input: "/in.mkv", Entry: e, Video: c.video, Rung: playback.Rung{Width: 1280, Height: 536, Bitrate: 4e6}, Segment: 2, OutDir: "/out"}.
			pick(func() *hwaccel.State { return s }, nil)
		if err != nil || j.Pipeline.Device == nil || j.Pipeline.Device.ID != "qsv:renderD129" {
			t.Fatalf("%s: picked %+v %v", c.name, j.Pipeline, err)
		}
		a := joined(Args(j))
		for _, w := range c.want {
			if !strings.Contains(a, w) {
				t.Errorf("%s lacks\n  %s\nin\n  %s", c.name, w, a)
			}
		}
		for _, n := range c.not {
			if strings.Contains(a, n) {
				t.Errorf("%s has %q: %s", c.name, n, a)
			}
		}
	}
}

// A burned-in subtitle overlays in software, and the overlaid frames go
// to the Quick Sync encoder as they are, in its own pixel format.
func TestQuickSyncBurnIn(t *testing.T) {
	v := &mediafile.Track{StreamIndex: 0, Kind: mediafile.Video, Codec: "h264", Width: new(1920), Height: new(804)}
	s := &mediafile.Track{StreamIndex: 3, Kind: mediafile.Subtitle, Codec: "hdmv_pgs_subtitle"}
	m := qsvMatrix(true)
	j := Job{Input: "/in.mkv", Video: v, Subtitle: s, Rung: playback.Rung{Width: 1280, Height: 536, Bitrate: 4e6}, OutDir: "/out",
		Entry:    &session.PlanEntry{VideoAction: "convert", AudioAction: "copy", VideoCodec: "h264", Encoder: session.EncoderHardware, SubtitleAction: session.SubtitleBurn},
		Pipeline: hwaccel.Pipeline{Device: &m.Device, Decode: true}}
	a := joined(Args(j))
	if strings.Contains(a, "-hwaccel") || !strings.Contains(a, "[v][s]overlay=eof_action=pass,format=nv12[out] -map [out] -c:v h264_qsv") {
		t.Errorf("burn-in: %s", a)
	}
}
