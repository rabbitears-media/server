package hwaccel

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

// nvidiaHost is a Linux machine with NVIDIA's proprietary driver: a node
// for each of minors, and /proc listing gpus, each PCI bus id's device
// minor and model.
func nvidiaHost(minors []int, gpus map[string]gpuInfo) Host {
	fsys := fstest.MapFS{
		"dev/nvidiactl":                          {},
		"dev/nvidia-uvm":                         {},
		"dev/nvidia-uvm-tools":                   {},
		"dev/nvidia-modeset":                     {},
		"dev/nvidia-caps/nvidia-cap1":            {},
		"dev/dri/renderD128":                     {},
		"sys/class/drm/renderD128/device/vendor": {Data: []byte(VendorNVIDIA + "\n")},
	}
	for _, m := range minors {
		fsys[fmt.Sprintf("dev/nvidia%d", m)] = &fstest.MapFile{}
	}
	for bus, g := range gpus {
		info := fmt.Sprintf("Model: \t\t %s\nIRQ:   \t\t 145\nGPU UUID: \t GPU-5e1f\nBus Type: \t PCIe\nBus Location: \t %s\nDevice Minor: \t %d\nGPU Excluded:\t No\n", g.model, bus, g.minor)
		fsys["proc/driver/nvidia/gpus/"+bus+"/information"] = &fstest.MapFile{Data: []byte(info)}
	}
	return Host{OS: "linux", FS: fsys}
}

type gpuInfo struct {
	minor int
	model string
}

func describe(ds []Device) string {
	var out []string
	for _, d := range ds {
		out = append(out, fmt.Sprintf("%s|%s|%s|%s|%s", d.Adapter, d.ID, d.Name, d.Vendor, d.Node))
	}
	return strings.Join(out, "\n")
}

// Every GPU the proprietary driver has a node for is a device, in PCI bus
// order, whatever order the driver numbered the nodes in; nothing else
// is, nouveau's render nodes included.
func TestNVENCDevices(t *testing.T) {
	two := nvidiaHost([]int{0, 1}, map[string]gpuInfo{
		"0000:0a:00.0": {0, "Tesla T4"},
		"0000:01:00.0": {1, "NVIDIA GeForce RTX 4060"},
	})
	cases := []struct {
		name string
		host Host
		want string
	}{
		{"two GPUs, nodes numbered against bus order", two,
			"nvenc|nvenc:0|NVIDIA GeForce RTX 4060|nvidia|/dev/nvidia1\nnvenc|nvenc:1|Tesla T4|nvidia|/dev/nvidia0"},
		{"a container given the second GPU alone",
			nvidiaHost([]int{1}, map[string]gpuInfo{"0000:0a:00.0": {1, "Tesla T4"}}),
			"nvenc|nvenc:0|Tesla T4|nvidia|/dev/nvidia1"},
		{"a GPU /proc lists without a node here",
			nvidiaHost([]int{1}, map[string]gpuInfo{"0000:01:00.0": {0, "NVIDIA GeForce RTX 4060"}, "0000:0a:00.0": {1, "Tesla T4"}}),
			"nvenc|nvenc:0|Tesla T4|nvidia|/dev/nvidia1"},
		{"nodes without /proc",
			nvidiaHost([]int{2, 0}, nil),
			"nvenc|nvenc:0|NVIDIA GPU nvidia0|nvidia|/dev/nvidia0\nnvenc|nvenc:1|NVIDIA GPU nvidia2|nvidia|/dev/nvidia2"},
		{"Intel and AMD only", linuxHost(VendorIntel, VendorAMD), ""},
		{"nouveau's render node", linuxHost(VendorNVIDIA), ""},
		{"no control node", Host{OS: "linux", FS: fstest.MapFS{"dev/nvidia0": {}}}, ""},
		{"macOS", Host{OS: "darwin", FS: two.FS}, ""},
		{"Windows", Host{OS: "windows", FS: two.FS}, ""},
	}
	for _, c := range cases {
		if got := describe(nvenc{}.Devices(c.host)); got != c.want {
			t.Errorf("%s:\n%s\nwant\n%s", c.name, got, c.want)
		}
	}
}

