package hwaccel

import (
	"cmp"
	"slices"
	"sync"
)

// Job is the video a pipeline converts.
type Job struct {
	Source  Codec
	Variant Variant // of the source
	Output  Codec   // H264 or HEVC
	ToneMap bool    // HDR to SDR on the way, which a device does only from PQ
	// Software is set when the frames come out of a software filter
	// graph, as when a subtitle is burned in, so no device decodes.
	Software bool
}

// Pipeline is one way to convert a Job: on a device, decoding there or in
// software, or with Device nil all in software.
type Pipeline struct {
	Device  *Device
	Decode  bool    // the device decodes the source
	Seconds float64 // the probes' estimate of the work, by which pipelines rank
}

// Adapter is the pipeline's device's adapter, nil for software.
func (p Pipeline) Adapter() Adapter {
	if p.Device == nil {
		return nil
	}
	return lookup(p.Device.Adapter)
}

// Env is the variables ffmpeg adds to its environment to run on p's
// device; nil for software.
func (p Pipeline) Env() []string {
	if p.Device == nil {
		return nil
	}
	return p.Adapter().Env(*p.Device)
}

// Busy reports whether a run on p that failed, saying stderr, failed only
// because p's device was busy; software never is.
func (p Pipeline) Busy(stderr string) bool {
	return p.Device != nil && p.Adapter().Busy(*p.Device, stderr)
}

// demoteAfter is how many runs in a row a device fails before jobs stop
// trying it: one bad file must not take a working device from every job.
const demoteAfter = 3

// State is the probed matrices and how each device's runs have gone since.
type State struct {
	Devices  []Matrix
	Software Matrix // the software decode of each sample

	mu    sync.Mutex
	fails map[string]Failure // by device ID
}

// Failure is how a device's runs have been failing.
type Failure struct {
	InARow int
	Last   string // the last failure's error
}

// NewState holds a probe's result.
func NewState(devices []Matrix, software Matrix) *State {
	return &State{Devices: devices, Software: software, fails: map[string]Failure{}}
}

// Pipelines ranks the ways to convert j, fastest by the probes first:
// every device that encodes j's output and is not demoted, decoding there
// when it decodes j's source and filters it as j needs, then software,
// always last.
func (s *State) Pipelines(j Job) []Pipeline {
	var out []Pipeline
	sw, _ := s.Software.decodes(j.Source, j.Variant)
	for i := range s.Devices {
		m := &s.Devices[i]
		enc, ok := m.encodes(j.Output)
		if !ok || s.Demoted(m.Device.ID) {
			continue
		}
		p := Pipeline{Device: &m.Device, Seconds: enc.Seconds + sw.Seconds}
		if dec, ok := m.decodes(j.Source, j.Variant); ok && m.filters(j) && !j.Software {
			p.Decode, p.Seconds = true, enc.Seconds+dec.Seconds
		}
		out = append(out, p)
	}
	slices.SortStableFunc(out, func(a, b Pipeline) int {
		return cmp.Or(cmp.Compare(a.Seconds, b.Seconds), cmp.Compare(a.Device.ID, b.Device.ID))
	})
	return append(out, Pipeline{})
}

// filters reports whether m's chain takes j's frames from its decode to
// its encoder: scaling, handing 10-bit frames on to an 8-bit encoder, and
// tone-mapping, each as probed.
func (m Matrix) filters(j Job) bool {
	ok := m.Filters[Scale].OK
	switch {
	case j.ToneMap:
		ok = ok && j.Variant.HDR && m.Filters[ToneMap].OK
	case j.Variant.Depth > OutDepth(j.Output):
		ok = ok && m.Filters[ScaleTo8Bit].OK
	}
	return ok
}

// Encodes reports whether any device not demoted encodes c.
func (s *State) Encodes(c Codec) bool {
	for _, m := range s.Devices {
		if _, ok := m.encodes(c); ok && !s.Demoted(m.Device.ID) {
			return true
		}
	}
	return false
}

// Fail records a run on device id that failed with err.
func (s *State) Fail(id string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.fails[id]
	f.InARow++
	f.Last = err.Error()
	s.fails[id] = f
}

// Succeed records a run on device id that worked.
func (s *State) Succeed(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if f, ok := s.fails[id]; ok {
		f.InARow = 0
		s.fails[id] = f
	}
}

// Failures is how device id's runs have been failing.
func (s *State) Failures(id string) Failure {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.fails[id]
}

// Demoted reports whether device id failed demoteAfter runs in a row.
func (s *State) Demoted(id string) bool { return s.Failures(id).InARow >= demoteAfter }
