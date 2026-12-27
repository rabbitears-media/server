package hwaccel

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

func probe(t *testing.T, h Host, f *fakeFFmpeg) ([]Matrix, Matrix) {
	t.Helper()
	devices, sw, err := Prober{Host: h, Run: f.run, Tool: f.tool, Dir: "/s", Now: f.now}.Probe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return devices, sw
}

func cell(t *testing.T, rs []Result, v Variant) Result {
	t.Helper()
	for _, r := range rs {
		if r.Variant == v {
			return r
		}
	}
	t.Fatalf("no cell for %+v", v)
	return Result{}
}

// A host with no device any adapter drives runs no ffmpeg at all.
func TestProbeWithoutDevicesRunsNothing(t *testing.T) {
	f := newFake()
	devices, _ := probe(t, linuxHost(VendorNVIDIA), f)
	if len(devices) != 0 || len(f.calls) != 0 {
		t.Fatalf("devices %v, ffmpeg runs %q", devices, f.calls)
	}
}

// Devices come from the render nodes of the adapter's vendor alone.
func TestDevicesFollowTheDeviceTree(t *testing.T) {
	f := newFake()
	f.softwareDecodes(0.1)
	devices, _ := probe(t, linuxHost(VendorIntel, fakeVendor, fakeVendor), f)
	var ids []string
	for _, m := range devices {
		ids = append(ids, m.Device.ID)
	}
	if strings.Join(ids, " ") != "fake:renderD129 fake:renderD130" {
		t.Fatalf("devices %q", ids)
	}
}

// Each cell is probed with exactly the argv the adapter builds, and a
// hardware decode counts only when every frame matches software's bit for
// bit.
func TestProbeDecodesAgainstSoftware(t *testing.T) {
	f := newFake()
	hw := "-init_hw_device fake=fk:/dev/dri/renderD128 -hwaccel fake -hwaccel_output_format fake -i /s/"
	f.on(hw+"h264-8-420.mkv", "framemd5").stdout = frames("a", "b")
	f.on(hw+"hevc-8-420.mkv", "framemd5").stdout = frames("a", "x")
	f.on(hw+"hevc-10-420.mkv", "framemd5").stdout = frames("a")
	r := f.on(hw+"hevc-10-420-hdr.mkv", "framemd5")
	r.stderr, r.fail = "Impossible to convert between the formats supported by the filter\nConversion failed!", true
	f.softwareDecodes(0.1)
	devices, sw := probe(t, linuxHost(fakeVendor), f)
	if len(devices) != 1 {
		t.Fatalf("devices %v", devices)
	}
	m := devices[0]

	f.mustRun(t, "-hide_banner -nostdin -v error -y -f lavfi -i testsrc2=s=640x360:r=24 -frames:v 30 -c:v libx264 -preset ultrafast -pix_fmt yuv420p /s/h264-8-420.mkv")
	f.mustRun(t, "-hide_banner -nostdin -v error -y -f lavfi -i testsrc2=s=640x360:r=24 -frames:v 30 -c:v libx264 -preset ultrafast -pix_fmt yuv420p -vf setfield=tff -flags +ilme+ildct /s/h264-8-420-i.mkv")
	f.mustRun(t, "-hide_banner -nostdin -v error -y -f lavfi -i testsrc2=s=640x360:r=24 -frames:v 30 -c:v libx265 -preset ultrafast -x265-params log-level=error -pix_fmt yuv420p10le -color_primaries bt2020 -color_trc smpte2084 -colorspace bt2020nc /s/hevc-10-420-hdr.mkv")
	f.mustRun(t, "-hide_banner -nostdin -v error -i /s/h264-8-420.mkv -vf format=nv12 -f framemd5 -")
	f.mustRun(t, "-hide_banner -nostdin -v error -init_hw_device fake=fk:/dev/dri/renderD128 -hwaccel fake -hwaccel_output_format fake -i /s/h264-8-420.mkv -vf hwdownload,format=nv12 -f framemd5 -")

	if c := cell(t, m.Decode[H264], sdr8); !c.OK {
		t.Errorf("H.264 matching software frame for frame: %+v", c)
	}
	for _, c := range []struct {
		v      Variant
		reason string
	}{
		{sdr8, "not bit for bit"},
		{sdr10, "1 frames decoded, 2 of software's"},
		{hdr10, "Conversion failed!"},
	} {
		if got := cell(t, m.Decode[HEVC], c.v); got.OK || !strings.Contains(got.Reason, c.reason) {
			t.Errorf("HEVC %+v: %+v, want failed with %q", c.v, got, c.reason)
		}
	}
	if c := cell(t, m.Decode[AV1], sdr8); c.OK || c.Reason != "not offered" {
		t.Errorf("AV1, which the adapter does not decode: %+v", c)
	}
	if c := cell(t, sw.Decode[H264], sdr8); !c.OK || c.Seconds != 0.1 {
		t.Errorf("software's own decode of the H.264 sample: %+v", c)
	}
}