// nvidia1 is the second CUDA device, so an ordinal taken from anywhere
// but the ID shows.
var nvidia1 = Device{Adapter: "nvenc", ID: "nvenc:1", Name: "Tesla T4", Vendor: "nvidia", Node: "/dev/nvidia0"}

func init() {
	optionChecks["nvenc"] = optionCheck{adapter: nvenc{}, device: nvidia1, deviceErrors: []string{"libcuda"}}
}

func TestNVENCArguments(t *testing.T) {
	a := nvenc{}
	if got := strings.Join(a.Init(nvidia1), " "); got != "-init_hw_device cuda=cu:1 -filter_hw_device cu" {
		t.Errorf("init: %s", got)
	}
	if got := strings.Join(a.Env(nvidia1), " "); got != "CUDA_DEVICE_ORDER=PCI_BUS_ID" {
		t.Errorf("env: %q", got)
	}
	nvdec := "-hwaccel cuda -hwaccel_device cu -hwaccel_output_format cuda -threads 1"
	for c, want := range map[Codec]string{
		H264: nvdec, HEVC: nvdec, VP9: nvdec, MPEG2: nvdec,
		AV1:    nvdec + " -c:v av1",
		ProRes: "", "vc1": "", "mpeg4": "",
	} {
		if got := strings.Join(a.Decode(nvidia1, c), " "); got != want {
			t.Errorf("decode %s: %q, want %q", c, got, want)
		}
	}
	for _, c := range []struct {
		v     Variant
		depth int
		want  string
	}{
		{sdr8, 8, "hwdownload,format=nv12"},
		{interlaced, 8, "hwdownload,format=nv12"},
		{sdr10, 10, "hwdownload,format=p010le"},
		{hdr10, 10, "hwdownload,format=p010le"},
		{sdr10, 8, "hwdownload,format=nv12"},
		{hdr10, 8, "hwdownload,format=nv12"},
		{sdr8, 10, "hwdownload,format=p010le"},
	} {
		if got := a.Download(nvidia1, c.v, c.depth); got != c.want {
			t.Errorf("download %v at %d bits: %s, want %s", c.v, c.depth, got, c.want)
		}
	}
	for depth, want := range map[int]string{8: "nv12 hwupload", 10: "p010le hwupload"} {
		if pix, up := a.Upload(nvidia1, depth); pix+" "+up != want {
			t.Errorf("upload %d-bit: %s %s, want %s", depth, pix, up, want)
		}
	}
	tonemap := "tonemap_cuda=tonemap=bt2390:transfer=bt709:matrix=bt709:primaries=bt709:peak=100:desat=0:format=nv12"
	for _, c := range []struct {
		name string
		f    Frames
		want string
	}{
		{"8-bit SDR to H.264", Frames{Width: 1280, Height: 536, Depth: 8, Out: 8}, "scale_cuda=w=1280:h=536"},
		{"10-bit SDR to H.264", Frames{Width: 1280, Height: 536, Depth: 10, Out: 8}, "scale_cuda=w=1280:h=536:format=nv12"},
		{"HDR10 kept as HEVC", Frames{Width: 1920, Height: 804, Depth: 10, Out: 10}, "scale_cuda=w=1920:h=804"},
		{"8-bit SDR to HEVC", Frames{Width: 1920, Height: 804, Depth: 8, Out: 10}, "scale_cuda=w=1920:h=804:format=p010le"},
		{"HDR10 tone-mapped to H.264", Frames{Width: 1920, Height: 804, Depth: 10, Out: 8, ToneMap: true}, "scale_cuda=w=1920:h=804," + tonemap},
		{"interlaced to H.264", Frames{Width: 720, Height: 404, Depth: 8, Out: 8, Deinterlace: true}, "bwdif_cuda=mode=send_field,scale_cuda=w=720:h=404"},
		{"interlaced 10-bit SDR to H.264", Frames{Width: 720, Height: 404, Depth: 10, Out: 8, Deinterlace: true},
			"bwdif_cuda=mode=send_field,scale_cuda=w=720:h=404:format=nv12"},
		{"interlaced HDR10 tone-mapped to H.264", Frames{Width: 854, Height: 358, Depth: 10, Out: 8, ToneMap: true, Deinterlace: true},
			"bwdif_cuda=mode=send_field,scale_cuda=w=854:h=358," + tonemap},
	} {
		if got, ok := a.Filter(nvidia1, c.f); !ok || got != c.want {
			t.Errorf("%s: %q %v, want %q", c.name, got, ok, c.want)
		}
	}
	for c, want := range map[Codec]string{
		H264: "-c:v h264_nvenc -preset p2 -tune hq -rc vbr -bf 0 -forced-idr 1",
		HEVC: "-c:v hevc_nvenc -preset p3 -tune hq -rc vbr -bf 0 -forced-idr 1 -spatial-aq 1 -aq-strength 15",
		AV1:  "",
	} {
		if got := strings.Join(a.Encode(nvidia1, c), " "); got != want {
			t.Errorf("encode %s: %q, want %q", c, got, want)
		}
	}
}

