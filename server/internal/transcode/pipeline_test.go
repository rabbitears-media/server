package transcode

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/playback"
	"github.com/rabbitears-media/server/server/internal/session"
	"github.com/rabbitears-media/server/server/internal/transcode/hwaccel"
	"github.com/rabbitears-media/server/server/internal/uid"
)

var (
	sdr8 = hwaccel.Variant{Depth: 8, Chroma: "420"}
	hdr  = hwaccel.Variant{Depth: 10, Chroma: "420", HDR: true}
)

// device is a probed matrix of adapter's device id that encodes H.264 in
// encode seconds and decodes the given codecs' 8-bit SDR variant.
func device(adapter, id string, encode float64, decodes ...hwaccel.Codec) hwaccel.Matrix {
	m := hwaccel.Matrix{Device: hwaccel.Device{Adapter: adapter, ID: id, Name: id}, Decode: map[hwaccel.Codec][]hwaccel.Result{},
		Encode:  map[hwaccel.Codec][]hwaccel.Result{hwaccel.H264: {{Variant: sdr8, OK: true, Seconds: encode}}},
		Filters: map[hwaccel.Filter]hwaccel.Result{hwaccel.Scale: {OK: true}}}
	for _, c := range decodes {
		m.Decode[c] = []hwaccel.Result{{Variant: sdr8, OK: true, Seconds: 0.01}}
	}
	return m
}

// A hardware entry converts on the device the probes rank first, decoding
// there only when that device decodes the source; each device it already
// failed on is skipped, and with none left it is ErrEncoder.
func TestPickFollowsTheRanking(t *testing.T) {
	s := hwaccel.NewState([]hwaccel.Matrix{
		device("videotoolbox", "fast", 0.1, hwaccel.H264),
		device("videotoolbox", "slow", 0.3),
	}, hwaccel.Matrix{Decode: map[hwaccel.Codec][]hwaccel.Result{hwaccel.H264: {{Variant: sdr8, OK: true, Seconds: 0.2}}}})
	accel := func() *hwaccel.State { return s }
	v := &mediafile.Track{StreamIndex: 0, Kind: mediafile.Video, Codec: "h264", Width: new(1920), Height: new(1080)}
	job := func(e *session.PlanEntry) Job {
		return Job{Input: "/in.mkv", Entry: e, Video: v, Rung: playback.Rung{Width: 1280, Height: 720, Bitrate: 4e6}, OutDir: "/out"}
	}
	hw := job(&session.PlanEntry{VideoAction: "convert", AudioAction: "copy", VideoCodec: "h264", Encoder: session.EncoderHardware})

	j, err := hw.pick(accel, nil)
	if err != nil || j.Pipeline.Device.ID != "fast" || !j.Pipeline.Decode {
		t.Fatalf("first pick %+v %v", j.Pipeline, err)
	}
	if a := joined(Args(j)); !strings.Contains(a, "-hwaccel videotoolbox -hwaccel_output_format videotoolbox_vld -ss") || !strings.Contains(a, "-vf scale_vt=w=1280:h=720 -c:v h264_videotoolbox") {
		t.Errorf("decodes and scales on the device: %s", a)
	}
	j, err = hw.pick(accel, []string{"fast"})
	if err != nil || j.Pipeline.Device.ID != "slow" || j.Pipeline.Decode {
		t.Fatalf("after the first failed %+v %v", j.Pipeline, err)
	}
	if a := joined(Args(j)); strings.Contains(a, "-hwaccel") || !strings.Contains(a, "-vf scale=w=1280:h=720,format=yuv420p -c:v h264_videotoolbox") {
		t.Errorf("decodes in software, encodes on the device: %s", a)
	}
	if _, err = hw.pick(accel, []string{"fast", "slow"}); !errors.Is(err, ErrEncoder) {
		t.Errorf("no device left: %v", err)
	}
	hevc := job(&session.PlanEntry{VideoAction: "convert", AudioAction: "copy", VideoCodec: "hevc", Encoder: session.EncoderHardware})
	if _, err = hevc.pick(accel, nil); !errors.Is(err, ErrEncoder) {
		t.Errorf("no device encodes HEVC: %v", err)
	}
	sw := job(&session.PlanEntry{VideoAction: "convert", AudioAction: "copy", VideoCodec: "h264", Encoder: session.EncoderSoftware})
	if j, err = sw.pick(accel, nil); err != nil || j.Pipeline.Device != nil {
		t.Errorf("a software entry converts in software: %+v %v", j.Pipeline, err)
	}
	if a := joined(Args(j)); !strings.Contains(a, "-c:v libx264 -preset veryfast -bf 0 -profile:v high") {
		t.Errorf("software: %s", a)
	}
}

