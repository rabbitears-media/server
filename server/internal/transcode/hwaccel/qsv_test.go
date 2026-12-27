package hwaccel

import (
	"strings"
	"testing"
	"testing/fstest"
)

// Quick Sync drives each Intel render node, and only Intel's, only on
// Linux.
func TestQSVDevices(t *testing.T) {
	q := lookup("qsv")
	got := q.Devices(linuxHost(VendorNVIDIA, VendorIntel, VendorAMD, VendorIntel))
	want := []Device{
		{Adapter: "qsv", ID: "qsv:renderD129", Name: "Intel Quick Sync renderD129", Vendor: "intel", Node: "/dev/dri/renderD129"},
		{Adapter: "qsv", ID: "qsv:renderD131", Name: "Intel Quick Sync renderD131", Vendor: "intel", Node: "/dev/dri/renderD131"},
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Errorf("devices %+v, want %+v", got, want)
	}
	if d := q.Devices(linuxHost(VendorAMD, VendorNVIDIA)); d != nil {
		t.Errorf("a host without an Intel GPU: %+v", d)
	}
	if d := q.Devices(Host{OS: "linux", FS: fstest.MapFS{}}); d != nil {
		t.Errorf("a host without /dev/dri: %+v", d)
	}
	unknown := Host{OS: "linux", FS: fstest.MapFS{"dev/dri/renderD128": &fstest.MapFile{}}}
	if d := q.Devices(unknown); d != nil {
		t.Errorf("a render node sysfs names no vendor of: %+v", d)
	}
	intelMac := linuxHost(VendorIntel)
	intelMac.OS = "darwin"
	if d := q.Devices(intelMac); d != nil {
		t.Errorf("off Linux: %+v", d)
	}
}

var qsvDevice = Device{Adapter: "qsv", ID: "qsv:renderD129", Node: "/dev/dri/renderD129"}

// Without the device, oneVPL finds no implementation for an encoder's own
// session, and a decoder's QSV device cannot load the VA-API runtime.
func init() {
	optionChecks["qsv"] = optionCheck{adapter: quickSync{}, device: qsvDevice,
		deviceErrors: []string{"Error creating a MFX session", "failed to load library 'libva-drm.so.2'"}}
}

// qsvInit opens qsvDevice.
const qsvInit = "-init_hw_device vaapi=va:/dev/dri/renderD129,driver=iHD -init_hw_device qsv=qs@va -filter_hw_device qs"

func TestQSVInitAndDecode(t *testing.T) {
	q := lookup("qsv")
	if got := strings.Join(q.Init(qsvDevice), " "); got != qsvInit {
		t.Errorf("init %q", got)
	}
	if env := q.Env(qsvDevice); env != nil {
		t.Errorf("env %q", env)
	}
	for c, dec := range map[Codec]string{H264: "h264_qsv", HEVC: "hevc_qsv", AV1: "av1_qsv", VP9: "vp9_qsv", MPEG2: "mpeg2_qsv"} {
		want := "-hwaccel qsv -hwaccel_output_format qsv -c:v " + dec
		if got := strings.Join(q.Decode(qsvDevice, c), " "); got != want {
			t.Errorf("decode %s: %q, want %q", c, got, want)
		}
	}
	for _, c := range []Codec{"vc1", ProRes} {
		if got := q.Decode(qsvDevice, c); got != nil {
			t.Errorf("decode %s, which stays in software: %q", c, got)
		}
	}
}

