package hwaccel

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Runner runs ffmpeg with args, env added to its environment, and returns
// what it wrote; an exit other than zero is an error.
type Runner func(ctx context.Context, env, args []string) (stdout, stderr []byte, err error)

// Exec runs the ffmpeg on PATH, at low priority: probing must not take the
// processor from playback.
func Exec(ctx context.Context, env, args []string) (stdout, stderr []byte, err error) {
	var o, e bytes.Buffer
	cmd := exec.CommandContext(ctx, "nice", append([]string{"-n", "10", "ffmpeg"}, args...)...) //nolint:gosec // arguments are the prober's own
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.Stdout, cmd.Stderr = &o, &e
	err = cmd.Run()
	return o.Bytes(), e.Bytes(), err
}

// Result is one variant of a cell, or one filter row.
type Result struct {
	Variant Variant
	OK      bool
	Seconds float64 // the probe's wall time, its benchmark: lower is faster
	Reason  string  // why not, when not OK
	Runs    []Run   // what the probe ran to find out
}

// Run is one command probing ran and how it ended, kept for a diagnostic
// report.
type Run struct {
	Why      string   // what it shows, for a Check
	Command  []string // the program, then its arguments
	Env      []string // added to the server's environment
	ExitCode int      // -1 when it did not exit on its own
	Err      string
	Stdout   string // its end, for a Check; a probe's output is its Result
	Stderr   string // its end
	Seconds  float64
}

// Matrix is what probing found a device does. Decode and Encode hold one
// Result per variant of each column, in the column's order. Checks are
// the device opened verbosely and its adapter's own Checks.
type Matrix struct {
	Device  Device
	Decode  map[Codec][]Result
	Encode  map[Codec][]Result
	Filters map[Filter]Result
	Checks  []Run
}

// Summary lists what m does, for a log line: each codec's variants that
// decode and encode, and the filters that work.
func (m Matrix) Summary() string {
	cells := func(cols []Column, rs map[Codec][]Result) string {
		var out []string
		for _, col := range cols {
			var vs []string
			for _, r := range rs[col.Codec] {
				if r.OK {
					vs = append(vs, r.Variant.String())
				}
			}
			if vs != nil {
				out = append(out, string(col.Codec)+":"+strings.Join(vs, "/"))
			}
		}
		return strings.Join(out, " ")
	}
	var fs []string
	for _, f := range Filters {
		if m.Filters[f].OK {
			fs = append(fs, string(f))
		}
	}
	return fmt.Sprintf("decode [%s] encode [%s] filters [%s]", cells(DecodeColumns, m.Decode), cells(EncodeColumns, m.Encode), strings.Join(fs, " "))
}

// String names v as 10-bit-420-hdr.
func (v Variant) String() string {
	s := fmt.Sprintf("%d-bit-%s", v.Depth, v.Chroma)
	if v.HDR {
		s += "-hdr"
	}
	if v.Interlaced {
		s += "-interlaced"
	}
	return s
}

// decodes reports whether m decodes v of c.
func (m Matrix) decodes(c Codec, v Variant) (Result, bool) {
	for _, r := range m.Decode[c] {
		if r.Variant == v {
			return r, r.OK
		}
	}
	return Result{}, false
}

// Encodes reports whether m encodes c as the server emits it.
func (m Matrix) Encodes(c Codec) bool {
	_, ok := m.encodes(c)
	return ok
}

// encodes is m's result for c as the server emits it, and whether it worked.
func (m Matrix) encodes(c Codec) (Result, bool) {
	rs := m.Encode[c]
	if len(rs) == 0 {
		return Result{}, false
	}
	return rs[0], rs[0].OK
}

// Prober probes the devices of Host's registered adapters with Run.
type Prober struct {
	Host Host
	Run  Runner
	// Tool runs a Check's program other than ffmpeg, argv[0] naming it;
	// nil for ExecTool.
	Tool func(ctx context.Context, env, argv []string) (stdout, stderr []byte, err error)
	Dir  string           // scratch for the generated samples
	Now  func() time.Time // nil for time.Now
}

