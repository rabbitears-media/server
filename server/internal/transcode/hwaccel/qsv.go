package hwaccel

import (
	"fmt"
	"strings"
)

func init() { Register(quickSync{}) }

// quickSync is Intel's media engine on Linux, as oneVPL drives it through a
// QSV device derived from the render node's VA-API device on Intel's iHD
// driver.
type quickSync struct{}

func (quickSync) Name() string { return "qsv" }

// Devices is every render node of an Intel GPU.
func (quickSync) Devices(h Host) []Device {
	var out []Device
	for _, n := range RenderNodes(h) {
		if n.Vendor != VendorIntel {
			continue
		}
		node := strings.TrimPrefix(n.Path, "/dev/dri/")
		out = append(out, Device{Adapter: "qsv", ID: "qsv:" + node, Name: "Intel Quick Sync " + node, Vendor: "intel", Node: n.Path})
	}
	return out
}

func (quickSync) Init(d Device) []string {
	return []string{"-init_hw_device", "vaapi=va:" + d.Node + ",driver=iHD", "-init_hw_device", "qsv=qs@va", "-filter_hw_device", "qs"}
}

// qsvDecoders are the QSV decoders by codec. They decode only on the
// device, so a decode cannot quietly fall back to software.
var qsvDecoders = map[Codec]string{
	H264:  "h264_qsv",
	HEVC:  "hevc_qsv",
	AV1:   "av1_qsv",
	VP9:   "vp9_qsv",
	MPEG2: "mpeg2_qsv",
}

func (quickSync) Decode(_ Device, c Codec) []string {
	dec, ok := qsvDecoders[c]
	if !ok {
		return nil
	}
	return []string{"-hwaccel", "qsv", "-hwaccel_output_format", "qsv", "-c:v", dec}
}

// Download names the frames' own format, the only one hwdownload hands
// over: Filter hands them on at depth bits, as a decode does at its own.
func (quickSync) Download(_ Device, v Variant, depth int) string {
	return "hwdownload,format=" + SemiPlanar(Variant{Depth: depth, Chroma: v.Chroma})
}

// Upload is empty: the encoders take software frames and copy them to the
// device themselves.
func (quickSync) Upload(_ Device, depth int) (string, string) {
	if depth > 8 {
		return "p010le", ""
	}
	return "nv12", ""
}

// Filter scales with scale_qsv, after deinterlace_qsv when deinterlacing;
// both take only device frames. scale_qsv hands the frames on at f.Out
// bits, as h264_qsv takes no 10-bit frames, except before a tone map,
// which reads the source's 10 bits. Tone mapping maps the scaled frames to
// VA-API for tonemap_vaapi, which works from Kaby Lake on where vpp_qsv's
// needs oneVPL, and back; it leaves 8-bit SDR in nv12.
func (quickSync) Filter(_ Device, f Frames) (string, bool) {
	depth := f.Out
	if f.ToneMap {
		depth = f.Depth
	}
	format := "nv12"
	if depth > 8 {
		format = "p010"
	}
	vf := fmt.Sprintf("scale_qsv=w=%d:h=%d:format=%s", f.Width, f.Height, format)
	if f.Deinterlace {
		vf = "deinterlace_qsv=mode=advanced," + vf
	}
	if f.ToneMap {
		vf += ",hwmap=derive_device=vaapi,format=vaapi,tonemap_vaapi=format=nv12:p=bt709:t=bt709:m=bt709:extra_hw_frames=32,hwmap=derive_device=qsv,format=qsv"
	}
	return vf, true
}

// Encode makes no B-frames, as the software encoders, and makes every
// forced keyframe an IDR frame, which alone a segment may start on;
// low-power mode is left to the driver, since some generations encode only
// in it and others only without.
func (quickSync) Encode(_ Device, c Codec) []string {
	rc := []string{"-preset", "veryfast", "-mbbrc", "1", "-bf", "0", "-forced_idr", "1"}
	switch c {
	case H264:
		return append([]string{"-c:v", "h264_qsv"}, rc...)
	case HEVC:
		return append([]string{"-c:v", "hevc_qsv"}, rc...)
	}
	return nil
}

func (quickSync) Env(Device) []string { return nil }

// Busy is false: Intel's media engines have no session limit that ffmpeg
// reports apart from other failures.
func (quickSync) Busy(Device, string) bool { return false }

// Checks are what Intel's iHD driver offers on the node, and whether i915
// loads the GuC and HuC firmware, which low-power encoding's rate control
// needs on some generations; xe loads both on its own.
func (quickSync) Checks(d Device) []Check {
	return []Check{VAInfo(d.Node, "iHD"), {Why: "i915's enable_guc, -1 taking the GPU's default: bit 1 loads HuC, bit 0 submits through GuC",
		Command: []string{"cat", "/sys/module/i915/parameters/enable_guc"}}}
}
