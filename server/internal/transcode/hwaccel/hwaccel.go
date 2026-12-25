// Package hwaccel finds the hardware this host converts video on and ranks
// the ways to use it. An Adapter speaks for one mechanism, such as
// VideoToolbox; probing asks each registered adapter for the devices this
// host plausibly has, runs ffmpeg on a few dozen generated frames through
// each, and records what works as a Matrix. Software is the last pipeline
// of every job and needs no adapter.
package hwaccel

import (
	"io/fs"
	"maps"
	"slices"
	"sync"
)

// Codec is a column of the matrix, named as ffmpeg names the codec.
type Codec string

// The codecs probed.
const (
	H264   Codec = "h264"
	HEVC   Codec = "hevc"
	AV1    Codec = "av1"
	VP9    Codec = "vp9"
	MPEG2  Codec = "mpeg2video"
	ProRes Codec = "prores"
)

// Variant is one kind of picture within a codec's cell.
type Variant struct {
	Depth      int    // bits per sample
	Chroma     string // subsampling: 420 or 422
	HDR        bool   // PQ transfer on BT.2020 primaries
	Interlaced bool
}

// Column is a codec and the variants its cell holds.
type Column struct {
	Codec    Codec
	Variants []Variant
}

var (
	sdr8       = Variant{Depth: 8, Chroma: "420"}
	interlaced = Variant{Depth: 8, Chroma: "420", Interlaced: true}
	sdr10      = Variant{Depth: 10, Chroma: "420"}
	hdr10      = Variant{Depth: 10, Chroma: "420", HDR: true}
	pro422     = Variant{Depth: 10, Chroma: "422"}
)

// DecodeColumns are the codecs a device may decode. VC-1 always decodes in
// software. ProRes is here for VideoToolbox, which decoded it before
// probing did.
var DecodeColumns = []Column{
	{H264, []Variant{sdr8, interlaced}},
	{HEVC, []Variant{sdr8, sdr10, hdr10}},
	{AV1, []Variant{sdr8, sdr10, hdr10}},
	{VP9, []Variant{sdr8, sdr10, hdr10}},
	{MPEG2, []Variant{sdr8, interlaced}},
	{ProRes, []Variant{pro422}},
}

// EncodeColumns are the codecs a device may encode, each as the server
// emits it: H.264 in 8-bit SDR, HEVC as HDR10.
var EncodeColumns = []Column{
	{H264, []Variant{sdr8}},
	{HEVC, []Variant{hdr10}},
}

// Filter names a filter row of a device.
type Filter string

// The filters probed.
const (
	Scale       Filter = "scale"
	ToneMap     Filter = "tone_map"
	Deinterlace Filter = "deinterlace"
	Upload      Filter = "upload"
	Download    Filter = "download"
)

// Filters lists every filter row in order.
var Filters = []Filter{Scale, ToneMap, Deinterlace, Upload, Download}

// Device is one piece of hardware an adapter drives.
type Device struct {
	Adapter string // the Adapter's Name
	ID      string // unique among every adapter's devices, as vaapi:renderD128
	Name    string // for people
	Vendor  string // apple, intel, amd or nvidia
	Node    string // device node, as /dev/dri/renderD128; empty when the mechanism finds its own
}

// Frames is what a device's filter chain makes of its frames.
type Frames struct {
	Width, Height int
	Depth         int  // of the frames in, which the chain keeps
	ToneMap       bool // HDR to BT.709 SDR
	Deinterlace   bool
}

// Adapter is one hardware mechanism, as ffmpeg drives it. Every chain an
// adapter returns that takes frames on the device must begin with a filter
// that takes only frames on the device, so a decode that ffmpeg quietly
// left in software fails instead of converting slowly.
type Adapter interface {
	// Name names the mechanism, as videotoolbox.
	Name() string
	// Devices lists the devices on h this adapter may drive, from the
	// operating system and device nodes alone; no ffmpeg runs.
	Devices(h Host) []Device
	// Init is the options before the first input that open d for every use
	// below; nil when ffmpeg opens it on its own.
	Init(d Device) []string
	// Decode is the input options that decode c on d and keep its frames
	// there; nil when the adapter does not decode c.
	Decode(d Device, c Codec) []string
	// Download is the chain that moves d's frames of v to software frames
	// in SemiPlanar(v).
	Download(d Device, v Variant) string
	// Upload is the software pixel format d's encoders take at depth bits,
	// and the chain that moves such frames onto d; the chain is empty when
	// the encoders take software frames.
	Upload(d Device, depth int) (pixFmt, chain string)
	// Filter is the chain that takes d's frames to f; ok is false when d
	// cannot.
	Filter(d Device, f Frames) (chain string, ok bool)
	// Encode is -c:v and the options encoding c on d, before Profile(c).
	Encode(d Device, c Codec) []string
}

// Host is what adapters read of this machine.
type Host struct {
	OS string // as runtime.GOOS
	FS fs.FS  // the root filesystem, paths without the leading slash
}

var (
	regMu    sync.Mutex
	adapters = map[string]Adapter{}
)

// Register adds a, from its file's init. A second adapter of a's name
// panics.
func Register(a Adapter) {
	regMu.Lock()
	defer regMu.Unlock()
	if _, dup := adapters[a.Name()]; dup {
		panic("hwaccel: adapter " + a.Name() + " registered twice")
	}
	adapters[a.Name()] = a
}

// Adapters lists the registered adapters by name.
func Adapters() []Adapter {
	regMu.Lock()
	defer regMu.Unlock()
	var out []Adapter
	for _, n := range slices.Sorted(maps.Keys(adapters)) {
		out = append(out, adapters[n])
	}
	return out
}

// lookup is the registered adapter named n, nil for none.
func lookup(n string) Adapter {
	regMu.Lock()
	defer regMu.Unlock()
	return adapters[n]
}

// Profile is the options every encoder of c takes, hardware or software,
// after its own: H.264's High profile, HEVC's Main 10 with HDR10 colors
// and the tag Apple players need.
func Profile(c Codec) []string {
	if c == HEVC {
		return []string{"-profile:v", "main10", "-tag:v", "hvc1",
			"-color_primaries", "bt2020", "-color_trc", "smpte2084", "-colorspace", "bt2020nc"}
	}
	return []string{"-profile:v", "high"}
}
