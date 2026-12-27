package hwaccel

import (
	"fmt"
	"strings"
)

func init() { Register(vaapi{}) }

// vaVendor is a GPU vendor VAAPI drives, and the VA driver that opens its
// render nodes.
type vaVendor struct{ name, label, driver string }

// vaVendors are the vendors whose render nodes VAAPI drives, by PCI vendor
// id. Intel's nodes are Quick Sync's.
var vaVendors = map[string]vaVendor{
	VendorAMD: {name: "amd", label: "AMD", driver: "radeonsi"},
}

// vaapi is Linux's Video Acceleration API, through Mesa on AMD GPUs. Each
// render node is a device, opened as va for decoding, filters and
// encoding alike.
type vaapi struct{}

func (vaapi) Name() string { return "vaapi" }

func (vaapi) Devices(h Host) []Device {
	var out []Device
	for _, n := range RenderNodes(h) {
		v, ok := vaVendors[n.Vendor]
		if !ok {
			continue
		}
		node := strings.TrimPrefix(n.Path, "/dev/dri/")
		out = append(out, Device{Adapter: "vaapi", ID: "vaapi:" + node, Name: v.label + " " + node, Vendor: v.name, Node: n.Path})
	}
	return out
}

// Init names the VA driver, so a LIBVA_DRIVER_NAME set for another GPU of
// the host cannot open this one with the wrong one.
func (vaapi) Init(d Device) []string {
	dev := "vaapi=va:" + d.Node
	if drv := vaDriver(d); drv != "" {
		dev += ",driver=" + drv
	}
	return []string{"-init_hw_device", dev, "-filter_hw_device", "va"}
}

// vaDriver is the VA driver of d's vendor.
func vaDriver(d Device) string {
	for _, v := range vaVendors {
		if v.name == d.Vendor {
			return v.driver
		}
	}
	return ""
}

// Checks are what the VA driver Init names offers on the node.
func (vaapi) Checks(d Device) []Check { return []Check{VAInfo(d.Node, vaDriver(d))} }

// Decode keeps the frames on the device, so a codec or profile the device
// lacks, which ffmpeg decodes in software instead, fails at the first
// filter.
func (vaapi) Decode(_ Device, c Codec) []string {
	switch c {
	case H264, HEVC, AV1, VP9, MPEG2:
		return []string{"-hwaccel", "vaapi", "-hwaccel_device", "va", "-hwaccel_output_format", "vaapi"}
	}
	return nil
}

func (vaapi) Download(_ Device, v Variant, depth int) string {
	return "hwdownload,format=" + SemiPlanar(Variant{Depth: depth, Chroma: v.Chroma})
}

// Upload hands the encoders the only formats they take, each at its
// profile's depth.
func (vaapi) Upload(_ Device, depth int) (string, string) { return vaSurface(depth), "hwupload" }

// Filter deinterlaces and scales on the device's video processor, which
// converts to the depth the encoder takes. Tone mapping is not offered:
// Mesa has none in VAAPI, and libplacebo, the Vulkan path Jellyfin takes
// on AMD, takes Vulkan frames only when the filter device
// (-filter_hw_device) is Vulkan, which Init would have to open, failing
// every run on a host without Vulkan; it ignores a Vulkan device derived
// in the chain.
func (vaapi) Filter(_ Device, f Frames) (string, bool) {
	if f.ToneMap {
		return "", false
	}
	vf := fmt.Sprintf("scale_vaapi=w=%d:h=%d:format=%s", f.Width, f.Height, vaSurface(f.Out))
	if f.Deinterlace {
		vf = "deinterlace_vaapi=rate=frame," + vf
	}
	return vf, true
}

// Encode runs VBR, as Jellyfin does on AMD: ffmpeg picks CBR when the
// maximum rate is the bitrate, and Mesa pads CBR with filler to the full
// rate. No B-frames, as in software: they shift a run off the others'
// timeline. A/53 captions, which broadcasts carry, can overflow the
// encoder's SEI ("Access unit too large"), so none are written. Mesa's
// HEVC encoder writes parameter sets in band that differ from the
// extradata ffmpeg builds, and an hvc1 stream described by the latter
// fails to decode, so HEVC's extradata is taken from its first packet
// instead.
func (vaapi) Encode(_ Device, c Codec) []string {
	common := []string{"-rc_mode", "VBR", "-bf", "0", "-sei", "-a53_cc"}
	switch c {
	case H264:
		return append([]string{"-c:v", "h264_vaapi"}, common...)
	case HEVC:
		return append(append([]string{"-c:v", "hevc_vaapi"}, common...), "-flags:v", "-global_header", "-bsf:v", "extract_extradata=remove=0")
	}
	return nil
}

// vaSurface is the software format of the device's frames at depth bits.
func vaSurface(depth int) string {
	if depth > 8 {
		return "p010le"
	}
	return "nv12"
}

func (vaapi) Env(Device) []string { return nil }

func (vaapi) Busy(Device, string) bool { return false }
