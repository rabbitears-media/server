package hwaccel

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// An AMD render node is a VAAPI device of its own; Intel's and NVIDIA's
// are not, and no other system has render nodes.
func TestVAAPIDevices(t *testing.T) {
	amd := func(node string) Device {
		return Device{Adapter: "vaapi", ID: "vaapi:" + node, Name: "AMD " + node, Vendor: "amd", Node: "/dev/dri/" + node}
	}
	unnamed := fstest.MapFS{"dev/dri/renderD128": &fstest.MapFile{}}
	cases := []struct {
		name string
		host Host
		want []Device
	}{
		{"an AMD GPU behind an Intel one", linuxHost(VendorIntel, VendorAMD), []Device{amd("renderD129")}},
		{"two AMD GPUs about an NVIDIA one", linuxHost(VendorAMD, VendorNVIDIA, VendorAMD), []Device{amd("renderD128"), amd("renderD130")}},
		{"Intel and NVIDIA only", linuxHost(VendorIntel, VendorNVIDIA), nil},
		{"a node sysfs names no vendor for", Host{OS: "linux", FS: unnamed}, nil},
		{"macOS with the same tree", Host{OS: "darwin", FS: linuxHost(VendorAMD).FS}, nil},
		{"Windows with the same tree", Host{OS: "windows", FS: linuxHost(VendorAMD).FS}, nil},
	}
	for _, c := range cases {
		if got := (vaapi{}).Devices(c.host); !slices.Equal(got, c.want) {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// The probe runs every VAAPI pipeline with exactly these command lines, on
// the device's own node and driver, in the server's own environment.
func TestVAAPIProbeArgs(t *testing.T) {
	f := newFake()
	const (
		open = "-init_hw_device vaapi=va:/dev/dri/renderD129,driver=radeonsi -filter_hw_device va"
		dec  = "-hwaccel vaapi -hwaccel_device va -hwaccel_output_format vaapi"
		ssim = "-hide_banner -nostdin -nostats " + open + " " + dec
		rate = " -b:v 4000000 -maxrate 4000000 -bufsize 8000000 -g 100000 -force_key_frames expr:gte(t,n_forced*1)"
	)
	for _, s := range []string{"h264-8-420.mkv", "h264-8-420-i.mkv", "hevc-10-420.mkv"} {
		f.on(open+" "+dec+" -i /s/"+s, "framemd5").stdout = frames("a", "b")
	}
	f.on("scale_vaapi=w=320:h=180").stderr = "SSIM All:0.990000 (20.0)\n"
	f.on("deinterlace_vaapi").stderr = "SSIM All:0.950000 (13.0)\n"
	f.softwareDecodes(0.1)
	devices, _ := probe(t, linuxHost(VendorIntel, VendorAMD), f)
	if len(devices) != 1 || devices[0].Device.ID != "vaapi:renderD129" {
		t.Fatalf("devices %+v", devices)
	}
	m := devices[0]

	f.mustRun(t, "-hide_banner -nostdin -v error "+open+" "+dec+" -i /s/h264-8-420.mkv -vf hwdownload,format=nv12 -f framemd5 -")
	f.mustRun(t, "-hide_banner -nostdin -v error "+open+" "+dec+" -i /s/hevc-10-420-hdr.mkv -vf hwdownload,format=p010le -f framemd5 -")
	f.mustRun(t, "-hide_banner -nostdin -v error "+open+" "+dec+" -i /s/av1-10-420.mkv -vf hwdownload,format=p010le -f framemd5 -")
	f.mustRun(t, "-hide_banner -nostdin -v error "+open+" "+dec+" -i /s/vp9-8-420.mkv -vf hwdownload,format=nv12 -f framemd5 -")
	f.mustRun(t, ssim+" -i /s/mpeg2video-8-420-i.mkv -i /s/mpeg2video-8-420-i.mkv -filter_complex [0:v]hwdownload,format=nv12,format=yuv420p[a];[1:v]null,format=yuv420p[b];[a][b]ssim -f null -")
	f.mustRun(t, "-hide_banner -nostdin -v error "+open+" -f lavfi -i testsrc2=s=1280x720:r=24 -frames:v 48 -vf format=nv12,hwupload"+
		" -c:v h264_vaapi -rc_mode VBR -bf 0 -sei -a53_cc -profile:v high"+rate+" -f null -")
	f.mustRun(t, "-hide_banner -nostdin -v error "+open+" -f lavfi -i testsrc2=s=1280x720:r=24 -frames:v 48 -vf format=p010le,hwupload"+
		" -c:v hevc_vaapi -rc_mode VBR -bf 0 -sei -a53_cc -flags:v -global_header -bsf:v extract_extradata=remove=0"+
		" -profile:v main10 -tag:v hvc1 -color_primaries bt2020 -color_trc smpte2084 -colorspace bt2020nc"+rate+" -f null -")
	f.mustRun(t, ssim+" -i /s/h264-8-420.mkv -i /s/h264-8-420.mkv -filter_complex "+
		"[0:v]scale_vaapi=w=320:h=180:format=nv12,hwdownload,format=nv12,format=yuv420p[a];[1:v]scale=w=320:h=180,format=yuv420p[b];[a][b]ssim -f null -")
	f.mustRun(t, ssim+" -i /s/hevc-10-420.mkv -i /s/hevc-10-420.mkv -filter_complex "+
		"[0:v]scale_vaapi=w=320:h=180:format=nv12,hwdownload,format=nv12,format=yuv420p[a];[1:v]scale=w=320:h=180,format=yuv420p[b];[a][b]ssim -f null -")
	f.mustRun(t, ssim+" -i /s/h264-8-420-i.mkv -i /s/h264-8-420-i.mkv -filter_complex "+
		"[0:v]deinterlace_vaapi=rate=frame,scale_vaapi=w=640:h=360:format=nv12,hwdownload,format=nv12,format=yuv420p[a];[1:v]bwdif,format=yuv420p[b];[a][b]ssim -f null -")

	if c := cell(t, m.Decode[ProRes], pro422); c.OK || c.Reason != "not offered" {
		t.Errorf("ProRes, which AMD does not decode: %+v", c)
	}
	if r := m.Filters[ToneMap]; r.OK || r.Reason != "not offered" {
		t.Errorf("tone map, not offered: %+v", r)
	}
	for _, fl := range []Filter{Scale, ScaleTo8Bit, Deinterlace} {
		if !m.Filters[fl].OK {
			t.Errorf("%s: %+v", fl, m.Filters[fl])
		}
	}
	if !m.Encodes(H264) || !m.Encodes(HEVC) {
		t.Errorf("both encoders pass: %+v", m.Encode)
	}
	for argv, env := range f.envs {
		if env != "" {
			t.Errorf("ran with %q:\n  %s", env, argv)
		}
	}
	f.mustRun(t, "-hide_banner -nostdin -v verbose "+open+" -f lavfi -i nullsrc=s=64x64 -frames:v 1 -f null -")
	if len(m.Checks) != 2 || m.Checks[1].Env[0] != "LIBVA_DRIVER_NAME=radeonsi" {
		t.Errorf("checks %+v", m.Checks)
	}
	if len(f.tools) != 1 || !strings.HasSuffix(f.tools[0], "vainfo --display drm --device /dev/dri/renderD129") {
		t.Errorf("tools ran %q", f.tools)
	}
}

// What each method gives, at both depths, where the probe reaches only one.
func TestVAAPIArgs(t *testing.T) {
	a, d := vaapi{}, Device{Adapter: "vaapi", ID: "vaapi:renderD130", Vendor: "amd", Node: "/dev/dri/renderD130"}
	if got := strings.Join(a.Init(d), " "); got != "-init_hw_device vaapi=va:/dev/dri/renderD130,driver=radeonsi -filter_hw_device va" {
		t.Errorf("init: %s", got)
	}
	for _, c := range []Codec{H264, HEVC, AV1, VP9, MPEG2} {
		if got := strings.Join(a.Decode(d, c), " "); got != "-hwaccel vaapi -hwaccel_device va -hwaccel_output_format vaapi" {
			t.Errorf("decode %s: %s", c, got)
		}
	}
	for _, c := range []Codec{ProRes, "vc1"} {
		if got := a.Decode(d, c); got != nil {
			t.Errorf("decode %s, which stays in software: %v", c, got)
		}
	}
	for _, c := range []struct {
		depth   int
		pix, up string
	}{{8, "nv12", "hwupload"}, {10, "p010le", "hwupload"}} {
		if pix, up := a.Upload(d, c.depth); pix != c.pix || up != c.up {
			t.Errorf("upload at %d bits: %s %s", c.depth, pix, up)
		}
	}
	if vf, ok := a.Filter(d, Frames{Width: 854, Height: 480, Depth: 10, Out: 10, Deinterlace: true}); !ok || vf != "deinterlace_vaapi=rate=frame,scale_vaapi=w=854:h=480:format=p010le" {
		t.Errorf("deinterlace at 10 bits: %q %v", vf, ok)
	}
	if vf, ok := a.Filter(d, Frames{Width: 1280, Height: 720, Depth: 10, Out: 8, ToneMap: true}); ok {
		t.Errorf("tone map offered: %s", vf)
	}
	if got := a.Encode(d, AV1); got != nil {
		t.Errorf("AV1 encode, not offered: %v", got)
	}
	if a.Env(d) != nil || a.Busy(d, "anything") {
		t.Error("VAAPI needs no environment and is never busy")
	}
}

// Each chain hands frames on at the depth the output's encoder takes,
// whatever the source's: 10-bit SDR to H.264 leaves the device's scaler
// as 8-bit frames, and 8-bit to HEVC as 10-bit ones. Download moves them
// at that depth.
func TestVAAPIDepths(t *testing.T) {
	a, d := vaapi{}, Device{Adapter: "vaapi", ID: "vaapi:renderD128", Vendor: "amd", Node: "/dev/dri/renderD128"}
	for _, c := range []struct {
		name    string
		v       Variant
		out     int
		chain   string
		dlChain string
	}{
		{"8-bit to H.264", sdr8, 8, "scale_vaapi=w=1280:h=720:format=nv12", "hwdownload,format=nv12"},
		{"10-bit SDR to H.264", sdr10, 8, "scale_vaapi=w=1280:h=720:format=nv12", "hwdownload,format=nv12"},
		{"HDR10 kept as HEVC", hdr10, 10, "scale_vaapi=w=1280:h=720:format=p010le", "hwdownload,format=p010le"},
		{"8-bit to HEVC", sdr8, 10, "scale_vaapi=w=1280:h=720:format=p010le", "hwdownload,format=p010le"},
	} {
		if vf, ok := a.Filter(d, Frames{Width: 1280, Height: 720, Depth: c.v.Depth, Out: c.out}); !ok || vf != c.chain {
			t.Errorf("%s: chain %q %v, want %q", c.name, vf, ok, c.chain)
		}
		if got := a.Download(d, c.v, c.out); got != c.dlChain {
			t.Errorf("%s: download %q, want %q", c.name, got, c.dlChain)
		}
	}
	for _, v := range []Variant{sdr8, sdr10, hdr10} {
		if got, want := a.Download(d, v, v.Depth), "hwdownload,format="+SemiPlanar(v); got != want {
			t.Errorf("download %v as decoded: %q, want %q", v, got, want)
		}
	}
}

// vaapiOnly are the filters that take nothing but VAAPI frames.
var vaapiOnly = []string{"scale_vaapi", "deinterlace_vaapi", "hwdownload"}

// Every chain that takes frames on the device starts with a filter that
// takes only those, so a decode ffmpeg quietly did in software fails.
func TestVAAPIChainsTakeOnlyDeviceFrames(t *testing.T) {
	a, d := vaapi{}, Device{Adapter: "vaapi", Vendor: "amd", Node: "/dev/dri/renderD128"}
	first := func(chain string) string { return strings.SplitN(strings.SplitN(chain, ",", 2)[0], "=", 2)[0] }
	for _, depth := range []int{8, 10} {
		for _, out := range []int{8, 10} {
			for _, deint := range []bool{false, true} {
				for _, tm := range []bool{false, true} {
					fr := Frames{Width: 640, Height: 360, Depth: depth, Out: out, Deinterlace: deint, ToneMap: tm}
					if vf, ok := a.Filter(d, fr); ok && !slices.Contains(vaapiOnly, first(vf)) {
						t.Errorf("filter %+v starts with %s", fr, first(vf))
					}
				}
			}
		}
	}
	for _, col := range DecodeColumns {
		for _, v := range col.Variants {
			for _, depth := range []int{v.Depth, 8} {
				if dl := a.Download(d, v, depth); !slices.Contains(vaapiOnly, first(dl)) {
					t.Errorf("download %+v at %d bits starts with %s", v, depth, first(dl))
				}
			}
		}
	}
}

func init() {
	optionChecks["vaapi"] = optionCheck{adapter: vaapi{},
		device: Device{Adapter: "vaapi", ID: "vaapi:renderD129", Name: "AMD renderD129", Vendor: "amd", Node: "/dev/dri/renderD129"}}
}
