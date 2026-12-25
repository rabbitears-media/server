package transcode

import (
	"slices"
	"strings"
	"testing"

	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/playback"
	"github.com/rabbitears-media/server/server/internal/session"
	"github.com/rabbitears-media/server/server/internal/transcode/hwaccel"
)

// nv is j on the second NVIDIA GPU, decoding there when decode is set.
func nv(j Job, decode bool) Job {
	j.Pipeline = hwaccel.Pipeline{Device: &hwaccel.Device{Adapter: "nvenc", ID: "nvenc:1", Name: "Tesla T4", Vendor: "nvidia", Node: "/dev/nvidia0"}, Decode: decode}
	return j
}

// A stream on an NVIDIA GPU opens it by its CUDA ordinal, decodes there
// into CUDA memory when its pipeline does, filters there, handing frames
// on at the depth its encoder takes, and encodes with forced keyframes as
// IDR frames, which the segmenter cuts at; when it decodes in software,
// its frames are uploaded to that same GPU.
func TestArgsOnNVIDIA(t *testing.T) {
	v := &mediafile.Track{StreamIndex: 0, Kind: mediafile.Video, Codec: "hevc", Width: new(3840), Height: new(2160), BitDepth: new(10), PixelFormat: "yuv420p10le", HDRFormat: "hdr10"}
	sdr10 := &mediafile.Track{StreamIndex: 0, Kind: mediafile.Video, Codec: "hevc", Width: new(3840), Height: new(2160), BitDepth: new(10), PixelFormat: "yuv420p10le"}
	s := &mediafile.Track{StreamIndex: 3, Kind: mediafile.Subtitle, Codec: "hdmv_pgs_subtitle"}
	job := func(e *session.PlanEntry, sub *mediafile.Track) Job {
		return Job{Input: "/in.mkv", Entry: e, Video: v, Subtitle: sub, Rung: playback.Rung{Width: 1280, Height: 536, Bitrate: 4e6}, Segment: 2, OutDir: "/out"}
	}
	of := func(j Job, video *mediafile.Track) Job {
		j.Video = video
		return j
	}
	open := "-hide_banner -nostdin -v error -y -init_hw_device cuda=cu:1 -filter_hw_device cu "
	nvdec := "-hwaccel cuda -hwaccel_device cu -hwaccel_output_format cuda -threads 1 "
	h264 := "-c:v h264_nvenc -preset p2 -tune hq -rc vbr -bf 0 -forced-idr 1 -profile:v high "
	hevc := "-c:v hevc_nvenc -preset p3 -tune hq -rc vbr -bf 0 -forced-idr 1 -spatial-aq 1 -aq-strength 15 -profile:v main10 -tag:v hvc1 -color_primaries bt2020 -color_trc smpte2084 -colorspace bt2020nc "
	rate := "-b:v 4000000 -maxrate 4000000 -bufsize 8000000 -g 100000 -force_key_frames expr:gte(t,n_forced*6)"
	tonemap := "tonemap_cuda=tonemap=bt2390:transfer=bt709:matrix=bt709:primaries=bt709:peak=100:desat=0:format=nv12"
	hw := func(codec string, toneMap bool) *session.PlanEntry {
		return &session.PlanEntry{VideoAction: "convert", AudioAction: "copy", VideoCodec: codec, Encoder: session.EncoderHardware, ToneMap: toneMap}
	}
	burn := hw("h264", true)
	burn.SubtitleAction = session.SubtitleBurn
	cases := []struct {
		name string
		job  Job
		want []string
	}{
		{"HDR10 kept, on the device throughout", nv(job(hw("hevc", false), nil), true),
			[]string{open + nvdec + "-ss 12 -copyts -i /in.mkv", "-vf scale_cuda=w=1280:h=536 " + hevc + rate}},
		{"HDR tone-mapped to H.264 on the device, handed on at 8 bits", nv(job(hw("h264", true), nil), true),
			[]string{open + nvdec + "-ss 12", "-vf scale_cuda=w=1280:h=536," + tonemap + " " + h264 + rate}},
		{"10-bit SDR to H.264 on the device, handed on at 8 bits", nv(of(job(hw("h264", false), nil), sdr10), true),
			[]string{open + nvdec + "-ss 12", "-vf scale_cuda=w=1280:h=536:format=nv12 " + h264 + rate}},
		{"decoded in software, encoded on the device", nv(job(hw("hevc", false), nil), false),
			[]string{open + "-ss 12 -copyts -i /in.mkv", "-vf scale=w=1280:h=536,format=p010le,hwupload " + hevc + rate}},
		{"a subtitle burned in", nv(job(burn, s), true),
			[]string{open + "-ss 12 -copyts -i /in.mkv", "[v][s]overlay=eof_action=pass,format=nv12,hwupload[out] -map [out] " + h264 + rate}},
	}
	for _, c := range cases {
		a := joined(Args(c.job))
		for _, want := range c.want {
			if !strings.Contains(a, want) {
				t.Errorf("%s lacks\n  %s\nin\n  %s", c.name, want, a)
			}
		}
		if hwDecode := strings.Contains(a, "-hwaccel"); hwDecode != (c.job.Pipeline.Decode && c.job.Subtitle == nil) {
			t.Errorf("%s: decodes on the device %v: %s", c.name, hwDecode, a)
		}
	}

	v.Codec, v.BitDepth, v.PixelFormat, v.HDRFormat = "av1", new(8), "yuv420p", ""
	if a := joined(Args(nv(job(hw("h264", false), nil), true))); !strings.Contains(a, open+nvdec+"-c:v av1 -ss 12 -copyts -i /in.mkv") {
		t.Errorf("AV1 decodes with the native decoder, which takes NVDEC: %s", a)
	}
	if a := joined(FileArgs(nv(job(hw("h264", false), nil), true), "/out.mp4")); !strings.Contains(a, "-init_hw_device cuda=cu:1 -filter_hw_device cu "+nvdec+"-c:v av1 -i /in.mkv") ||
		!strings.Contains(a, "-vf scale_cuda=w=1280:h=536 "+h264) {
		t.Errorf("a whole file converts on the device too: %s", a)
	}
}

// Every run on an NVIDIA GPU, streams and file conversions alike, has CUDA
// number GPUs in PCI bus order, the order the CUDA ordinal in -init_hw_device
// was taken in.
func TestNVIDIARunsInPCIBusOrder(t *testing.T) {
	j := nv(Job{}, true)
	if got := j.Pipeline.Env(); !slices.Equal(got, []string{"CUDA_DEVICE_ORDER=PCI_BUS_ID"}) {
		t.Errorf("env %q", got)
	}
}