func TestQSVFilters(t *testing.T) {
	q := lookup("qsv")
	const toneMap = "hwmap=derive_device=vaapi,format=vaapi,tonemap_vaapi=format=nv12:p=bt709:t=bt709:m=bt709:extra_hw_frames=32,hwmap=derive_device=qsv,format=qsv"
	for _, c := range []struct {
		f    Frames
		want string
	}{
		{Frames{Width: 1280, Height: 536, Depth: 8, Out: 8}, "scale_qsv=w=1280:h=536:format=nv12"},
		{Frames{Width: 1920, Height: 804, Depth: 10, Out: 10}, "scale_qsv=w=1920:h=804:format=p010"},
		{Frames{Width: 1920, Height: 804, Depth: 10, Out: 8}, "scale_qsv=w=1920:h=804:format=nv12"},
		{Frames{Width: 720, Height: 404, Depth: 8, Out: 8, Deinterlace: true}, "deinterlace_qsv=mode=advanced,scale_qsv=w=720:h=404:format=nv12"},
		{Frames{Width: 1280, Height: 536, Depth: 10, Out: 8, ToneMap: true}, "scale_qsv=w=1280:h=536:format=p010," + toneMap},
		{Frames{Width: 1280, Height: 536, Depth: 10, Out: 8, ToneMap: true, Deinterlace: true}, "deinterlace_qsv=mode=advanced,scale_qsv=w=1280:h=536:format=p010," + toneMap},
	} {
		got, ok := q.Filter(qsvDevice, c.f)
		if !ok || got != c.want {
			t.Errorf("%+v: %q %v, want %q", c.f, got, ok, c.want)
		}
	}
	for _, c := range []struct {
		v     Variant
		depth int
		want  string
	}{
		{sdr8, 8, "hwdownload,format=nv12"},
		{hdr10, 10, "hwdownload,format=p010le"},
		{sdr10, 8, "hwdownload,format=nv12"},
		{hdr10, 8, "hwdownload,format=nv12"},
	} {
		if got := q.Download(qsvDevice, c.v, c.depth); got != c.want {
			t.Errorf("download %s at %d bits: %q, want %q", c.v, c.depth, got, c.want)
		}
	}
	for depth, want := range map[int]string{8: "nv12", 10: "p010le"} {
		if pix, up := q.Upload(qsvDevice, depth); pix != want || up != "" {
			t.Errorf("upload %d-bit: %q %q, want %q and no chain", depth, pix, up, want)
		}
	}
}

// A 10-bit SDR source going to H.264 is scaled to 8-bit nv12 on the
// device and downloaded as such, as h264_qsv takes no 10-bit frames.
func TestQSVTenBitSDRToH264(t *testing.T) {
	q := lookup("qsv")
	f := Frames{Width: 1280, Height: 720, Depth: 10, Out: OutDepth(H264)}
	vf, ok := q.Filter(qsvDevice, f)
	if got := vf + "," + q.Download(qsvDevice, sdr10, f.Out); !ok || got != "scale_qsv=w=1280:h=720:format=nv12,hwdownload,format=nv12" {
		t.Errorf("10-bit SDR to H.264: %q %v", got, ok)
	}
}

// Every chain that takes the device's frames begins with a filter that
// takes nothing else, so a decode ffmpeg left in software fails. vpp_qsv
// and hwmap take software frames too, so neither may lead.
func TestQSVChainsTakeOnlyDeviceFrames(t *testing.T) {
	q := lookup("qsv")
	deviceOnly := func(chain string) bool {
		first, _, _ := strings.Cut(chain, ",")
		name, _, _ := strings.Cut(first, "=")
		return first == "format=qsv" || name == "scale_qsv" || name == "deinterlace_qsv" || name == "hwdownload"
	}
	var chains []string
	for _, f := range []Frames{{Depth: 8, Out: 8}, {Depth: 10, Out: 8}, {Depth: 10, Out: 10}, {Depth: 10, Out: 8, ToneMap: true}} {
		for _, di := range []bool{false, true} {
			f.Width, f.Height, f.Deinterlace = 640, 360, di
			vf, _ := q.Filter(qsvDevice, f)
			chains = append(chains, vf)
		}
	}
	for _, col := range DecodeColumns {
		for _, v := range col.Variants {
			chains = append(chains, q.Download(qsvDevice, v, v.Depth), q.Download(qsvDevice, v, 8))
		}
	}
	for _, c := range chains {
		if !deviceOnly(c) {
			t.Errorf("chain does not begin with a filter of device frames alone: %q", c)
		}
	}
}

