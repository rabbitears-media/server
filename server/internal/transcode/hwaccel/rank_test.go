package hwaccel

import (
	"errors"
	"testing"
)

// matrix is a device that decodes the given cells and encodes H.264, each
// in seconds.
func matrix(id string, encode float64, decode map[Codec]float64) Matrix {
	m := Matrix{Device: Device{Adapter: "fake", ID: id}, Decode: map[Codec][]Result{}, Encode: map[Codec][]Result{
		H264: {{Variant: sdr8, OK: encode > 0, Seconds: encode}},
	}, Filters: map[Filter]Result{Scale: {OK: true}}}
	for c, s := range decode {
		m.Decode[c] = []Result{{Variant: sdr8, OK: true, Seconds: s}}
	}
	return m
}

func ids(ps []Pipeline) []string {
	var out []string
	for _, p := range ps {
		switch {
		case p.Device == nil:
			out = append(out, "software")
		case p.Decode:
			out = append(out, p.Device.ID+"+decode")
		default:
			out = append(out, p.Device.ID)
		}
	}
	return out
}

func same(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Pipelines rank by what the probes measured, decode and encode together,
// whichever device is discrete; software is always last.
func TestPipelinesRankByTheProbes(t *testing.T) {
	sw := Matrix{Decode: map[Codec][]Result{H264: {{Variant: sdr8, OK: true, Seconds: 0.5}}, HEVC: {{Variant: sdr8, OK: true, Seconds: 0.9}}}}
	s := NewState([]Matrix{
		matrix("discrete", 0.30, map[Codec]float64{HEVC: 0.10}),
		matrix("integrated", 0.20, map[Codec]float64{H264: 0.10, HEVC: 0.10}),
		matrix("no-encoder", 0, map[Codec]float64{H264: 0.01}),
	}, sw)
	cases := []struct {
		name string
		job  Job
		want []string
	}{
		{"both decode", Job{Source: HEVC, Variant: sdr8, Output: H264}, []string{"integrated+decode", "discrete+decode", "software"}},
		// discrete: 0.30 + software's 0.5; integrated: 0.20 + its own 0.10.
		{"one decodes", Job{Source: H264, Variant: sdr8, Output: H264}, []string{"integrated+decode", "discrete", "software"}},
		{"burned in", Job{Source: H264, Variant: sdr8, Output: H264, Software: true}, []string{"integrated", "discrete", "software"}},
		{"a variant no device decodes", Job{Source: H264, Variant: sdr10, Output: H264}, []string{"integrated", "discrete", "software"}},
		{"a tone map no device does", Job{Source: H264, Variant: sdr8, Output: H264, ToneMap: true}, []string{"integrated", "discrete", "software"}},
		{"an output no device encodes", Job{Source: H264, Variant: sdr8, Output: HEVC}, []string{"software"}},
	}
	for _, c := range cases {
		if got := ids(s.Pipelines(c.job)); !same(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// A device that fails demoteAfter runs in a row drops out of the ranking
// until probed again; a run that works in between forgives it.
func TestFailingDevicesAreDemoted(t *testing.T) {
	s := NewState([]Matrix{matrix("a", 0.1, nil), matrix("b", 0.2, nil)}, Matrix{})
	job := Job{Source: H264, Variant: sdr8, Output: H264}
	boom := errors.New("Device creation failed")
	s.Fail("a", boom)
	s.Fail("a", boom)
	s.Succeed("a")
	s.Fail("a", boom)
	s.Fail("a", boom)
	if got := ids(s.Pipelines(job)); !same(got, []string{"a", "b", "software"}) {
		t.Fatalf("after two failures in a row: %v", got)
	}
	s.Fail("a", boom)
	if got := ids(s.Pipelines(job)); !same(got, []string{"b", "software"}) {
		t.Fatalf("after three: %v", got)
	}
	if f := s.Failures("a"); f.InARow != 3 || f.Last != boom.Error() {
		t.Errorf("failures %+v", f)
	}
	if !s.Encodes(H264) {
		t.Error("b still encodes H.264")
	}
	s.Fail("b", boom)
	s.Fail("b", boom)
	s.Fail("b", boom)
	if s.Encodes(H264) {
		t.Error("with every device demoted nothing encodes in hardware")
	}
}
