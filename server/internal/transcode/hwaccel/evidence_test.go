package hwaccel

import (
	"context"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// Every probe keeps the command it ran, its environment, how it ended and
// the end of what ffmpeg said, as its result's evidence.
func TestProbeKeepsEveryRun(t *testing.T) {
	f := newFake()
	enc := f.on("-c:v h264_fake")
	enc.stderr, enc.fail, enc.seconds = "[h264_fake @ 0x1] No capable devices found\nConversion failed!", true, 0.25
	f.on("-hwaccel fake -hwaccel_output_format fake -i /s/h264-8-420.mkv", "framemd5").stdout = frames("a", "b")
	f.softwareDecodes(0.1)
	devices, sw := probe(t, linuxHost(fakeVendor), f)
	c := cell(t, devices[0].Encode[H264], sdr8)
	if len(c.Runs) != 1 {
		t.Fatalf("runs %+v", c.Runs)
	}
	r := c.Runs[0]
	argv := strings.Join(r.Command, " ")
	if !strings.HasPrefix(argv, "ffmpeg -hide_banner -nostdin -v error -init_hw_device fake=fk:/dev/dri/renderD128 ") || !strings.Contains(argv, "-c:v h264_fake") {
		t.Errorf("command %q", argv)
	}
	if !slices.Equal(r.Env, []string{"FAKE_DEVICE=fake:renderD128"}) || r.ExitCode != -1 || r.Err != "exit status 234" || r.Seconds != 0.25 ||
		!strings.Contains(r.Stderr, "No capable devices found") {
		t.Errorf("run %+v", r)
	}
	if s := cell(t, sw.Decode[H264], sdr8); len(s.Runs) != 2 || !strings.Contains(strings.Join(s.Runs[0].Command, " "), "libx264") ||
		!strings.Contains(strings.Join(s.Runs[1].Command, " "), "framemd5") {
		t.Errorf("the sample is made, then decoded in software: %+v", s.Runs)
	}
	if d := cell(t, devices[0].Decode[H264], sdr8); len(d.Runs) != 1 {
		t.Errorf("the device's decode: %+v", d.Runs)
	}
	if r := devices[0].Filters[Scale]; len(r.Runs) != 1 || !strings.Contains(strings.Join(r.Runs[0].Command, " "), "ssim") {
		t.Errorf("the scale filter's SSIM run: %+v", r.Runs)
	}
}

// A real exit keeps its status; a run that never ended on its own is -1.
func TestRecordKeepsTheExitCode(t *testing.T) {
	err := exec.Command("sh", "-c", "exit 3").Run()
	if r := record([]string{"sh"}, nil, nil, err, 0); r.ExitCode != 3 || r.Err != "exit status 3" {
		t.Errorf("exit 3: %+v", r)
	}
	if r := record([]string{"x"}, nil, nil, nil, 0); r.ExitCode != 0 || r.Err != "" {
		t.Errorf("success: %+v", r)
	}
	long := strings.Repeat("noise line\n", 1000) + "the cause\n"
	if got := tail([]byte(long)); len(got) > tailBytes+len("…") || !strings.HasSuffix(got, "the cause\n") || !strings.HasPrefix(got, "…noise") {
		t.Errorf("tail of %d bytes: %d bytes, %q…", len(long), len(got), got[:20])
	}
}

// A probe that fails only because the device is busy says so, so a report
// does not read it as the device's fault.
func TestProbeNamesABusyDevice(t *testing.T) {
	f := newFake()
	enc := f.on("-c:v h264_fake")
	enc.stderr, enc.fail = "fake engine busy", true
	f.softwareDecodes(0.1)
	devices, _ := probe(t, linuxHost(fakeVendor), f)
	if c := cell(t, devices[0].Encode[H264], sdr8); c.OK || !strings.HasPrefix(c.Reason, "busy, not a fault: ") {
		t.Errorf("encode at the session limit: %+v", c)
	}
}

// inspected is fakeGPU with Checks of its own, on render nodes of vendor
// 0x1n5p.
type inspected struct{ fakeGPU }

func (inspected) Name() string { return "inspected" }

func (inspected) Devices(h Host) []Device {
	for _, n := range RenderNodes(h) {
		if n.Vendor == "0x1n5p" {
			return []Device{{Adapter: "inspected", ID: "inspected:0", Node: n.Path}}
		}
	}
	return nil
}

func (inspected) Checks(d Device) []Check {
	return []Check{{Why: "the vendor's tool", Command: []string{"vendor-smi", "-q", d.Node}, Env: []string{"VENDOR=1"}}}
}

// Every device with an Init is opened verbosely by ffmpeg in its
// environment, and an Inspector's own Checks run through Tool; each keeps
// its output.
func TestChecksRunForEveryDevice(t *testing.T) {
	a := inspected{}
	Register(a)
	t.Cleanup(func() { unregister(a.Name()) })
	f := newFake()
	f.softwareDecodes(0.1)
	f.on("-v verbose", "nullsrc").stderr = "[AVHWDeviceContext @ 0x1] Opened the fake device\n"
	var tool [][]string
	p := Prober{Host: linuxHost("0x1n5p"), Run: f.run, Dir: "/s", Now: f.now, Tool: func(_ context.Context, env, argv []string) ([]byte, []byte, error) {
		tool = append(tool, append(slices.Clone(env), argv...))
		return []byte("Encoder sessions: 3\n"), nil, errors.New("exit status 9")
	}}
	devices, _, err := p.Probe(context.Background())
	if err != nil || len(devices) != 1 {
		t.Fatal(devices, err)
	}
	cs := devices[0].Checks
	if len(cs) != 2 {
		t.Fatalf("checks %+v", cs)
	}
	f.mustRun(t, "-hide_banner -nostdin -v verbose -init_hw_device fake=fk:/dev/dri/renderD128 -f lavfi -i nullsrc=s=64x64 -frames:v 1 -f null -")
	if cs[0].Why == "" || cs[0].Command[0] != "ffmpeg" || !strings.Contains(cs[0].Stderr, "Opened the fake device") || cs[0].Env[0] != "FAKE_DEVICE=inspected:0" {
		t.Errorf("the verbose open: %+v", cs[0])
	}
	if got := strings.Join(tool[0], " "); got != "VENDOR=1 vendor-smi -q /dev/dri/renderD128" {
		t.Errorf("tool ran %q", got)
	}
	if c := cs[1]; c.Why != "the vendor's tool" || c.Stdout != "Encoder sessions: 3\n" || c.Err != "exit status 9" || c.ExitCode != -1 {
		t.Errorf("the vendor's check: %+v", c)
	}
}

// The boot check names every device it tried, with that encode's evidence.
func TestEncodesNamesWhatItTried(t *testing.T) {
	f := newFake()
	f.on("-c:v h264_fake").stderr = "ok"
	ok, tried := (Prober{Host: linuxHost(fakeVendor, fakeVendor), Run: f.run, Now: f.now}).Encodes(context.Background(), H264)
	if !ok || len(tried) != 1 || tried[0].Device.ID != "fake:renderD128" {
		t.Fatalf("ok %v, tried %+v", ok, tried)
	}
	if rs := tried[0].Encode[H264]; len(rs) != 1 || !rs[0].OK || len(rs[0].Runs) != 1 {
		t.Errorf("its encode: %+v", rs)
	}
}

// Explain gives every device's place in a job and why: ranked ones by how
// they convert, then those the job never runs on.
func TestExplainSaysWhy(t *testing.T) {
	sw := Matrix{Decode: map[Codec][]Result{H264: {{Variant: sdr8, OK: true, Seconds: 0.5}}}}
	noEnc := matrix("no-encoder", 0, nil)
	noEnc.Encode[H264][0].Reason = "exit status 1: No capable devices found"
	s := NewState([]Matrix{matrix("decodes", 0.2, map[Codec]float64{H264: 0.1}), matrix("encodes", 0.1, nil), noEnc, matrix("demoted", 0.1, nil)}, sw)
	for range demoteAfter {
		s.Fail("demoted", errors.New("exit status 1"), "")
	}
	got := s.Explain(Job{Source: H264, Variant: sdr8, Output: H264})
	want := []struct {
		id     string
		ranked bool
		why    string
	}{
		{"decodes", true, "decodes, filters and encodes on the device; probes took 0.300 s"},
		{"encodes", true, "decodes in software, as the device does not decode h264 8-bit-420: not probed"},
		{"software", true, "software, always last"},
		{"no-encoder", false, "does not encode h264: exit status 1: No capable devices found"},
		{"demoted", false, "demoted after 3 runs failed in a row; the last: exit status 1"},
	}
	if len(got) != len(want) {
		t.Fatalf("choices %+v", got)
	}
	for i, w := range want {
		id := "software"
		if got[i].Pipeline.Device != nil {
			id = got[i].Pipeline.Device.ID
		}
		if id != w.id || got[i].Ranked != w.ranked || !strings.Contains(got[i].Why, w.why) {
			t.Errorf("%d: %s ranked=%v %q, want %s ranked=%v %q", i, id, got[i].Ranked, got[i].Why, w.id, w.ranked, w.why)
		}
	}
	j := Job{Source: H264, Variant: sdr8, Output: H264, ToneMap: true}
	if c := s.Explain(j)[1]; c.Pipeline.Device.ID != "decodes" || !strings.Contains(c.Why, "filters fail: the device tone-maps only PQ HDR") {
		t.Errorf("tone map of SDR: %q", c.Why)
	}
}

// Every failure and busy run since probing is kept with its stderr, and
// the one that demotes a device says so.
func TestEventsKeepEachFailure(t *testing.T) {
	s := NewState([]Matrix{matrix("a", 0.1, nil)}, Matrix{})
	boom := errors.New("exit status 1")
	s.Busy("a", boom, "OpenEncodeSessionEx failed: out of memory (10)")
	for i := range demoteAfter {
		s.Fail("a", boom, "frame "+string(rune('1'+i)))
	}
	ev := s.Events()
	if len(ev) != 1+demoteAfter {
		t.Fatalf("events %+v", ev)
	}
	if e := ev[0]; !e.Busy || e.InARow != 0 || e.Demoted || !strings.Contains(e.Stderr, "OpenEncodeSessionEx") || e.At.IsZero() {
		t.Errorf("busy %+v", e)
	}
	if e := ev[1]; e.Busy || e.InARow != 1 || e.Demoted || e.Stderr != "frame 1" {
		t.Errorf("first failure %+v", e)
	}
	if e := ev[demoteAfter]; e.InARow != demoteAfter || !e.Demoted || e.Err != "exit status 1" {
		t.Errorf("demoting failure %+v", e)
	}
	for range eventsMax {
		s.Busy("a", boom, "")
	}
	if n := len(s.Events()); n != eventsMax {
		t.Errorf("kept %d events, want at most %d", n, eventsMax)
	}
}

// VAInfo asks vainfo about the node with the driver ffmpeg opens it with.
func TestVAInfoForcesTheDriver(t *testing.T) {
	c := VAInfo("/dev/dri/renderD129", "radeonsi")
	if !strings.HasSuffix(c.Command[0], "vainfo") || strings.Join(c.Command[1:], " ") != "--display drm --device /dev/dri/renderD129" ||
		!slices.Equal(c.Env, []string{"LIBVA_DRIVER_NAME=radeonsi"}) || c.Why == "" {
		t.Errorf("check %+v", c)
	}
}
