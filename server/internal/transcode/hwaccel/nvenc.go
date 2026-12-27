package hwaccel

import (
	"fmt"
	"io/fs"
	"slices"
	"strconv"
	"strings"
)

func init() { Register(nvenc{}) }

// nvenc is NVIDIA's NVDEC and NVENC, which ffmpeg reaches through CUDA,
// and CUDA through the proprietary driver alone. nouveau gives NVIDIA
// GPUs render nodes too, with no CUDA behind them, so devices come from
// the proprietary driver's own nodes and not from RenderNodes.
type nvenc struct{}

func (nvenc) Name() string { return "nvenc" }

// Devices lists a device for each GPU node, /dev/nvidiaN, in the order of
// the driver's /proc/driver/nvidia/gpus, which is PCI bus order, then any
// GPU the driver does not list there by its node's number. A device's
// position in that order is its CUDA ordinal, in its ID, as Env has CUDA
// order GPUs by PCI bus too.
func (nvenc) Devices(h Host) []Device {
	if h.OS != "linux" {
		return nil
	}
	if _, err := fs.Stat(h.FS, "dev/nvidiactl"); err != nil {
		return nil
	}
	ents, _ := fs.ReadDir(h.FS, "dev")
	var minors []int
	for _, e := range ents {
		if n, ok := strings.CutPrefix(e.Name(), "nvidia"); ok && n != "" && strings.Trim(n, "0123456789") == "" {
			m, _ := strconv.Atoi(n)
			minors = append(minors, m)
		}
	}
	slices.Sort(minors)
	type gpu struct {
		minor int
		model string
	}
	var gpus []gpu
	buses, _ := fs.ReadDir(h.FS, "proc/driver/nvidia/gpus")
	for _, b := range buses {
		info, _ := fs.ReadFile(h.FS, "proc/driver/nvidia/gpus/"+b.Name()+"/information")
		model, minor := gpuInformation(info)
		if i := slices.Index(minors, minor); i >= 0 {
			gpus = append(gpus, gpu{minor, model})
			minors = slices.Delete(minors, i, i+1)
		}
	}
	for _, m := range minors {
		gpus = append(gpus, gpu{m, ""})
	}
	var out []Device
	for i, g := range gpus {
		node := "nvidia" + strconv.Itoa(g.minor)
		if g.model == "" {
			g.model = "NVIDIA GPU " + node
		}
		out = append(out, Device{Adapter: "nvenc", ID: "nvenc:" + strconv.Itoa(i), Name: g.model, Vendor: "nvidia", Node: "/dev/" + node})
	}
	return out
}

// gpuInformation is the model and device minor a /proc/driver/nvidia
// information file gives, minor -1 when it gives none.
func gpuInformation(info []byte) (model string, minor int) {
	minor = -1
	for l := range strings.Lines(string(info)) {
		k, v, ok := strings.Cut(l, ":")
		if !ok {
			continue
		}
		switch v = strings.TrimSpace(v); strings.TrimSpace(k) {
		case "Model":
			model = v
		case "Device Minor":
			if m, err := strconv.Atoi(v); err == nil {
				minor = m
			}
		}
	}
	return model, minor
}

// Init opens d by its CUDA ordinal as cu, which decoding, hwupload and
// the CUDA filters all use.
func (nvenc) Init(d Device) []string {
	return []string{"-init_hw_device", "cuda=cu:" + strings.TrimPrefix(d.ID, "nvenc:"), "-filter_hw_device", "cu"}
}

// Decode keeps NVDEC's frames in CUDA memory. NVDEC decodes one frame at
// a time, and decoder threads only hold more of its surfaces, of which it
// has 32. AV1's default decoder, libdav1d, takes no hwaccel; the native
// one does.
func (nvenc) Decode(_ Device, c Codec) []string {
	if c != H264 && c != HEVC && c != AV1 && c != VP9 && c != MPEG2 {
		return nil
	}
	in := []string{"-hwaccel", "cuda", "-hwaccel_device", "cu", "-hwaccel_output_format", "cuda", "-threads", "1"}
	if c == AV1 {
		in = append(in, "-c:v", "av1")
	}
	return in
}

