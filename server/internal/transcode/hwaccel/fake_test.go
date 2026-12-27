package hwaccel

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

// fakeFFmpeg stands in for ffmpeg: each run answers from the first rule
// whose parts all appear in its argv, or succeeds silently, and moves the
// fake clock on by the rule's seconds. It records every argv, and the
// environment each ran with.
type fakeFFmpeg struct {
	mu    sync.Mutex
	calls []string
	tools []string          // argv of each Check's program other than ffmpeg
	envs  map[string]string // by argv
	rules []fakeRule
	clock time.Time
}

type fakeRule struct {
	parts          []string
	stdout, stderr string
	fail           bool
	seconds        float64
}

// on answers runs whose argv holds every part.
func (f *fakeFFmpeg) on(parts ...string) *fakeRule {
	f.rules = append(f.rules, fakeRule{parts: parts})
	return &f.rules[len(f.rules)-1]
}

func (f *fakeFFmpeg) run(_ context.Context, env, args []string) ([]byte, []byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	argv := strings.Join(args, " ")
	f.calls = append(f.calls, argv)
	if f.envs == nil {
		f.envs = map[string]string{}
	}
	f.envs[argv] = strings.Join(env, " ")
	for _, r := range f.rules {
		if all(argv, r.parts) {
			f.clock = f.clock.Add(time.Duration(r.seconds * float64(time.Second)))
			var err error
			if r.fail {
				err = errors.New("exit status 234")
			}
			return []byte(r.stdout), []byte(r.stderr), err
		}
	}
	return nil, nil, nil
}

// tool stands in for a Check's program other than ffmpeg: it records the
// argv in tools and succeeds silently.
func (f *fakeFFmpeg) tool(_ context.Context, _, argv []string) ([]byte, []byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tools = append(f.tools, strings.Join(argv, " "))
	return nil, nil, nil
}

func (f *fakeFFmpeg) now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.clock
}

// ran reports whether a run's argv was exactly argv.
func (f *fakeFFmpeg) ran(argv string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c == argv {
			return true
		}
	}
	return false
}

func all(s string, parts []string) bool {
	for _, p := range parts {
		if !strings.Contains(s, p) {
			return false
		}
	}
	return true
}

// mustRun fails t unless f ran exactly argv.
func (f *fakeFFmpeg) mustRun(t *testing.T, argv string) {
	t.Helper()
	if !f.ran(argv) {
		t.Errorf("ffmpeg never ran\n  %s\nit ran:\n  %s", argv, strings.Join(f.calls, "\n  "))
	}
}

// stockEncoders is an ffmpeg -encoders listing with every sample encoder.
const stockEncoders = ` V....D libx264              libx264 H.264 / AVC / MPEG-4 AVC / MPEG-4 part 10 (codec h264)
 V....D libx265              libx265 H.265 / HEVC (codec hevc)
 V....D libsvtav1            SVT-AV1(Scalable Video Technology for AV1) encoder (codec av1)
 V....D libvpx-vp9           libvpx VP9 (codec vp9)
 V.S... mpeg2video           MPEG-2 video
 VF.... prores_ks            Apple ProRes (iCodec Pro) (codec prores)
`

// frames is a framemd5 listing of frames with these hashes.
func frames(hashes ...string) string {
	out := "#format: frame checksums\n#tb 0: 1/24\n"
	for i, h := range hashes {
		out += fmt.Sprintf("0, %d, %d, 1, 345600, %s\n", i, i, h)
	}
	return out
}

// newFake is a fake ffmpeg whose software decodes give frames a and b, and
// every sample encoder is present.
func newFake() *fakeFFmpeg {
	f := &fakeFFmpeg{clock: time.Unix(0, 0)}
	f.on("-encoders").stdout = stockEncoders
	return f
}

// softwareDecodes makes the fake's software decodes of every sample give
// frames a and b in seconds.
func (f *fakeFFmpeg) softwareDecodes(seconds float64) {
	r := f.on("-vf format=", "-f framemd5")
	r.stdout, r.seconds = frames("a", "b"), seconds
}

// linuxHost is a Linux machine whose render nodes are the GPUs of these
// PCI vendor ids, from renderD128 up.
func linuxHost(vendors ...string) Host {
	fsys := fstest.MapFS{}
	for i, v := range vendors {
		n := fmt.Sprintf("renderD%d", 128+i)
		fsys["dev/dri/"+n] = &fstest.MapFile{}
		fsys["sys/class/drm/"+n+"/device/vendor"] = &fstest.MapFile{Data: []byte(v + "\n")}
	}
	return Host{OS: "linux", FS: fsys}
}

// fakeVendor is the PCI vendor id of fakeGPU's devices.
const fakeVendor = "0xfa4e"

func init() { Register(fakeGPU{}) }

// fakeGPU is an adapter for tests: a device for each render node of
// fakeVendor, decoding H.264 and HEVC, encoding H.264.
type fakeGPU struct{}

func (fakeGPU) Name() string { return "fake" }

func (fakeGPU) Devices(h Host) []Device {
	var out []Device
	for _, n := range RenderNodes(h) {
		if n.Vendor == fakeVendor {
			id := strings.TrimPrefix(n.Path, "/dev/dri/")
			out = append(out, Device{Adapter: "fake", ID: "fake:" + id, Name: "Fake " + id, Vendor: "fake", Node: n.Path})
		}
	}
	return out
}

func (fakeGPU) Init(d Device) []string { return []string{"-init_hw_device", "fake=fk:" + d.Node} }

func (fakeGPU) Decode(_ Device, c Codec) []string {
	if c == H264 || c == HEVC {
		return []string{"-hwaccel", "fake", "-hwaccel_output_format", "fake"}
	}
	return nil
}

func (fakeGPU) Download(_ Device, _ Variant, depth int) string {
	if depth > 8 {
		return "hwdownload,format=p010le"
	}
	return "hwdownload,format=nv12"
}

func (fakeGPU) Upload(_ Device, depth int) (string, string) {
	if depth > 8 {
		return "p010le", "hwupload"
	}
	return "nv12", "hwupload"
}

func (fakeGPU) Filter(_ Device, f Frames) (string, bool) {
	if f.Deinterlace {
		return "", false
	}
	vf := fmt.Sprintf("scale_fake=w=%d:h=%d:out=%d", f.Width, f.Height, f.Out)
	if f.ToneMap {
		vf += ",tonemap_fake"
	}
	return vf, true
}

func (fakeGPU) Encode(_ Device, c Codec) []string {
	if c == H264 {
		return []string{"-c:v", "h264_fake"}
	}
	return nil
}

func (fakeGPU) Env(d Device) []string { return []string{"FAKE_DEVICE=" + d.ID} }

func (fakeGPU) Busy(_ Device, stderr string) bool {
	return strings.Contains(stderr, "fake engine busy")
}
