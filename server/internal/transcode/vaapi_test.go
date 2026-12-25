package transcode

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/playback"
	"github.com/rabbitears-media/server/server/internal/session"
	"github.com/rabbitears-media/server/server/internal/transcode/hwaccel"
)

// amdGPU is a probed AMD device on renderD129 that encodes both codecs,
// decodes 8-bit H.264 and 10-bit SDR and HDR10 HEVC, and scales, to 8 bits
// as well, but cannot tone-map.
func amdGPU() hwaccel.Matrix {
	ok := func(v hwaccel.Variant) []hwaccel.Result {
		return []hwaccel.Result{{Variant: v, OK: true, Seconds: 0.02}}
	}
	return hwaccel.Matrix{
		Device:  hwaccel.Device{Adapter: "vaapi", ID: "vaapi:renderD129", Name: "AMD renderD129", Vendor: "amd", Node: "/dev/dri/renderD129"},
		Decode:  map[hwaccel.Codec][]hwaccel.Result{hwaccel.H264: ok(sdr8), hwaccel.HEVC: append(ok(sdr10), ok(hdr)...)},
		Encode:  map[hwaccel.Codec][]hwaccel.Result{hwaccel.H264: ok(sdr8), hwaccel.HEVC: ok(hdr)},
		Filters: map[hwaccel.Filter]hwaccel.Result{hwaccel.Scale: {OK: true}, hwaccel.ScaleTo8Bit: {OK: true}, hwaccel.ToneMap: {Reason: "not offered"}},
	}
}

// sdr10 is 10-bit SDR, as the ranking sees it.
var sdr10 = hwaccel.Variant{Depth: 10, Chroma: "420"}

// A conversion on an AMD GPU opens its node with Mesa's driver, decodes
// there when the probes say so and scales on the device to the depth the
// encoder takes; otherwise it uploads what software made. The rung's
// bitrate is the only one.
func TestVAAPIConversionArgs(t *testing.T) {
	s := hwaccel.NewState([]hwaccel.Matrix{amdGPU()}, hwaccel.Matrix{})
	accel := func() *hwaccel.State { return s }
	const (
		open = "-init_hw_device vaapi=va:/dev/dri/renderD129,driver=radeonsi -filter_hw_device va"
		dec  = "-hwaccel vaapi -hwaccel_device va -hwaccel_output_format vaapi"
		h264 = "-c:v h264_vaapi -rc_mode VBR -bf 0 -sei -a53_cc -profile:v high -b:v 2500000 -maxrate 2500000 -bufsize 5000000"
		hevc = "-c:v hevc_vaapi -rc_mode VBR -bf 0 -sei -a53_cc -flags:v -global_header -bsf:v extract_extradata=remove=0" +
			" -profile:v main10 -tag:v hvc1 -color_primaries bt2020 -color_trc smpte2084 -colorspace bt2020nc -b:v 2500000"
	)
	sdrH264 := &mediafile.Track{StreamIndex: 0, Kind: mediafile.Video, Codec: "h264", Width: new(1920), Height: new(1080)}
	hdrHEVC := &mediafile.Track{StreamIndex: 0, Kind: mediafile.Video, Codec: "hevc", Width: new(3840), Height: new(2160), BitDepth: new(10), PixelFormat: "yuv420p10le", HDRFormat: "hdr10"}
	sdrHEVC := &mediafile.Track{StreamIndex: 0, Kind: mediafile.Video, Codec: "hevc", Width: new(3840), Height: new(2160), BitDepth: new(10), PixelFormat: "yuv420p10le"}
	xvid := &mediafile.Track{StreamIndex: 0, Kind: mediafile.Video, Codec: "mpeg4", Width: new(720), Height: new(480)}
	cases := []struct {
		name   string
		video  *mediafile.Track
		entry  session.PlanEntry
		decode bool
		want   []string
		not    []string
	}{
		{"8-bit H.264 decoded and scaled on the device", sdrH264, session.PlanEntry{VideoCodec: "h264"}, true,
			[]string{open + " " + dec + " -ss", "-vf scale_vaapi=w=1280:h=720:format=nv12 " + h264}, nil},
		{"10-bit SDR HEVC handed to H.264 at 8 bits", sdrHEVC, session.PlanEntry{VideoCodec: "h264"}, true,
			[]string{open + " " + dec + " -ss", "-vf scale_vaapi=w=1280:h=720:format=nv12 " + h264}, []string{"p010le"}},
		{"8-bit H.264 handed to HEVC at 10 bits", sdrH264, session.PlanEntry{VideoCodec: "hevc"}, true,
			[]string{open + " " + dec + " -ss", "-vf scale_vaapi=w=1280:h=720:format=p010le " + hevc}, nil},
		{"HDR10 HEVC kept at 10 bits", hdrHEVC, session.PlanEntry{VideoCodec: "hevc"}, true,
			[]string{open + " " + dec + " -ss", "-vf scale_vaapi=w=1280:h=720:format=p010le " + hevc}, nil},
		{"HDR10 tone-mapped in software, encoded on the device", hdrHEVC, session.PlanEntry{VideoCodec: "h264", ToneMap: true}, false,
			[]string{open + " -ss", "-vf scale=w=1280:h=720:out_transfer=bt709:out_primaries=bt709:out_color_matrix=bt709:intent=perceptual,format=nv12,hwupload " + h264},
			[]string{"-hwaccel", "scale_vaapi"}},
		{"a codec the device does not decode", xvid, session.PlanEntry{VideoCodec: "h264"}, false,
			[]string{open + " -ss", "-vf scale=w=1280:h=720,format=nv12,hwupload " + h264}, []string{"-hwaccel"}},
	}
	for _, c := range cases {
		e := c.entry
		e.VideoAction, e.AudioAction, e.Encoder = session.ActionConvert, session.ActionCopy, session.EncoderHardware
		j, err := Job{Input: "/in.mkv", Entry: &e, Video: c.video, Rung: playback.Rung{Width: 1280, Height: 720, Bitrate: 2.5e6}, OutDir: "/out"}.pick(accel, nil)
		if err != nil || j.Pipeline.Device == nil || j.Pipeline.Device.ID != "vaapi:renderD129" || j.Pipeline.Decode != c.decode {
			t.Errorf("%s: picked %+v %v", c.name, j.Pipeline, err)
			continue
		}
		args := Args(j)
		a := joined(args)
		for _, w := range c.want {
			if !strings.Contains(a, w) {
				t.Errorf("%s lacks\n  %s\nin\n  %s", c.name, w, a)
			}
		}
		for _, n := range c.not {
			if strings.Contains(a, n) {
				t.Errorf("%s has %s: %s", c.name, n, a)
			}
		}
		if i := slices.Index(args, "-b:v"); i < 0 || args[i+1] != "2500000" || slices.Contains(args[i+1:], "-b:v") {
			t.Errorf("%s: the rung's bitrate is not the only one: %s", c.name, a)
		}
	}
}