// A codec whose sample ffmpeg cannot make is no decode, with the reason.
func TestProbeWithoutASampleEncoder(t *testing.T) {
	f := &fakeFFmpeg{}
	f.on("-encoders").stdout = " V....D libx264              libx264 H.264\n"
	f.softwareDecodes(0.1)
	devices, sw := probe(t, linuxHost(fakeVendor), f)
	if c := cell(t, devices[0].Decode[HEVC], sdr8); c.OK || !strings.Contains(c.Reason, "no software encoder") {
		t.Errorf("HEVC with no libx265: %+v", c)
	}
	if c := cell(t, sw.Decode[HEVC], sdr8); c.OK {
		t.Errorf("software has no HEVC sample to decode either: %+v", c)
	}
}

// MPEG-2's inverse DCT may differ by rounding, so its hardware decode is
// held to SSIM, read from ffmpeg's report.
func TestProbeDecodesMPEG2BySSIM(t *testing.T) {
	f := newFake()
	r := f.on("-i /s/mpeg2video-8-420.mkv -i /s/mpeg2video-8-420.mkv", "ssim")
	r.stderr = "[Parsed_ssim_4 @ 0x1] SSIM Y:0.999 (30.1) U:0.998 (29.0) V:0.998 (29.0) All:0.998500 (29.5)\n"
	f.on("-i /s/mpeg2video-8-420-i.mkv", "ssim").stderr = "[Parsed_ssim_4 @ 0x1] SSIM All:0.931000 (11.6)\n"
	f.softwareDecodes(0.1)
	mpeg := fakeMPEG2{}
	Register(mpeg)
	t.Cleanup(func() { unregister(mpeg.Name()) })
	h := linuxHost("0xm2")
	devices, _ := probe(t, h, f)
	f.mustRun(t, "-hide_banner -nostdin -nostats -hwaccel m2 -i /s/mpeg2video-8-420.mkv -i /s/mpeg2video-8-420.mkv -filter_complex [0:v]hwdownload,format=nv12,format=yuv420p[a];[1:v]null,format=yuv420p[b];[a][b]ssim -f null -")
	if c := cell(t, devices[0].Decode[MPEG2], sdr8); !c.OK {
		t.Errorf("MPEG-2 within rounding of software: %+v", c)
	}
	if c := cell(t, devices[0].Decode[MPEG2], interlaced); c.OK || !strings.Contains(c.Reason, "SSIM 0.9310") {
		t.Errorf("MPEG-2 far from software: %+v", c)
	}
}

// fakeMPEG2 decodes only MPEG-2, on render nodes of vendor 0xm2.
type fakeMPEG2 struct{ fakeGPU }

func (fakeMPEG2) Name() string { return "m2" }

func (fakeMPEG2) Devices(h Host) []Device {
	if len(RenderNodes(h)) == 0 || RenderNodes(h)[0].Vendor != "0xm2" {
		return nil
	}
	return []Device{{Adapter: "m2", ID: "m2"}}
}

func (fakeMPEG2) Init(Device) []string { return nil }

func (fakeMPEG2) Decode(_ Device, c Codec) []string {
	if c == MPEG2 {
		return []string{"-hwaccel", "m2"}
	}
	return nil
}

func unregister(name string) {
	regMu.Lock()
	defer regMu.Unlock()
	delete(adapters, name)
}