// ExecTool runs argv[0] from PATH.
func ExecTool(ctx context.Context, env, argv []string) (stdout, stderr []byte, err error) {
	var o, e bytes.Buffer
	cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) //nolint:gosec // an adapter's own Check
	if env != nil {
		cmd.Env = append(os.Environ(), env...)
	}
	cmd.Stdout, cmd.Stderr = &o, &e
	err = cmd.Run()
	return o.Bytes(), e.Bytes(), err
}

// tailBytes bounds the stdout and stderr a Run keeps.
const tailBytes = 3000

// run runs ffmpeg as p.Run does and appends the run to runs.
func (p Prober) run(ctx context.Context, runs *[]Run, env, args []string) (stdout, stderr []byte, err error) {
	start := p.Now()
	stdout, stderr, err = p.Run(ctx, env, args)
	*runs = append(*runs, record(append([]string{"ffmpeg"}, args...), env, stderr, err, p.Now().Sub(start)))
	return stdout, stderr, err
}

func record(argv, env []string, stderr []byte, err error, took time.Duration) Run {
	r := Run{Command: argv, Env: env, Stderr: tail(stderr), Seconds: took.Seconds()}
	var exit *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		r.ExitCode, r.Err = exit.ExitCode(), err.Error()
	default:
		r.ExitCode, r.Err = -1, err.Error()
	}
	return r
}

// tail is the end of b, from a line's start where one is near.
func tail(b []byte) string {
	if len(b) <= tailBytes {
		return string(b)
	}
	b = b[len(b)-tailBytes:]
	if i := bytes.IndexByte(b, '\n'); i >= 0 && i < 200 {
		b = b[i+1:]
	}
	return "…" + string(b)
}

// sample is a generated clip of one variant of a codec, and its software
// decode.
type sample struct {
	path    string
	hashes  []string // framemd5 of the software decode, for exact codecs
	seconds float64  // the software decode's wall time
	reason  string   // why there is none, when path is empty
	runs    []Run    // making it, then decoding it
}

// sampleFrames is a few dozen frames: enough for every decoder's reorder
// delay to show, short enough to probe in a blink.
const sampleFrames = "30"

// Probe returns the matrix of every device the registered adapters see on
// the host, and the software decode of each sample as a matrix of no
// device, whose Decode the ranking weighs pipelines that decode in software
// by. Only ctx ending is an error.
func (p Prober) Probe(ctx context.Context) (devices []Matrix, software Matrix, err error) {
	if p.Now == nil {
		p.Now = time.Now
	}
	var found []Device
	for _, a := range Adapters() {
		found = append(found, a.Devices(p.Host)...)
	}
	software = Matrix{Decode: map[Codec][]Result{}}
	if len(found) == 0 {
		return nil, software, nil
	}
	encoders, _, _ := p.Run(ctx, nil, []string{"-hide_banner", "-encoders"})
	samples := map[Codec][]sample{}
	for _, col := range DecodeColumns {
		for _, v := range col.Variants {
			s := p.sample(ctx, string(encoders), col.Codec, v)
			samples[col.Codec] = append(samples[col.Codec], s)
			software.Decode[col.Codec] = append(software.Decode[col.Codec], Result{Variant: v, OK: s.path != "", Seconds: s.seconds, Reason: s.reason,
				Runs: s.runs})
		}
	}
	for _, d := range found {
		devices = append(devices, p.device(ctx, d, samples))
	}
	return devices, software, ctx.Err()
}

