package hwaccel

import (
	"cmp"
	"fmt"
	"slices"
	"sync"
	"time"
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
	// Took is how long probing ran; Err why it stopped short, when it did.
	Took time.Duration
	Err  string

	mu     sync.Mutex
	fails  map[string]Failure // by device ID
	events []Event
}

// Event is a run on a device, after probing, that failed or found the
// device busy, kept for a diagnostic report.
type Event struct {
	At      time.Time
	Device  string // its ID
	Busy    bool   // counted neither as a failure nor as working
	InARow  int    // the device's failures in a row, this one counted
	Demoted bool   // the device is demoted after it
	Err     string
	Stderr  string // its end
}

// eventsMax bounds the events a State keeps.
const eventsMax = 100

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
	for _, c := range s.Explain(j) {
		if c.Ranked {
			out = append(out, c.Pipeline)
		}
	}
	return out
}

// Choice is one device's place in a job's ranking, or software's, and why.
type Choice struct {
	Pipeline Pipeline
	Ranked   bool // false: the job never runs on the device
	Why      string
}

// Explain is Pipelines with every device, each with why it ranks where it
// does: the ranked in their order, software last of them, then the rest.
func (s *State) Explain(j Job) []Choice {
	var ranked, rest []Choice
	sw, _ := s.Software.decodes(j.Source, j.Variant)
	for i := range s.Devices {
		m := &s.Devices[i]
		enc, ok := m.encodes(j.Output)
		switch f := s.Failures(m.Device.ID); {
		case !ok:
			rest = append(rest, Choice{Pipeline: Pipeline{Device: &m.Device}, Why: fmt.Sprintf("does not encode %s: %s", j.Output, cmp.Or(enc.Reason, "not probed"))})
			continue
		case f.InARow >= demoteAfter:
			rest = append(rest, Choice{Pipeline: Pipeline{Device: &m.Device}, Why: fmt.Sprintf("demoted after %d runs failed in a row; the last: %s", f.InARow, f.Last)})
			continue
		}
		p := Pipeline{Device: &m.Device, Seconds: enc.Seconds + sw.Seconds}
		why := "encodes; decodes in software, as "
		dec, decodes := m.decodes(j.Source, j.Variant)
		switch filter, filters := m.filters(j); {
		case j.Software:
			why += "a software filter graph makes the frames"
		case !decodes:
			why += fmt.Sprintf("the device does not decode %s %s: %s", j.Source, j.Variant, cmp.Or(dec.Reason, "not probed"))
		case !filters:
			why += "the device's filters fail: " + filter
		default:
			p.Decode, p.Seconds = true, enc.Seconds+dec.Seconds
			why = "decodes, filters and encodes on the device"
		}
		ranked = append(ranked, Choice{Pipeline: p, Ranked: true, Why: fmt.Sprintf("%s; probes took %.3f s", why, p.Seconds)})
	}
	slices.SortStableFunc(ranked, func(a, b Choice) int {
		return cmp.Or(cmp.Compare(a.Pipeline.Seconds, b.Pipeline.Seconds), cmp.Compare(a.Pipeline.Device.ID, b.Pipeline.Device.ID))
	})
	ranked = append(ranked, Choice{Ranked: true, Why: "software, always last"})
	return append(ranked, rest...)
}

// filters reports whether m's chain takes j's frames from its decode to
// its encoder: scaling, handing 10-bit frames on to an 8-bit encoder, and
// tone-mapping, each as probed; why names the filter that fails.
func (m Matrix) filters(j Job) (why string, ok bool) {
	need := []Filter{Scale}
	switch {
	case j.ToneMap && !j.Variant.HDR:
		return "the device tone-maps only PQ HDR", false
	case j.ToneMap:
		need = append(need, ToneMap)
	case j.Variant.Depth > OutDepth(j.Output):
		need = append(need, ScaleTo8Bit)
	}
	for _, f := range need {
		if r := m.Filters[f]; !r.OK {
			return fmt.Sprintf("%s: %s", f, cmp.Or(r.Reason, "not probed")), false
		}
	}
	return "", true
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

// Fail records a run on device id that failed with err, saying stderr.
func (s *State) Fail(id string, err error, stderr string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.fails[id]
	f.InARow++
	f.Last = err.Error()
	s.fails[id] = f
	s.event(Event{Device: id, InARow: f.InARow, Demoted: f.InARow >= demoteAfter, Err: f.Last, Stderr: stderr})
}

// Busy records a run on device id that failed with err, saying stderr,
// only because the device was busy.
func (s *State) Busy(id string, err error, stderr string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.fails[id]
	s.event(Event{Device: id, Busy: true, InARow: f.InARow, Demoted: f.InARow >= demoteAfter, Err: err.Error(), Stderr: stderr})
}

func (s *State) event(e Event) {
	e.At = time.Now()
	e.Stderr = tail([]byte(e.Stderr))
	if len(s.events) == eventsMax {
		s.events = append(s.events[:0], s.events[1:]...)
	}
	s.events = append(s.events, e)
}

// Events lists the failed and busy runs since probing, oldest first.
func (s *State) Events() []Event {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.events)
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