// A consumer card's limit of simultaneous NVENC sessions shows as ffmpeg's
// report of nvEncOpenEncodeSessionEx failing out of memory; that alone is
// the device being busy.
func TestNVENCBusy(t *testing.T) {
	a := nvenc{}
	for stderr, want := range map[string]bool{
		"[h264_nvenc @ 0x55d0c8a3c0] OpenEncodeSessionEx failed: out of memory (10): (no details)\n" +
			"[vost#0:0/h264_nvenc @ 0x55d0c8a3c0] Error while opening encoder - maybe incorrect parameters such as bit_rate, rate, width or height\n" +
			"Conversion failed!": true,
		"[hevc_nvenc @ 0x1] OpenEncodeSessionEx failed: unsupported device (2): (no details)\nConversion failed!": false,
		"[hevc_nvenc @ 0x1] CreateBitstreamBuffer failed: out of memory (10): (no details)\nConversion failed!":   false,
		"[hevc_nvenc @ 0x1] 10 bit encode not supported\nError while opening encoder":                             false,
		"Cannot load libcuda.so.1\nDevice creation failed: -1.":                                                   false,
	} {
		if got := a.Busy(nvidia1, stderr); got != want {
			t.Errorf("busy %v, want %v:\n%s", got, want, stderr)
		}
	}
}

// cudaOnly are the filters that refuse frames not in CUDA memory.
var cudaOnly = []string{"scale_cuda", "bwdif_cuda", "tonemap_cuda", "hwdownload"}

// Every chain over decoded frames starts with a filter that takes only
// CUDA frames, so a decode ffmpeg left in software fails.
func TestNVENCChainsStartOnTheDevice(t *testing.T) {
	a := nvenc{}
	first := func(chain string) string {
		f, _, _ := strings.Cut(chain, ",")
		f, _, _ = strings.Cut(f, "=")
		return f
	}
	for _, v := range []Variant{sdr8, interlaced, sdr10, hdr10} {
		for _, out := range []int{8, 10} {
			if f := first(a.Download(nvidia1, v, out)); !slices.Contains(cudaOnly, f) {
				t.Errorf("download of %v at %d bits starts with %s", v, out, f)
			}
			for _, tm := range []bool{false, true} {
				for _, di := range []bool{false, true} {
					chain, _ := a.Filter(nvidia1, Frames{Width: 640, Height: 360, Depth: v.Depth, Out: out, ToneMap: tm, Deinterlace: di})
					if f := first(chain); !slices.Contains(cudaOnly, f) {
						t.Errorf("filter of %v to %d bits, tone map %v, deinterlace %v starts with %s", v, out, tm, di, f)
					}
				}
			}
		}
	}
}