func TestQSVEncode(t *testing.T) {
	q := lookup("qsv")
	const rc = " -preset veryfast -mbbrc 1 -bf 0 -forced_idr 1"
	for c, want := range map[Codec]string{H264: "-c:v h264_qsv" + rc, HEVC: "-c:v hevc_qsv" + rc} {
		if got := strings.Join(q.Encode(qsvDevice, c), " "); got != want {
			t.Errorf("encode %s: %q, want %q", c, got, want)
		}
	}
	if got := q.Encode(qsvDevice, AV1); got != nil {
		t.Errorf("AV1 encode: %q", got)
	}
	if q.Busy(qsvDevice, "Error during encoding: Device or resource busy") {
		t.Error("busy: Intel's media engines report no session limit")
	}
}

// The prober runs Quick Sync's pieces as ffmpeg command lines on the
// Intel node alone: QSV decoders downloading for the comparison, encoders
// from software frames, and the filters on the device's own decode.
func TestProbeQSV(t *testing.T) {
	f := newFake()
	hw := "-hide_banner -nostdin -v error " + qsvInit + " -hwaccel qsv -hwaccel_output_format qsv -c:v "
	f.on(hw+"h264_qsv -i /s/h264-8-420.mkv", "framemd5").stdout = frames("a", "b")
	f.on(hw+"h264_qsv -i /s/h264-8-420-i.mkv", "framemd5").stdout = frames("a", "b")
	f.on(hw+"hevc_qsv -i /s/hevc-10-420.mkv", "framemd5").stdout = frames("a", "b")
	f.on(hw+"hevc_qsv -i /s/hevc-10-420-hdr.mkv", "framemd5").stdout = frames("a", "b")
	f.on("hevc_qsv -i /s/hevc-10-420-hdr.mkv -i /s/hevc-10-420-hdr.mkv", "tonemap_vaapi").stderr = "SSIM All:0.912000 (10.6)\n"
	f.on("h264_qsv -i /s/h264-8-420.mkv -i /s/h264-8-420.mkv", "scale_qsv=w=320:h=180").stderr = "SSIM All:0.991000 (20.4)\n"
	f.on("hevc_qsv -i /s/hevc-10-420.mkv -i /s/hevc-10-420.mkv", "scale_qsv=w=320:h=180").stderr = "SSIM All:0.990000 (20.0)\n"
	f.on("h264_qsv -i /s/h264-8-420-i.mkv -i", "deinterlace_qsv").stderr = "SSIM All:0.931000 (11.6)\n"
	f.softwareDecodes(0.1)
	devices, _ := probe(t, linuxHost(VendorNVIDIA, VendorIntel), f)
	if len(devices) != 1 || devices[0].Device.ID != "qsv:renderD129" {
		t.Fatalf("devices %+v", devices)
	}
	m := devices[0]

	f.mustRun(t, hw+"h264_qsv -i /s/h264-8-420.mkv -vf hwdownload,format=nv12 -f framemd5 -")
	f.mustRun(t, hw+"hevc_qsv -i /s/hevc-10-420-hdr.mkv -vf hwdownload,format=p010le -f framemd5 -")
	f.mustRun(t, hw+"av1_qsv -i /s/av1-10-420.mkv -vf hwdownload,format=p010le -f framemd5 -")
	f.mustRun(t, "-hide_banner -nostdin -nostats "+qsvInit+" -hwaccel qsv -hwaccel_output_format qsv -c:v mpeg2_qsv -i /s/mpeg2video-8-420.mkv -i /s/mpeg2video-8-420.mkv"+
		" -filter_complex [0:v]hwdownload,format=nv12,format=yuv420p[a];[1:v]null,format=yuv420p[b];[a][b]ssim -f null -")
	f.mustRun(t, "-hide_banner -nostdin -v error "+qsvInit+" -f lavfi -i testsrc2=s=1280x720:r=24 -frames:v 48 -vf format=nv12"+
		" -c:v h264_qsv -preset veryfast -mbbrc 1 -bf 0 -forced_idr 1 -profile:v high -b:v 4000000 -maxrate 4000000 -bufsize 8000000 -g 100000 -force_key_frames expr:gte(t,n_forced*1) -f null -")
	f.mustRun(t, "-hide_banner -nostdin -v error "+qsvInit+" -f lavfi -i testsrc2=s=1280x720:r=24 -frames:v 48 -vf format=p010le"+
		" -c:v hevc_qsv -preset veryfast -mbbrc 1 -bf 0 -forced_idr 1 -profile:v main10 -tag:v hvc1 -color_primaries bt2020 -color_trc smpte2084 -colorspace bt2020nc"+
		" -b:v 4000000 -maxrate 4000000 -bufsize 8000000 -g 100000 -force_key_frames expr:gte(t,n_forced*1) -f null -")
	f.mustRun(t, "-hide_banner -nostdin -nostats "+qsvInit+" -hwaccel qsv -hwaccel_output_format qsv -c:v hevc_qsv -i /s/hevc-10-420-hdr.mkv -i /s/hevc-10-420-hdr.mkv"+
		" -filter_complex [0:v]scale_qsv=w=640:h=360:format=p010,hwmap=derive_device=vaapi,format=vaapi,tonemap_vaapi=format=nv12:p=bt709:t=bt709:m=bt709:extra_hw_frames=32,hwmap=derive_device=qsv,format=qsv,"+
		"hwdownload,format=nv12,format=yuv420p[a];"+
		"[1:v]scale=w=640:h=360:out_transfer=bt709:out_primaries=bt709:out_color_matrix=bt709:intent=perceptual,format=yuv420p[b];[a][b]ssim -f null -")
	f.mustRun(t, "-hide_banner -nostdin -nostats "+qsvInit+" -hwaccel qsv -hwaccel_output_format qsv -c:v hevc_qsv -i /s/hevc-10-420.mkv -i /s/hevc-10-420.mkv"+
		" -filter_complex [0:v]scale_qsv=w=320:h=180:format=nv12,hwdownload,format=nv12,format=yuv420p[a];[1:v]scale=w=320:h=180,format=yuv420p[b];[a][b]ssim -f null -")
	f.mustRun(t, "-hide_banner -nostdin -nostats "+qsvInit+" -hwaccel qsv -hwaccel_output_format qsv -c:v h264_qsv -i /s/h264-8-420-i.mkv -i /s/h264-8-420-i.mkv"+
		" -filter_complex [0:v]deinterlace_qsv=mode=advanced,scale_qsv=w=640:h=360:format=nv12,hwdownload,format=nv12,format=yuv420p[a];[1:v]bwdif,format=yuv420p[b];[a][b]ssim -f null -")

	if c := cell(t, m.Decode[H264], sdr8); !c.OK {
		t.Errorf("H.264 decode: %+v", c)
	}
	if c := cell(t, m.Decode[ProRes], pro422); c.OK || c.Reason != "not offered" {
		t.Errorf("ProRes decode: %+v", c)
	}
	for _, c := range []Codec{H264, HEVC} {
		if !m.Encodes(c) {
			t.Errorf("%s encode: %+v", c, m.Encode[c])
		}
	}
	for _, fl := range Filters {
		if r := m.Filters[fl]; !r.OK {
			t.Errorf("filter %s: %+v", fl, r)
		}
	}
	f.mustRun(t, "-hide_banner -nostdin -v verbose "+qsvInit+" -f lavfi -i nullsrc=s=64x64 -frames:v 1 -f null -")
	if len(m.Checks) != 3 || !strings.HasSuffix(m.Checks[1].Command[0], "vainfo") || m.Checks[1].Env[0] != "LIBVA_DRIVER_NAME=iHD" ||
		strings.Join(m.Checks[2].Command, " ") != "cat /sys/module/i915/parameters/enable_guc" {
		t.Errorf("checks %+v", m.Checks)
	}
	if len(f.tools) != 2 || !strings.HasSuffix(f.tools[0], "vainfo --display drm --device /dev/dri/renderD129") {
		t.Errorf("tools ran %q", f.tools)
	}
}