func (nvenc) Download(_ Device, v Variant, depth int) string {
	return "hwdownload,format=" + SemiPlanar(Variant{Depth: depth, Chroma: v.Chroma})
}

// Upload uploads onto cu, so the encoder runs on d and not on CUDA's
// first GPU, as it does with software frames.
func (nvenc) Upload(_ Device, depth int) (string, string) {
	if depth > 8 {
		return "p010le", "hwupload"
	}
	return "nv12", "hwupload"
}

// Filter deinterlaces at field rate, as the software bwdif the probe holds
// it to does; tonemap_cuda is jellyfin-ffmpeg's, with Jellyfin's
// defaults. NVENC's encoders take frames at their own depth alone, so the
// chain hands them on at f.Out: tonemap_cuda converts as it maps, and
// takes only 10-bit frames in, and scale_cuda converts otherwise.
func (nvenc) Filter(_ Device, f Frames) (string, bool) {
	var vf []string
	if f.Deinterlace {
		vf = append(vf, "bwdif_cuda=mode=send_field")
	}
	out := SemiPlanar(Variant{Depth: f.Out, Chroma: "420"})
	scale := fmt.Sprintf("scale_cuda=w=%d:h=%d", f.Width, f.Height)
	switch {
	case f.ToneMap:
		vf = append(vf, scale, "tonemap_cuda=tonemap=bt2390:transfer=bt709:matrix=bt709:primaries=bt709:peak=100:desat=0:format="+out)
	case f.Depth != f.Out:
		vf = append(vf, scale+":format="+out)
	default:
		vf = append(vf, scale)
	}
	return strings.Join(vf, ","), true
}

// Encode matches the software encoders: presets p2 and p3 are libx264's
// veryfast and libx265's fast, and no B-frames. NVENC makes a forced
// keyframe an IDR frame, which the segmenter cuts at, only when told to.
// Spatial AQ is HEVC's alone: first-generation Maxwell has none for H.264.
func (nvenc) Encode(_ Device, c Codec) []string {
	switch c {
	case H264:
		return []string{"-c:v", "h264_nvenc", "-preset", "p2", "-tune", "hq", "-rc", "vbr", "-bf", "0", "-forced-idr", "1"}
	case HEVC:
		return []string{"-c:v", "hevc_nvenc", "-preset", "p3", "-tune", "hq", "-rc", "vbr", "-bf", "0", "-forced-idr", "1",
			"-spatial-aq", "1", "-aq-strength", "15"}
	}
	return nil
}

// Env has CUDA number GPUs in PCI bus order, as Devices does, and not
// fastest first, which can swap two unlike GPUs' ordinals.
func (nvenc) Env(Device) []string { return []string{"CUDA_DEVICE_ORDER=PCI_BUS_ID"} }

// Busy is a consumer GPU's limit of simultaneous NVENC sessions, at which
// the driver refuses a new session as out of memory and ffmpeg's nvenc.c
// says so as it fails to open the encoder.
func (nvenc) Busy(_ Device, stderr string) bool {
	return strings.Contains(stderr, "OpenEncodeSessionEx failed: out of memory (10)")
}

// Checks are the driver's own word on its GPUs, and whether the libraries
// CUDA, NVDEC and NVENC load are there: a container the NVIDIA toolkit
// started without the video capability has CUDA's alone.
func (nvenc) Checks(Device) []Check {
	return []Check{
		{Why: "the driver and CUDA versions, each GPU, and the processes using them", Command: []string{"nvidia-smi"}},
		{Why: "the driver libraries CUDA, NVDEC and NVENC load, and the NVIDIA container toolkit's variables", Command: []string{"sh", "-c",
			"ldconfig -p | grep -E 'libcuda[.]so|libnvcuvid[.]so|libnvidia-encode[.]so' || echo 'no CUDA, NVDEC or NVENC library in the linker cache'; " +
				"env | grep '^NVIDIA_' || echo 'no NVIDIA_ variables'"}},
	}
}