// The probe runs NVIDIA's pipelines as the adapter builds them, every run
// on the GPU in CUDA's PCI bus order, and what a GPU lacks, as AV1 decode
// or a 10-bit encoder, shows as a failed cell with the driver's word, not
// as an assumption.
func TestNVENCProbe(t *testing.T) {
	f := newFake()
	open := "-init_hw_device cuda=cu:0 -filter_hw_device cu"
	hw := open + " -hwaccel cuda -hwaccel_device cu -hwaccel_output_format cuda -threads 1"
	for _, s := range []string{"h264-8-420.mkv", "h264-8-420-i.mkv", "hevc-10-420.mkv", "hevc-10-420-hdr.mkv"} {
		f.on(hw+" -i /s/"+s, "framemd5").stdout = frames("a", "b")
	}
	r := f.on(hw + " -c:v av1 -i /s/av1-8-420.mkv")
	r.stderr, r.fail = "[av1 @ 0x1] Hardware is lacking required capabilities\nConversion failed!", true
	r = f.on("-c:v hevc_nvenc")
	r.stderr, r.fail = "[hevc_nvenc @ 0x1] 10 bit encode not supported\nError while opening encoder", true
	f.on("bwdif_cuda").stderr = "SSIM All:0.951000 (13.1)\n"
	f.on("tonemap_cuda").stderr = "SSIM All:0.874000 (9.0)\n"
	f.on("scale_cuda").stderr = "SSIM All:0.993000 (21.5)\n"
	f.softwareDecodes(0.1)
	devices, _ := probe(t, nvidiaHost([]int{0}, map[string]gpuInfo{"0000:01:00.0": {0, "NVIDIA GeForce GTX 1050"}}), f)
	if len(devices) != 1 || devices[0].Device != (Device{Adapter: "nvenc", ID: "nvenc:0", Name: "NVIDIA GeForce GTX 1050", Vendor: "nvidia", Node: "/dev/nvidia0"}) {
		t.Fatalf("devices %+v", devices)
	}
	m := devices[0]

	pre := "-hide_banner -nostdin -v error "
	ssim := "-hide_banner -nostdin -nostats " + hw
	rate := " -b:v 4000000 -maxrate 4000000 -bufsize 8000000 -g 100000 -force_key_frames expr:gte(t,n_forced*1)"
	f.mustRun(t, pre+hw+" -i /s/h264-8-420.mkv -vf hwdownload,format=nv12 -f framemd5 -")
	f.mustRun(t, pre+hw+" -c:v av1 -i /s/av1-10-420-hdr.mkv -vf hwdownload,format=p010le -f framemd5 -")
	f.mustRun(t, ssim+" -i /s/mpeg2video-8-420.mkv -i /s/mpeg2video-8-420.mkv -filter_complex [0:v]hwdownload,format=nv12,format=yuv420p[a];[1:v]null,format=yuv420p[b];[a][b]ssim -f null -")
	f.mustRun(t, pre+open+" -f lavfi -i testsrc2=s=1280x720:r=24 -frames:v 48 -vf format=nv12,hwupload -c:v h264_nvenc -preset p2 -tune hq -rc vbr -bf 0 -forced-idr 1 -profile:v high"+rate+" -f null -")
	f.mustRun(t, pre+open+" -f lavfi -i testsrc2=s=1280x720:r=24 -frames:v 48 -vf format=p010le,hwupload -c:v hevc_nvenc -preset p3 -tune hq -rc vbr -bf 0 -forced-idr 1 -spatial-aq 1 -aq-strength 15"+
		" -profile:v main10 -tag:v hvc1 -color_primaries bt2020 -color_trc smpte2084 -colorspace bt2020nc"+rate+" -f null -")
	f.mustRun(t, ssim+" -i /s/h264-8-420.mkv -i /s/h264-8-420.mkv -filter_complex [0:v]scale_cuda=w=320:h=180,hwdownload,format=nv12,format=yuv420p[a];[1:v]scale=w=320:h=180,format=yuv420p[b];[a][b]ssim -f null -")
	f.mustRun(t, ssim+" -i /s/hevc-10-420.mkv -i /s/hevc-10-420.mkv -filter_complex [0:v]scale_cuda=w=320:h=180:format=nv12,hwdownload,format=nv12,format=yuv420p[a];[1:v]scale=w=320:h=180,format=yuv420p[b];[a][b]ssim -f null -")
	f.mustRun(t, ssim+" -i /s/hevc-10-420-hdr.mkv -i /s/hevc-10-420-hdr.mkv -filter_complex [0:v]scale_cuda=w=640:h=360,tonemap_cuda=tonemap=bt2390:transfer=bt709:matrix=bt709:primaries=bt709:peak=100:desat=0:format=nv12,hwdownload,format=nv12,format=yuv420p[a];"+
		"[1:v]scale=w=640:h=360:out_transfer=bt709:out_primaries=bt709:out_color_matrix=bt709:intent=perceptual,format=yuv420p[b];[a][b]ssim -f null -")
	f.mustRun(t, ssim+" -i /s/h264-8-420-i.mkv -i /s/h264-8-420-i.mkv -filter_complex [0:v]bwdif_cuda=mode=send_field,scale_cuda=w=640:h=360,hwdownload,format=nv12,format=yuv420p[a];[1:v]bwdif,format=yuv420p[b];[a][b]ssim -f null -")
	for argv, env := range f.envs {
		if want := map[bool]string{true: "CUDA_DEVICE_ORDER=PCI_BUS_ID", false: ""}[strings.Contains(argv, open)]; env != want {
			t.Errorf("ran with %q, want %q:\n  %s", env, want, argv)
		}
	}

	if c := cell(t, m.Decode[H264], sdr8); !c.OK {
		t.Errorf("H.264 decode: %+v", c)
	}
	if c := cell(t, m.Decode[AV1], sdr8); c.OK || !strings.Contains(c.Reason, "Conversion failed!") {
		t.Errorf("AV1 decode on a GPU without it: %+v", c)
	}
	if c := cell(t, m.Decode[ProRes], pro422); c.OK || c.Reason != "not offered" {
		t.Errorf("ProRes: %+v", c)
	}
	if !m.Encodes(H264) || m.Encodes(HEVC) {
		t.Errorf("encodes H.264 %v, HEVC %v; want only H.264", m.Encodes(H264), m.Encodes(HEVC))
	}
	if c := cell(t, m.Encode[HEVC], hdr10); !strings.Contains(c.Reason, "Error while opening encoder") {
		t.Errorf("HEVC encode's reason: %+v", c)
	}
	for _, fl := range Filters {
		if !m.Filters[fl].OK {
			t.Errorf("filter %s: %+v", fl, m.Filters[fl])
		}
	}
	f.mustRun(t, "-hide_banner -nostdin -v verbose "+open+" -f lavfi -i nullsrc=s=64x64 -frames:v 1 -f null -")
	if len(m.Checks) != 3 || m.Checks[0].Env[0] != "CUDA_DEVICE_ORDER=PCI_BUS_ID" {
		t.Errorf("checks %+v", m.Checks)
	}
	if len(f.tools) != 2 || f.tools[0] != "nvidia-smi" || !strings.Contains(f.tools[1], "libnvidia-encode") {
		t.Errorf("tools ran %q", f.tools)
	}
}

// A probe that meets the session limit is named busy, not a fault of the
// GPU's, so a report read later does not blame the device.
func TestNVENCProbeAtTheSessionLimit(t *testing.T) {
	f := newFake()
	r := f.on("-c:v h264_nvenc")
	r.stderr, r.fail = "[h264_nvenc @ 0x1] OpenEncodeSessionEx failed: out of memory (10): (no details)\nConversion failed!", true
	f.softwareDecodes(0.1)
	devices, _ := probe(t, nvidiaHost([]int{0}, map[string]gpuInfo{"0000:01:00.0": {0, "NVIDIA GeForce GTX 1050"}}), f)
	if c := cell(t, devices[0].Encode[H264], sdr8); c.OK || !strings.HasPrefix(c.Reason, "busy, not a fault: ") || len(c.Runs) != 1 {
		t.Errorf("H.264 encode at the session limit: %+v", c)
	}
}
