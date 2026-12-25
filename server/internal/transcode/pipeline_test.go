package transcode

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
	// HDR in the ranking is PQ, which the tone map row was probed with.
	hlg := &mediafile.Track{Codec: "hevc", BitDepth: new(10), PixelFormat: "yuv420p10le", HDRFormat: "hlg", ColorTransfer: "arib-std-b67"}
	if got := (Job{Entry: e, Video: hlg}).accelJob().Variant; got.HDR || got.Depth != 10 {
		t.Errorf("HLG: %+v, want 10-bit and not PQ", got)
	}
}

// A device's chain is told the depth of the frames it takes and the depth
// the output's encoder takes, which H.264's is 8 bits whatever the source.
func TestChainIsToldTheOutputDepth(t *testing.T) {
	m := device("depth", "depth", 0.1)
	sdr10 := &mediafile.Track{StreamIndex: 0, Kind: mediafile.Video, Codec: "hevc", Width: new(1920), Height: new(1080), BitDepth: new(10), PixelFormat: "yuv420p10le"}
	pq := &mediafile.Track{StreamIndex: 0, Kind: mediafile.Video, Codec: "hevc", Width: new(1920), Height: new(1080), BitDepth: new(10), PixelFormat: "yuv420p10le", HDRFormat: "hdr10"}
	h264 := &mediafile.Track{StreamIndex: 0, Kind: mediafile.Video, Codec: "h264", Width: new(1920), Height: new(1080)}
	for _, c := range []struct {
		name  string
		video *mediafile.Track
		codec string
		tone  bool
		want  string
	}{
		{"10-bit SDR to H.264", sdr10, "h264", false, "-vf depth=w=1280:h=720:in=10:out=8:tone=false -c:v libx264"},
		{"HDR10 tone-mapped to H.264", pq, "h264", true, "-vf depth=w=1280:h=720:in=10:out=8:tone=true -c:v libx264"},
		{"HDR10 kept as HEVC", pq, "hevc", false, "-vf depth=w=1280:h=720:in=10:out=10:tone=false -c:v libx264"},
		{"8-bit H.264 to H.264", h264, "h264", false, "-vf depth=w=1280:h=720:in=8:out=8:tone=false -c:v libx264"},
	} {
		j := Job{Input: "/in.mkv", Video: c.video, Rung: playback.Rung{Width: 1280, Height: 720, Bitrate: 4e6}, OutDir: "/out",
			Entry:    &session.PlanEntry{VideoAction: "convert", AudioAction: "copy", VideoCodec: c.codec, Encoder: session.EncoderHardware, ToneMap: c.tone},
			Pipeline: hwaccel.Pipeline{Device: &m.Device, Decode: true}}
		if a := joined(Args(j)); !strings.Contains(a, c.want) {
			t.Errorf("%s lacks\n  %s\nin\n  %s", c.name, c.want, a)
		}
	}
}

func init() {
	hwaccel.Register(brokenGPU{})
	hwaccel.Register(busyGPU{})
	hwaccel.Register(cpuGPU{})
	hwaccel.Register(depthGPU{})
	hwaccel.Register(reportGPU{})
}

// busyGPU fails every run as brokenGPU does, and reports the failure as
// the device being busy, as a GPU at its limit of encoding sessions does.
type busyGPU struct{ brokenGPU }

func (busyGPU) Name() string { return "busy" }

func (busyGPU) Busy(_ hwaccel.Device, stderr string) bool {
	return strings.Contains(stderr, "no_such_encoder")
}

// depthGPU's chain names what it is told.
type depthGPU struct{ cpuGPU }

func (depthGPU) Name() string { return "depth" }

func (depthGPU) Filter(_ hwaccel.Device, f hwaccel.Frames) (string, bool) {
	return fmt.Sprintf("depth=w=%d:h=%d:in=%d:out=%d:tone=%v", f.Width, f.Height, f.Depth, f.Out, f.ToneMap), true
}

// reportGPU encodes as cpuGPU does, in an environment that has ffmpeg
// write a report to the file its device's Node names.
type reportGPU struct{ cpuGPU }

func (reportGPU) Name() string { return "report" }