// Encodes reports whether a device of the registered adapters on the host
// encodes c, running only encoders: quick enough for boot, where the full
// Probe is not. tried is each device it ran an encoder on, up to the first
// that worked, with that encode alone.
func (p Prober) Encodes(ctx context.Context, c Codec) (ok bool, tried []Matrix) {
	if p.Now == nil {
		p.Now = time.Now
	}
	for _, a := range Adapters() {
		for _, d := range a.Devices(p.Host) {
			for _, col := range EncodeColumns {
				if col.Codec != c {
					continue
				}
				r := p.encode(ctx, a, d, c, col.Variants[0])
				tried = append(tried, Matrix{Device: d, Encode: map[Codec][]Result{c: {r}}})
				if r.OK {
					return true, tried
				}
			}
		}
	}
	return false, tried
}

// Baseline encodes what the device encodes are probed on with libx264, as
// software converts H.264, for a diagnostic report to weigh them against.
func (p Prober) Baseline(ctx context.Context) Result {
	if p.Now == nil {
		p.Now = time.Now
	}
	r := Result{Variant: sdr8}
	_, stderr, err := p.run(ctx, &r.Runs, nil, encodeArgs(nil, "format=yuv420p", []string{"-c:v", "libx264", "-preset", "veryfast", "-bf", "0"}, H264))
	r.Seconds = r.Runs[0].Seconds
	if err != nil {
		r.Reason = failure(err, stderr)
	} else {
		r.OK = true
	}
	return r
}

// sampleArgs is the software encoders, in order of preference, that make a
// codec's samples.
var sampleArgs = map[Codec][][]string{
	H264:   {{"-c:v", "libx264", "-preset", "ultrafast"}},
	HEVC:   {{"-c:v", "libx265", "-preset", "ultrafast", "-x265-params", "log-level=error"}},
	AV1:    {{"-c:v", "libsvtav1", "-preset", "12"}, {"-c:v", "libaom-av1", "-cpu-used", "8", "-row-mt", "1"}},
	VP9:    {{"-c:v", "libvpx-vp9", "-deadline", "realtime", "-cpu-used", "8"}},
	MPEG2:  {{"-c:v", "mpeg2video", "-q:v", "4"}},
	ProRes: {{"-c:v", "prores_ks", "-profile:v", "2"}},
}

// swFormat is the planar software pixel format of v.
func swFormat(v Variant) string {
	f := "yuv" + v.Chroma + "p"
	if v.Depth > 8 {
		f += strconv.Itoa(v.Depth) + "le"
	}
	return f
}

// SemiPlanar is the semi-planar software pixel format of v, which a
// device's Download hands its frames over in.
func SemiPlanar(v Variant) string {
	switch {
	case v.Depth > 8 && v.Chroma == "422":
		return "p210le"
	case v.Depth > 8:
		return "p010le"
	}
	return "nv12"
}

// exact reports whether every conforming decoder of c makes the same
// pixels. MPEG-2 and ProRes let an inverse DCT differ by a little, so their
// hardware decodes are held to SSIM instead.
func exact(c Codec) bool { return c != MPEG2 && c != ProRes }

// minDecodeSSIM is how close a decode of a codec that is not exact must
// come to software's.
const minDecodeSSIM = 0.99

func (p Prober) sample(ctx context.Context, encoders string, c Codec, v Variant) sample {
	var enc []string
	for _, a := range sampleArgs[c] {
		if strings.Contains(encoders, " "+a[1]+" ") {
			enc = a
			break
		}
	}
	if enc == nil {
		return sample{reason: "ffmpeg has no software encoder to make a " + string(c) + " sample"}
	}
	path := filepath.Join(p.Dir, sampleName(c, v))
	args := append([]string{"-hide_banner", "-nostdin", "-v", "error", "-y", "-f", "lavfi", "-i", "testsrc2=s=640x360:r=24", "-frames:v", sampleFrames}, enc...)
	args = append(args, "-pix_fmt", swFormat(v))
	if v.Interlaced {
		args = append(args, "-vf", "setfield=tff", "-flags", "+ilme+ildct")
	}
	if v.HDR {
		args = append(args, "-color_primaries", "bt2020", "-color_trc", "smpte2084", "-colorspace", "bt2020nc")
	}
	var runs []Run
	if _, stderr, err := p.run(ctx, &runs, nil, append(args, path)); err != nil {
		return sample{reason: "the " + string(c) + " sample could not be made: " + failure(err, stderr), runs: runs}
	}
	out, stderr, err := p.run(ctx, &runs, nil, []string{"-hide_banner", "-nostdin", "-v", "error", "-i", path, "-vf", "format=" + SemiPlanar(v), "-f", "framemd5", "-"})
	if err != nil {
		return sample{reason: "the " + string(c) + " sample does not decode in software: " + failure(err, stderr), runs: runs}
	}
	return sample{path: path, hashes: hashes(out), seconds: runs[1].Seconds, runs: runs}
}