// Encoders run from uploaded software frames, timed as the benchmark; one
// that fails is no encode, with ffmpeg's last word.
func TestProbeEncodes(t *testing.T) {
	f := newFake()
	f.on("-c:v h264_fake").seconds = 0.4
	f.softwareDecodes(0.1)
	devices, _ := probe(t, linuxHost(fakeVendor), f)
	f.mustRun(t, "-hide_banner -nostdin -v error -init_hw_device fake=fk:/dev/dri/renderD128 -f lavfi -i testsrc2=s=1280x720:r=24 -frames:v 48 -vf format=nv12,hwupload -c:v h264_fake -profile:v high"+
		" -b:v 4000000 -maxrate 4000000 -bufsize 8000000 -g 100000 -force_key_frames expr:gte(t,n_forced*1) -f null -")
	m := devices[0]
	if c := cell(t, m.Encode[H264], sdr8); !c.OK || c.Seconds != 0.4 {
		t.Errorf("H.264 encode: %+v", c)
	}
	if c := cell(t, m.Encode[HEVC], hdr10); c.OK || c.Reason != "not offered" {
		t.Errorf("HEVC encode, not offered: %+v", c)
	}
	if !m.Filters[Upload].OK {
		t.Error("an encode from uploaded frames shows upload works")
	}
}

// Filters run on the device's own decode of a sample and compare with
// software's filter by SSIM; one fed by a decode the device lacks is not
// tried.
func TestProbeFilters(t *testing.T) {
	f := newFake()
	hw := "-init_hw_device fake=fk:/dev/dri/renderD128 -hwaccel fake -hwaccel_output_format fake -i /s/"
	f.on(hw+"h264-8-420.mkv", "framemd5").stdout = frames("a", "b")
	f.on(hw+"h264-8-420.mkv", "scale_fake=w=320:h=180:out=8").stderr = "SSIM All:0.991000 (20.4)\n"
	f.softwareDecodes(0.1)
	devices, _ := probe(t, linuxHost(fakeVendor), f)
	f.mustRun(t, "-hide_banner -nostdin -nostats "+hw+"h264-8-420.mkv -i /s/h264-8-420.mkv -filter_complex [0:v]scale_fake=w=320:h=180:out=8,hwdownload,format=nv12,format=yuv420p[a];[1:v]scale=w=320:h=180,format=yuv420p[b];[a][b]ssim -f null -")
	m := devices[0]
	if !m.Filters[Scale].OK || !m.Filters[Download].OK {
		t.Errorf("scale and download: %+v", m.Filters)
	}
	if r := m.Filters[ScaleTo8Bit]; r.OK || !strings.Contains(r.Reason, "does not decode the hevc sample") {
		t.Errorf("10-bit to 8-bit scale with no 10-bit decode to feed it: %+v", r)
	}
	if r := m.Filters[ToneMap]; r.OK || !strings.Contains(r.Reason, "does not decode the hevc sample") {
		t.Errorf("tone map with no HDR decode to feed it: %+v", r)
	}
	if r := m.Filters[Deinterlace]; r.OK || r.Reason != "not offered" {
		t.Errorf("deinterlace, not offered: %+v", r)
	}
}

// A chain fed 10-bit frames for an 8-bit encoder is told so, and its
// frames are downloaded and compared at the encoder's depth: the 10-bit
// SDR scale row and the tone map row both hand on 8-bit frames.
func TestProbeFiltersHandOnAtTheOutputDepth(t *testing.T) {
	f := newFake()
	hw := "-init_hw_device fake=fk:/dev/dri/renderD128 -hwaccel fake -hwaccel_output_format fake -i /s/"
	for _, s := range []string{"hevc-10-420.mkv", "hevc-10-420-hdr.mkv"} {
		f.on(hw+s, "framemd5").stdout = frames("a", "b")
	}
	f.on(hw+"hevc-10-420.mkv", "ssim").stderr = "SSIM All:0.990000 (20.0)\n"
	f.on(hw+"hevc-10-420-hdr.mkv", "ssim").stderr = "SSIM All:0.900000 (10.0)\n"
	f.softwareDecodes(0.1)
	devices, _ := probe(t, linuxHost(fakeVendor), f)
	m := devices[0]
	ssim := "-hide_banner -nostdin -nostats " + hw
	f.mustRun(t, ssim+"hevc-10-420.mkv -i /s/hevc-10-420.mkv -filter_complex "+
		"[0:v]scale_fake=w=320:h=180:out=8,hwdownload,format=nv12,format=yuv420p[a];[1:v]scale=w=320:h=180,format=yuv420p[b];[a][b]ssim -f null -")
	f.mustRun(t, ssim+"hevc-10-420-hdr.mkv -i /s/hevc-10-420-hdr.mkv -filter_complex "+
		"[0:v]scale_fake=w=640:h=360:out=8,tonemap_fake,hwdownload,format=nv12,format=yuv420p[a];"+
		"[1:v]scale=w=640:h=360:out_transfer=bt709:out_primaries=bt709:out_color_matrix=bt709:intent=perceptual,format=yuv420p[b];[a][b]ssim -f null -")
	f.mustRun(t, "-hide_banner -nostdin -v error "+hw+"hevc-10-420.mkv -vf hwdownload,format=p010le -f framemd5 -")
	for _, fl := range []Filter{ScaleTo8Bit, ToneMap} {
		if r := m.Filters[fl]; !r.OK {
			t.Errorf("%s: %+v", fl, r)
		}
	}
}