func (reportGPU) Env(d hwaccel.Device) []string {
	return []string{"FFREPORT=file=" + d.Node + ":level=16"}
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
func (cpuGPU) Download(hwaccel.Device, hwaccel.Variant, int) string {
	return ""
}
func (cpuGPU) Upload(hwaccel.Device, int) (string, string) { return "yuv420p", "" }
func (cpuGPU) Filter(hwaccel.Device, hwaccel.Frames) (string, bool) {
	return "", false
}

func (cpuGPU) Encode(hwaccel.Device, hwaccel.Codec) []string {
	return []string{"-c:v", "libx264", "-preset", "ultrafast", "-bf", "0"}
}

func (cpuGPU) Env(hwaccel.Device) []string      { return nil }
func (cpuGPU) Busy(hwaccel.Device, string) bool { return false }

// h264Clip is four seconds of 320x180 H.264.
func h264Clip(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil || testing.Short() {
		t.Skip("ffmpeg not installed")
	}
	in := filepath.Join(t.TempDir(), "in.mp4")
	if out, err := exec.Command("ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=s=320x180:r=24:d=4", "-c:v", "libx264", "-preset", "ultrafast", in).CombinedOutput(); err != nil { //nolint:gosec // temp path
		t.Fatalf("%v %s", err, out)
	}
	return in
}

// hwStream is a hardware stream of in, converting its H.264 to H.264.
func hwStream(in string) Stream {
	return Stream{SessionID: uid.N(1), Key: "0-0", Job: Job{Input: in,
		Entry: &session.PlanEntry{VideoAction: "convert", AudioAction: "copy", VideoCodec: "h264", Encoder: session.EncoderHardware},
		Video: &mediafile.Track{StreamIndex: 0, Kind: mediafile.Video, Codec: "h264", Width: new(320), Height: new(180)},
		Rung:  playback.Rung{Width: 320, Height: 180, Bitrate: 300e3}}}
}

// withAccel has ConvertFile rank on s until t ends.
func withAccel(t *testing.T, s *hwaccel.State) {
	old := accel
	accel = func() *hwaccel.State { return s }
	t.Cleanup(func() { accel = old })
}

// A run that fails because its device is busy moves the stream, or the
// file, to the next-ranked pipeline as a failure does, but does not count
// toward taking the device from every job.
func TestBusyDeviceIsNotCharged(t *testing.T) {
	in := h264Clip(t)
	s := hwaccel.NewState([]hwaccel.Matrix{device("busy", "busy", 0.1), device("cpu", "cpu", 0.2)}, hwaccel.Matrix{})
	m := New(Config{Root: t.TempDir(), Accel: s})
	defer m.Close()
	st := hwStream(in)
	if _, err := m.Init(context.Background(), st, 0); err != nil {
		t.Fatal(err)
	}
	if p := m.pins[st.SessionID][st.Key]; p.p.Device == nil || p.p.Device.ID != "cpu" {
		t.Errorf("the stream is pinned to %+v", p)
	}
	withAccel(t, s)
	out := filepath.Join(t.TempDir(), "out.mp4")
	if err := ConvertFile(context.Background(), st.Job, out, 4000, func() bool { return false }, func(float64) {}, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	if f := s.Failures("busy"); f.InARow != 0 {
		t.Errorf("a busy device is charged: %+v", f)
	}
}

// Every run on a device has its adapter's environment, streams and file
// conversions alike.
func TestRunsHaveTheAdaptersEnvironment(t *testing.T) {
	in := h264Clip(t)
	dir := t.TempDir()
	report := func(name string) hwaccel.Matrix {
		m := device("report", "report", 0.1)
		m.Device.Node = filepath.Join(dir, name)
		return m
	}
	s := hwaccel.NewState([]hwaccel.Matrix{report("stream.log")}, hwaccel.Matrix{})
	m := New(Config{Root: t.TempDir(), Accel: s})
	defer m.Close()
	if _, err := m.Init(context.Background(), hwStream(in), 0); err != nil {
		t.Fatal(err)
	}
	withAccel(t, hwaccel.NewState([]hwaccel.Matrix{report("file.log")}, hwaccel.Matrix{}))
	if err := ConvertFile(context.Background(), hwStream(in).Job, filepath.Join(dir, "out.mp4"), 4000, func() bool { return false }, func(float64) {}, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"stream.log", "file.log"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("ffmpeg wrote no report, so ran without the adapter's environment: %v", err)
		}
	}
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
