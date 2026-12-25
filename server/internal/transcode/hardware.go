package transcode

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"sync"
	"time"

	"github.com/rabbitears-media/server/server/internal/logstore"
	"github.com/rabbitears-media/server/server/internal/transcode/hwaccel"
)

// probeFor bounds the whole boot probe; one hung device must not hold up
// the server.
const probeFor = 2 * time.Minute

var accel = sync.OnceValue(func() *hwaccel.State {
	log := logstore.Log("transcode")
	dir, err := os.MkdirTemp("", "rabbit-ears-probe-")
	if err != nil {
		log.Error("Hardware not probed; converting in software", "err", err)
		return hwaccel.NewState(nil, hwaccel.Matrix{})
	}
	defer func() { _ = os.RemoveAll(dir) }()
	ctx, cancel := context.WithTimeout(context.Background(), probeFor)
	defer cancel()
	start := time.Now()
	devices, sw, err := hwaccel.Prober{Host: hwaccel.ThisHost(), Run: hwaccel.Exec, Dir: dir}.Probe(ctx)
	if err != nil {
		log.Error("Hardware probe cut short", "err", err)
	}
	for _, m := range devices {
		log.Info(fmt.Sprintf("Hardware %s probed", m.Device.Name), "device", m.Device.ID, "summary", m.Summary())
	}
	log.Info(fmt.Sprintf("Hardware probe found %d devices", len(devices)), "duration_ms", time.Since(start).Milliseconds())
	return hwaccel.NewState(devices, sw)
})

// Accel is this host's hardware as probed once, at the first call: the
// first hardware conversion, or the first read of the settings.
func Accel() *hwaccel.State { return accel() }

// HardwareProbe is what one hardware encoding path found on this host, for
// a diagnostic report: whether the server uses it, why, and the ffmpeg runs
// that showed it.
type HardwareProbe struct {
	Name   string
	Used   bool
	Reason string
	Runs   []ProbeRun
}

// ProbeRun is one ffmpeg run a probe made and how it ended.
type ProbeRun struct {
	Args     []string
	ExitCode int
	Err      string
	Stderr   string // its end
	Elapsed  time.Duration
}

var hardwareProbes struct {
	sync.Mutex
	fns []func(context.Context) HardwareProbe
}

// RegisterHardwareProbe adds a hardware path's probe to every diagnostic
// report; a path registers in its own init. A probe ends its runs when ctx
// does.
func RegisterHardwareProbe(fn func(context.Context) HardwareProbe) {
	hardwareProbes.Lock()
	defer hardwareProbes.Unlock()
	hardwareProbes.fns = append(hardwareProbes.fns, fn)
}

// HardwareProbes runs every registered probe in turn.
func HardwareProbes(ctx context.Context) []HardwareProbe {
	hardwareProbes.Lock()
	fns := slices.Clone(hardwareProbes.fns)
	hardwareProbes.Unlock()
	out := make([]HardwareProbe, 0, len(fns))
	for _, fn := range fns {
		out = append(out, fn(ctx))
	}
	return out
}

// RunProbe runs ffmpeg with args at low priority until it exits or ctx
// ends.
func RunProbe(ctx context.Context, args ...string) ProbeRun {
	cmd := exec.CommandContext(ctx, "nice", append([]string{"-n", "10", "ffmpeg"}, args...)...) //nolint:gosec // probe arguments come from adapters
	var stderr stderrTail
	cmd.Stderr = &stderr
	began := time.Now()
	err := cmd.Run()
	r := ProbeRun{Args: args, ExitCode: cmd.ProcessState.ExitCode(), Stderr: tail(stderr.String(), 1000), Elapsed: time.Since(began)}
	if err != nil {
		r.Err = err.Error()
	}
	return r
}

// testEncode encodes two seconds of a test pattern with encoder, as a
// session would ask of it.
func testEncode(encoder string) []string {
	return []string{"-hide_banner", "-nostdin", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=1920x1080:rate=30", "-t", "2",
		"-c:v", encoder, "-b:v", "8M", "-f", "null", "-"}
}

func init() {
	RegisterHardwareProbe(func(ctx context.Context) HardwareProbe {
		p := HardwareProbe{Name: "Apple VideoToolbox", Used: Hardware()}
		if p.Used {
			p.Reason = "ffmpeg lists h264_videotoolbox; sessions may encode video in hardware"
		} else {
			p.Reason = "ffmpeg lists no VideoToolbox encoders; video converts in software only"
		}
		if runtime.GOOS == "darwin" {
			for _, enc := range []string{"h264_videotoolbox", "hevc_videotoolbox"} {
				p.Runs = append(p.Runs, RunProbe(ctx, testEncode(enc)...))
			}
		}
		return p
	})
}

var hardware = sync.OnceValue(func() bool {
	ctx, cancel := context.WithTimeout(context.Background(), probeFor)
	defer cancel()
	return hwaccel.Prober{Host: hwaccel.ThisHost(), Run: hwaccel.Exec}.Encodes(ctx, hwaccel.H264)
})

// Hardware reports whether some device on this host encodes H.264, the
// codec every client takes, so plans may offer hardware conversion. It runs
// only the encoders, once, so boot does not wait out the full probe.
func Hardware() bool { return hardware() }
