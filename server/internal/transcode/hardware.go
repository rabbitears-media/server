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
		st := hwaccel.NewState(nil, hwaccel.Matrix{})
		st.Err = "not probed: " + err.Error()
		return st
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
	st := hwaccel.NewState(devices, sw)
	st.Took = time.Since(start)
	if err != nil {
		st.Err = "cut short: " + err.Error()
	}
	return st
})

// Accel is this host's hardware as probed once, at the first call: the
// first hardware conversion, or the first read of the settings.
func Accel() *hwaccel.State { return accel() }

// BootCheck is the encoders Hardware ran: whether one on a device encodes
// H.264, and each device it tried, with that encode alone.
type BootCheck struct {
	OK    bool
	Tried []hwaccel.Matrix
}

var hardware = sync.OnceValue(func() BootCheck {
	ctx, cancel := context.WithTimeout(context.Background(), probeFor)
	defer cancel()
	ok, tried := hwaccel.Prober{Host: hwaccel.ThisHost(), Run: hwaccel.Exec}.Encodes(ctx, hwaccel.H264)
	return BootCheck{ok, tried}
})

// HardwareCheck is Hardware's check, run at its first call.
func HardwareCheck() BootCheck { return hardware() }

// Hardware reports whether some device on this host encodes H.264, the
// codec every client takes, so plans may offer hardware conversion. It runs
// only the encoders, once, so boot does not wait out the full probe.
func Hardware() bool { return hardware().OK }
