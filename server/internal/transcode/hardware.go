package transcode

import (
	"context"
	"fmt"
	"os"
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

var hardware = sync.OnceValue(func() bool {
	ctx, cancel := context.WithTimeout(context.Background(), probeFor)
	defer cancel()
	return hwaccel.Prober{Host: hwaccel.ThisHost(), Run: hwaccel.Exec}.Encodes(ctx, hwaccel.H264)
})

// Hardware reports whether some device on this host encodes H.264, the
// codec every client takes, so plans may offer hardware conversion. It runs
// only the encoders, once, so boot does not wait out the full probe.
func Hardware() bool { return hardware() }