func sampleName(c Codec, v Variant) string {
	n := fmt.Sprintf("%s-%d-%s", c, v.Depth, v.Chroma)
	if v.HDR {
		n += "-hdr"
	}
	if v.Interlaced {
		n += "-i"
	}
	return n + ".mkv"
}

// hashes is each frame's hash in a framemd5 listing.
func hashes(framemd5 []byte) []string {
	var out []string
	for l := range strings.Lines(string(framemd5)) {
		if l = strings.TrimSpace(l); l == "" || strings.HasPrefix(l, "#") {
			continue
		}
		f := strings.Split(l, ",")
		out = append(out, strings.TrimSpace(f[len(f)-1]))
	}
	return out
}

func (p Prober) device(ctx context.Context, d Device, samples map[Codec][]sample) Matrix {
	a := lookup(d.Adapter)
	m := Matrix{Device: d, Decode: map[Codec][]Result{}, Encode: map[Codec][]Result{}, Filters: map[Filter]Result{}}
	for _, col := range DecodeColumns {
		for i, v := range col.Variants {
			m.Decode[col.Codec] = append(m.Decode[col.Codec], p.decode(ctx, a, d, col.Codec, v, samples[col.Codec][i]))
		}
	}
	for _, col := range EncodeColumns {
		for _, v := range col.Variants {
			m.Encode[col.Codec] = append(m.Encode[col.Codec], p.encode(ctx, a, d, col.Codec, v))
		}
	}
	m.Filters[Scale] = p.filter(ctx, a, d, m, samples, H264, sdr8, Frames{Width: 320, Height: 180, Depth: 8, Out: 8}, "scale=w=320:h=180", minScaleSSIM)
	m.Filters[ScaleTo8Bit] = p.filter(ctx, a, d, m, samples, HEVC, sdr10, Frames{Width: 320, Height: 180, Depth: 10, Out: 8}, "scale=w=320:h=180", minScaleSSIM)
	m.Filters[ToneMap] = p.filter(ctx, a, d, m, samples, HEVC, hdr10, Frames{Width: 640, Height: 360, Depth: 10, Out: 8, ToneMap: true},
		"scale=w=640:h=360:out_transfer=bt709:out_primaries=bt709:out_color_matrix=bt709:intent=perceptual", minToneMapSSIM)
	m.Filters[Deinterlace] = p.filter(ctx, a, d, m, samples, H264, interlaced, Frames{Width: 640, Height: 360, Depth: 8, Out: 8, Deinterlace: true}, "bwdif", minDeinterlaceSSIM)
	m.Filters[Upload] = anyOK(m.Encode, "no encode took uploaded frames")
	m.Filters[Download] = anyOK(m.Decode, "no decode was downloaded")
	m.Checks = p.checks(ctx, a, d)
	return m
}

// Check is a command whose output explains a device's failures, such as
// a vendor's tool; Command names the program first, ffmpeg run as probing
// runs it.
type Check struct {
	Why     string
	Command []string
	Env     []string
}

// Inspector is an Adapter with Checks of its own, beyond ffmpeg opening
// the device verbosely, which every device with an Init gets.
type Inspector interface {
	Checks(d Device) []Check
}

