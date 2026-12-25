package hwaccel

import "fmt"

func init() { Register(videoToolbox{}) }

// videoToolbox is Apple's media engine, on every Mac. ffmpeg opens it on
// its own, and its encoders take software frames as they are.
type videoToolbox struct{}

func (videoToolbox) Name() string { return "videotoolbox" }

func (videoToolbox) Devices(h Host) []Device {
	if h.OS != "darwin" {
		return nil
	}
	return []Device{{Adapter: "videotoolbox", ID: "videotoolbox", Name: "VideoToolbox", Vendor: "apple"}}
}

func (videoToolbox) Init(Device) []string { return nil }

func (videoToolbox) Decode(_ Device, c Codec) []string {
	if c == MPEG2 || c == H264 || c == HEVC || c == AV1 || c == VP9 || c == ProRes {
		return []string{"-hwaccel", "videotoolbox", "-hwaccel_output_format", "videotoolbox_vld"}
	}
	return nil
}

// Download names the frames' own format, the only one VideoToolbox hands
// over.
func (videoToolbox) Download(_ Device, v Variant) string { return "hwdownload,format=" + SemiPlanar(v) }

func (videoToolbox) Upload(_ Device, depth int) (string, string) {
	if depth > 8 {
		return "p010le", ""
	}
	return "yuv420p", ""
}

// Filter scales with scale_vt, which tone-maps as it converts colors and
// keeps the frames' depth.
func (videoToolbox) Filter(_ Device, f Frames) (string, bool) {
	vf := fmt.Sprintf("scale_vt=w=%d:h=%d", f.Width, f.Height)
	if f.ToneMap {
		vf += ":color_matrix=bt709:color_primaries=bt709:color_transfer=bt709"
	}
	if f.Deinterlace {
		vf = "yadif_videotoolbox," + vf
	}
	return vf, true
}

func (videoToolbox) Encode(_ Device, c Codec) []string {
	switch c {
	case H264:
		return []string{"-c:v", "h264_videotoolbox"}
	case HEVC:
		return []string{"-c:v", "hevc_videotoolbox"}
	}
	return nil
}