// vaapiHere is this host's AMD devices, found without probing.
func vaapiHere() []hwaccel.Device {
	for _, a := range hwaccel.Adapters() {
		if a.Name() == "vaapi" {
			return a.Devices(hwaccel.ThisHost())
		}
	}
	return nil
}

// On a host with an AMD GPU, conversions the ranking puts on it run there
// end to end: 8-bit H.264 and 10-bit SDR HEVC to H.264 and HDR10 HEVC to
// HEVC, decoded and scaled on the device, and HDR10 tone-mapped to H.264
// in software.
func TestVAAPIConvertsOnThisHost(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil || testing.Short() {
		t.Skip("ffmpeg not installed")
	}
	if len(vaapiHere()) == 0 {
		t.Skip("this host has no AMD GPU")
	}
	for _, m := range Accel().Devices {
		t.Logf("%s: %s", m.Device.ID, m.Summary())
	}
	dir := t.TempDir()
	clip := func(name string, args ...string) string {
		p := filepath.Join(dir, name)
		in := []string{"-v", "error", "-f", "lavfi", "-i", "testsrc2=s=1920x1080:r=24:d=4"}
		if out, err := exec.Command("ffmpeg", append(append(in, args...), p)...).CombinedOutput(); err != nil { //nolint:gosec // temp path
			t.Fatalf("make %s: %v\n%s", name, err, out)
		}
		return p
	}
	h264 := clip("h264.mp4", "-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p")
	hevc := clip("hdr10.mkv", "-c:v", "libx265", "-preset", "ultrafast", "-x265-params", "log-level=error", "-pix_fmt", "yuv420p10le",
		"-color_primaries", "bt2020", "-color_trc", "smpte2084", "-colorspace", "bt2020nc")
	sdr10HEVC := clip("sdr10.mkv", "-c:v", "libx265", "-preset", "ultrafast", "-x265-params", "log-level=error", "-pix_fmt", "yuv420p10le")
	cases := []struct {
		name, in, out string
		toneMap       bool
		depth         int
	}{
		{"H.264", h264, "h264", false, 8},
		{"10-bit SDR HEVC to H.264", sdr10HEVC, "h264", false, 8},
		{"HDR10 HEVC", hevc, "hevc", false, 10},
		{"HDR10 tone-mapped", hevc, "h264", true, 8},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v, _, _ := tracks(t, c.in)
			j, err := Job{Input: c.in, Entry: &session.PlanEntry{VideoAction: "convert", AudioAction: "copy", VideoCodec: c.out, Encoder: session.EncoderHardware, ToneMap: c.toneMap},
				Video: v[0], Rung: playback.Rung{Width: 1280, Height: 720, Bitrate: 2e6}}.pick(Accel, nil)
			if err != nil {
				t.Skipf("no device here converts to %s: %v", c.out, err)
			}
			if j.Pipeline.Device.Adapter != "vaapi" {
				t.Skipf("the ranking puts this on %s", j.Pipeline.Device.ID)
			}
			j.OutDir = t.TempDir()
			if out, err := exec.Command("ffmpeg", Args(j)...).CombinedOutput(); err != nil { //nolint:gosec // temp paths
				t.Fatalf("on %s (decode %v): %v\n%s\n%s", j.Pipeline.Device.ID, j.Pipeline.Decode, err, joined(Args(j)), out)
			}
			init, err := os.ReadFile(filepath.Join(j.OutDir, runInit))
			must(t, err)
			seg, err := os.ReadFile(filepath.Join(j.OutDir, SegmentName(0)))
			must(t, err)
			joinedFile := filepath.Join(t.TempDir(), "out.mp4")
			must(t, os.WriteFile(joinedFile, append(init, seg...), 0o600)) //nolint:gosec // test temp path
			got, _, _ := tracks(t, joinedFile)
			if len(got) == 0 || got[0].Codec != c.out || *got[0].Height != 720 || got[0].BitDepth == nil || *got[0].BitDepth != c.depth {
				t.Errorf("on %s (decode %v): %+v", j.Pipeline.Device.ID, j.Pipeline.Decode, got)
			}
		})
	}
}