// The ranking sees the source's depth, chroma and HDR, and a burned-in
// subtitle keeps the decode in software.
func TestAccelJob(t *testing.T) {
	v := &mediafile.Track{Codec: "hevc", BitDepth: new(10), PixelFormat: "yuv420p10le", HDRFormat: "hdr10"}
	e := &session.PlanEntry{VideoAction: "convert", VideoCodec: "h264", ToneMap: true, SubtitleAction: session.SubtitleBurn}
	got := Job{Entry: e, Video: v, Subtitle: &mediafile.Track{}}.accelJob()
	want := hwaccel.Job{Source: hwaccel.HEVC, Variant: hdr, Output: hwaccel.H264, ToneMap: true, Software: true}
	if got != want {
		t.Errorf("%+v, want %+v", got, want)
	}
}

func init() {
	hwaccel.Register(brokenGPU{})
	hwaccel.Register(cpuGPU{})
}

// brokenGPU's encoder does not exist, so every run on it fails at once,
// as a device whose driver went away does.
type brokenGPU struct{ cpuGPU }

func (brokenGPU) Name() string { return "broken" }

func (brokenGPU) Encode(hwaccel.Device, hwaccel.Codec) []string {
	return []string{"-c:v", "no_such_encoder"}
}

// cpuGPU is a device for tests that encodes with libx264, so a run on it
// works on any host.
type cpuGPU struct{}

func (cpuGPU) Name() string                                  { return "cpu" }
func (cpuGPU) Devices(hwaccel.Host) []hwaccel.Device         { return nil }
func (cpuGPU) Init(hwaccel.Device) []string                  { return nil }
func (cpuGPU) Decode(hwaccel.Device, hwaccel.Codec) []string { return nil }
func (cpuGPU) Download(hwaccel.Device, hwaccel.Variant) string {
	return ""
}
func (cpuGPU) Upload(hwaccel.Device, int) (string, string) { return "yuv420p", "" }
func (cpuGPU) Filter(hwaccel.Device, hwaccel.Frames) (string, bool) {
	return "", false
}

func (cpuGPU) Encode(hwaccel.Device, hwaccel.Codec) []string {
	return []string{"-c:v", "libx264", "-preset", "ultrafast", "-bf", "0"}
}

// A hardware run that fails before the stream has published anything
// moves the stream to the next-ranked device, which the failed one is
// charged for; the stream then stays there.
func TestStreamMovesToTheNextDeviceBeforeItsFirstSegment(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil || testing.Short() {
		t.Skip("ffmpeg not installed")
	}
	in := filepath.Join(t.TempDir(), "in.mp4")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=24:d=4", "-c:v", "libx264", "-preset", "ultrafast", in).CombinedOutput(); err != nil { //nolint:gosec // temp path
		t.Fatalf("%v %s", err, out)
	}
	s := hwaccel.NewState([]hwaccel.Matrix{device("broken", "broken", 0.1), device("cpu", "cpu", 0.2)}, hwaccel.Matrix{})
	m := New(Config{Root: t.TempDir(), Accel: s})
	defer m.Close()
	st := Stream{SessionID: uid.N(1), Key: "0-0", Job: Job{Input: in,
		Entry: &session.PlanEntry{VideoAction: "convert", AudioAction: "copy", VideoCodec: "h264", Encoder: session.EncoderHardware},
		Video: &mediafile.Track{StreamIndex: 0, Kind: mediafile.Video, Codec: "h264", Width: new(320), Height: new(180)},
		Rung:  playback.Rung{Width: 320, Height: 180, Bitrate: 300e3}}}
	if _, err := m.Init(context.Background(), st, 0); err != nil {
		t.Fatal(err)
	}
	if f := s.Failures("broken"); f.InARow != 1 || !strings.Contains(f.Last, "exit status") {
		t.Errorf("the failed device is charged: %+v", f)
	}
	if p := m.pins[st.SessionID][st.Key]; p.p.Device == nil || p.p.Device.ID != "cpu" {
		t.Errorf("the stream is pinned to %+v", p)
	}
	if _, err := m.Segment(context.Background(), st, 0); err != nil {
		t.Fatal(err)
	}
}

// Once a stream has published, a failure is the session's to fall back
// from: the stream does not change encoders under a player's init segment.
func TestPublishedStreamKeepsItsDevice(t *testing.T) {
	dir := t.TempDir()
	if published(dir) {
		t.Fatal("an empty directory has published nothing")
	}
	for _, name := range []string{"g0.m4s", ".seg-1", runInit} {
		must(t, os.WriteFile(filepath.Join(dir, name), nil, 0o600))
	}
	if published(dir) {
		t.Error("keyframe files, a part segment and a run's own init are not published")
	}
	must(t, os.WriteFile(filepath.Join(dir, "3.ts"), nil, 0o600))
	if !published(dir) {
		t.Error("an MPEG-TS segment is published")
	}
}