// checks runs d's Checks, each to its end; one that fails says why in its
// Run.
func (p Prober) checks(ctx context.Context, a Adapter, d Device) []Run {
	var cs []Check
	if in := a.Init(d); in != nil {
		cs = append(cs, Check{Why: "ffmpeg opens the device, verbosely", Env: a.Env(d),
			Command: append(append([]string{"ffmpeg", "-hide_banner", "-nostdin", "-v", "verbose"}, in...),
				"-f", "lavfi", "-i", "nullsrc=s=64x64", "-frames:v", "1", "-f", "null", "-")})
	}
	if i, ok := a.(Inspector); ok {
		cs = append(cs, i.Checks(d)...)
	}
	tool := p.Tool
	if tool == nil {
		tool = ExecTool
	}
	var out []Run
	for _, c := range cs {
		start := p.Now()
		var stdout, stderr []byte
		var err error
		if c.Command[0] == "ffmpeg" {
			stdout, stderr, err = p.Run(ctx, c.Env, c.Command[1:])
		} else {
			stdout, stderr, err = tool(ctx, c.Env, c.Command)
		}
		r := record(c.Command, c.Env, stderr, err, p.Now().Sub(start))
		r.Why, r.Stdout = c.Why, tail(stdout)
		out = append(out, r)
	}
	return out
}

// How close a device's filter must come to software's. Tone mapping and
// deinterlacing differ by algorithm, not only by rounding.
//
// shortcut: these floors are set from VideoToolbox alone; tune each with
// the first real device of every other mechanism.
const (
	minScaleSSIM       = 0.95
	minToneMapSSIM     = 0.80
	minDeinterlaceSSIM = 0.90
)

func anyOK(cells map[Codec][]Result, reason string) Result {
	for _, rs := range cells {
		for _, r := range rs {
			if r.OK {
				return Result{OK: true}
			}
		}
	}
	return Result{Reason: reason}
}

func (p Prober) decode(ctx context.Context, a Adapter, d Device, c Codec, v Variant, s sample) Result {
	r := Result{Variant: v}
	dec := a.Decode(d, c)
	switch {
	case dec == nil:
		r.Reason = "not offered"
		return r
	case s.path == "":
		r.Reason = s.reason
		return r
	}
	in := append(append(slices.Clone(a.Init(d)), dec...), "-i", s.path)
	start := p.Now()
	if exact(c) {
		out, stderr, err := p.run(ctx, &r.Runs, a.Env(d), append([]string{"-hide_banner", "-nostdin", "-v", "error"}, append(in, "-vf", a.Download(d, v, v.Depth), "-f", "framemd5", "-")...))
		r.Seconds = p.Now().Sub(start).Seconds()
		switch got := hashes(out); {
		case err != nil:
			r.Reason = busy(a, d, stderr) + failure(err, stderr)
		case len(got) == 0 || !slices.Equal(got, s.hashes):
			r.Reason = fmt.Sprintf("%d frames decoded, %d of software's; not bit for bit", len(got), len(s.hashes))
		default:
			r.OK = true
		}
		return r
	}
	ssim, err := p.ssim(ctx, &r.Runs, a.Env(d), append(in, "-i", s.path), a.Download(d, v, v.Depth), "null", v)
	r.Seconds = p.Now().Sub(start).Seconds()
	r.OK, r.Reason = judge(ssim, err, minDecodeSSIM)
	return r
}

// probeBitrate is the rate the encode probes run at, as a conversion runs
// at its rung's: enough for 720p.
const probeBitrate = 4_000_000

func (p Prober) encode(ctx context.Context, a Adapter, d Device, c Codec, v Variant) Result {
	r := Result{Variant: v}
	enc := a.Encode(d, c)
	if enc == nil {
		r.Reason = "not offered"
		return r
	}
	pix, up := a.Upload(d, v.Depth)
	vf := "format=" + pix
	if up != "" {
		vf += "," + up
	}
	_, stderr, err := p.run(ctx, &r.Runs, a.Env(d), encodeArgs(a.Init(d), vf, enc, c))
	r.Seconds = r.Runs[0].Seconds
	if err != nil {
		r.Reason = busy(a, d, stderr) + failure(err, stderr)
	} else {
		r.OK = true
	}
	return r
}