// Every run on a device has the adapter's environment for it; the
// samples, made and decoded in software, have none.
func TestProbeRunsInTheAdaptersEnvironment(t *testing.T) {
	f := newFake()
	f.softwareDecodes(0.1)
	probe(t, linuxHost(fakeVendor), f)
	for argv, env := range f.envs {
		onDevice := strings.Contains(argv, "-init_hw_device")
		if want := map[bool]string{true: "FAKE_DEVICE=fake:renderD128", false: ""}[onDevice]; env != want {
			t.Errorf("ran with %q, want %q:\n  %s", env, want, argv)
		}
	}
	f = newFake()
	(Prober{Host: linuxHost(fakeVendor), Run: f.run, Now: f.now}).Encodes(context.Background(), H264)
	for argv, env := range f.envs {
		if env != "FAKE_DEVICE=fake:renderD128" {
			t.Errorf("the boot check ran with %q:\n  %s", env, argv)
		}
	}
}

// This host's own matrix, for a person reading the test log; on a Mac
// VideoToolbox is probed. Whether its cells pass depends on the machine.
func TestProbeThisHost(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil || testing.Short() {
		t.Skip("ffmpeg not installed")
	}
	devices, sw, err := Prober{Host: ThisHost(), Run: Exec, Dir: t.TempDir()}.Probe(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if ThisHost().OS == "darwin" && (len(devices) == 0 || devices[0].Device.ID != "videotoolbox") {
		t.Fatalf("a Mac probes VideoToolbox: %v", devices)
	}
	if len(devices) > 0 {
		if c := cell(t, sw.Decode[H264], sdr8); !c.OK {
			t.Errorf("the H.264 sample decodes in software: %+v", c)
		}
	}
	for _, m := range devices {
		for _, col := range DecodeColumns {
			for _, r := range m.Decode[col.Codec] {
				t.Logf("%s decode %s %+v: ok=%v %.3fs %s", m.Device.ID, col.Codec, r.Variant, r.OK, r.Seconds, r.Reason)
			}
		}
		for _, col := range EncodeColumns {
			for _, r := range m.Encode[col.Codec] {
				t.Logf("%s encode %s %+v: ok=%v %.3fs %s", m.Device.ID, col.Codec, r.Variant, r.OK, r.Seconds, r.Reason)
			}
		}
		for _, fl := range Filters {
			r := m.Filters[fl]
			t.Logf("%s filter %s: ok=%v %.3fs %s", m.Device.ID, fl, r.OK, r.Seconds, r.Reason)
		}
	}
}

// The boot check runs encoders alone: no sample is made or decoded.
func TestEncodesRunsOnlyEncoders(t *testing.T) {
	f := newFake()
	p := Prober{Host: linuxHost(fakeVendor), Run: f.run, Dir: "/s", Now: f.now}
	if ok, _ := p.Encodes(context.Background(), H264); !ok {
		t.Error("the fake device encodes H.264")
	}
	if ok, _ := p.Encodes(context.Background(), HEVC); ok {
		t.Error("it does not encode HEVC")
	}
	for _, c := range f.calls {
		if !strings.Contains(c, "-frames:v 48") {
			t.Errorf("ran more than an encoder: %s", c)
		}
	}
	if ok, tried := (Prober{Host: linuxHost(VendorIntel), Run: f.run}).Encodes(context.Background(), H264); ok || tried != nil {
		t.Error("no device, no encoder")
	}
}