// encodeArgs encodes 48 frames of 720p through vf with enc, as the server
// encodes c.
func encodeArgs(init []string, vf string, enc []string, c Codec) []string {
	args := append([]string{"-hide_banner", "-nostdin", "-v", "error"}, init...)
	args = append(append(append(args, "-f", "lavfi", "-i", "testsrc2=s=1280x720:r=24", "-frames:v", "48", "-vf", vf), enc...), Profile(c)...)
	return append(append(args, Rate(probeBitrate, 1)...), "-f", "null", "-")
}

// busy marks the reason of a probe that failed only because d was busy,
// which a report must not read as a fault of d's.
func busy(a Adapter, d Device, stderr []byte) string {
	if a.Busy(d, string(stderr)) {
		return "busy, not a fault: "
	}
	return ""
}

// filter compares d's chain for f on the sample of v of c, decoded on d,
// with the software chain sw on the same sample, at f.Out bits.
func (p Prober) filter(ctx context.Context, a Adapter, d Device, m Matrix, samples map[Codec][]sample, c Codec, v Variant, f Frames, sw string, floor float64) Result {
	chain, ok := a.Filter(d, f)
	if !ok {
		return Result{Reason: "not offered"}
	}
	if _, ok := m.decodes(c, v); !ok {
		return Result{Reason: "the device does not decode the " + string(c) + " sample that feeds it"}
	}
	path := ""
	for i, cv := range columnOf(c).Variants {
		if cv == v {
			path = samples[c][i].path
		}
	}
	in := append(append(slices.Clone(a.Init(d)), a.Decode(d, c)...), "-i", path, "-i", path)
	var r Result
	ssim, err := p.ssim(ctx, &r.Runs, a.Env(d), in, chain+","+a.Download(d, v, f.Out), sw, Variant{Depth: f.Out, Chroma: v.Chroma})
	r.Seconds = r.Runs[0].Seconds
	r.OK, r.Reason = judge(ssim, err, floor)
	return r
}

func columnOf(c Codec) Column {
	for _, col := range DecodeColumns {
		if col.Codec == c {
			return col
		}
	}
	return Column{}
}

var ssimAll = regexp.MustCompile(`All:([0-9.]+)`)

// ssim runs inputs, the first through hw and the second through sw, and
// measures the first against the second in v's software format.
func (p Prober) ssim(ctx context.Context, runs *[]Run, env, inputs []string, hw, sw string, v Variant) (float64, error) {
	cmp := "format=" + swFormat(v)
	graph := fmt.Sprintf("[0:v]%s,%s[a];[1:v]%s,%s[b];[a][b]ssim", hw, cmp, sw, cmp)
	args := append(append([]string{"-hide_banner", "-nostdin", "-nostats"}, inputs...), "-filter_complex", graph, "-f", "null", "-")
	_, stderr, err := p.run(ctx, runs, env, args)
	if err != nil {
		return 0, errors.New(failure(err, stderr))
	}
	all := ssimAll.FindAllSubmatch(stderr, -1)
	if len(all) == 0 {
		return 0, errors.New("ffmpeg reported no SSIM")
	}
	return strconv.ParseFloat(string(all[len(all)-1][1]), 64)
}

func judge(ssim float64, err error, floor float64) (bool, string) {
	switch {
	case err != nil:
		return false, err.Error()
	case ssim < floor:
		return false, fmt.Sprintf("SSIM %.4f against software, under %.2f", ssim, floor)
	}
	return true, ""
}

// failure is err with the last line ffmpeg wrote, which says why.
func failure(err error, stderr []byte) string {
	lines := strings.Split(strings.TrimSpace(string(stderr)), "\n")
	if last := strings.TrimSpace(lines[len(lines)-1]); last != "" {
		return err.Error() + ": " + last
	}
	return err.Error()
}
