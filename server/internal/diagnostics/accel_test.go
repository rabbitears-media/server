package diagnostics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/rabbitears-media/server/server/internal/db/dbtest"
	"github.com/rabbitears-media/server/server/internal/transcode"
	"github.com/rabbitears-media/server/server/internal/transcode/hwaccel"
)

// reportGPU is an adapter only a host of OS "report-test" has, decoding
// and encoding H.264.
type reportGPU struct{}

func (reportGPU) Name() string { return "report-test" }

func (reportGPU) Devices(h hwaccel.Host) []hwaccel.Device {
	if h.OS != "report-test" {
		return nil
	}
	return []hwaccel.Device{{Adapter: "report-test", ID: "rt:0", Name: "Report GPU", Vendor: "test", Node: "/dev/dri/renderD128"}}
}

func (reportGPU) Init(d hwaccel.Device) []string {
	return []string{"-init_hw_device", "rt=r:" + d.Node}
}

func (reportGPU) Decode(_ hwaccel.Device, c hwaccel.Codec) []string {
	if c == hwaccel.H264 {
		return []string{"-hwaccel", "rt"}
	}
	return nil
}

func (reportGPU) Download(hwaccel.Device, hwaccel.Variant, int) string {
	return "hwdownload,format=nv12"
}

func (reportGPU) Upload(hwaccel.Device, int) (string, string) { return "nv12", "hwupload" }

func (reportGPU) Filter(_ hwaccel.Device, f hwaccel.Frames) (string, bool) {
	return fmt.Sprintf("scale_rt=w=%d:h=%d", f.Width, f.Height), true
}

func (reportGPU) Encode(_ hwaccel.Device, c hwaccel.Codec) []string {
	if c == hwaccel.H264 {
		return []string{"-c:v", "h264_rt"}
	}
	return nil
}

func (reportGPU) Env(hwaccel.Device) []string { return []string{"RT_LOG=1"} }

func (reportGPU) Busy(_ hwaccel.Device, stderr string) bool {
	return strings.Contains(stderr, "rt busy")
}

func (reportGPU) Checks(hwaccel.Device) []hwaccel.Check {
	return []hwaccel.Check{{Why: "the vendor's tool", Command: []string{"rt-smi"}}}
}

// rtFFmpeg answers the prober as an ffmpeg with libx264 whose H.264
// decodes match software's, whose SSIMs are perfect, and whose device's
// probes write a path and an address that must not reach the report.
func rtFFmpeg(_ context.Context, _, args []string) ([]byte, []byte, error) {
	argv := strings.Join(args, " ")
	switch {
	case strings.Contains(argv, "-encoders"):
		return []byte(" V....D libx264              libx264 H.264\n"), nil, nil
	case strings.Contains(argv, "framemd5"):
		return []byte("0, 0, 0, 1, 1, aa\n0, 1, 1, 1, 1, bb\n"), nil, nil
	case strings.Contains(argv, "ssim"):
		return nil, []byte("SSIM All:0.999000 (30.0)\n"), nil
	case strings.Contains(argv, "h264_rt"):
		return nil, []byte("[h264_rt @ 0x1] from 192.168.50.77 opened /home/CanaryRtUserZq9/rt.conf\n"), nil
	case strings.Contains(argv, "-v verbose"):
		return nil, []byte("[AVHWDeviceContext @ 0x1] rt driver 2.1 opened\n"), nil
	}
	return nil, nil, nil
}

// Every probe the prober ran on a device, its checks, its matrix, its
// place in each job's ranking and the failures that demoted it reach
// ffmpeg.json, scrubbed.
var registerReportGPU = sync.OnceFunc(func() { hwaccel.Register(reportGPU{}) })

func TestReportShowsTheHardwareAsProbed(t *testing.T) {
	registerReportGPU()
	p := hwaccel.Prober{Host: hwaccel.Host{OS: "report-test"}, Run: rtFFmpeg, Dir: "/s",
		Tool: func(context.Context, []string, []string) ([]byte, []byte, error) {
			return []byte("rt sessions: 2 of 3\n"), nil, nil
		}}
	devices, sw, err := p.Probe(context.Background())
	if err != nil || len(devices) != 1 {
		t.Fatal(devices, err)
	}
	ok, tried := p.Encodes(context.Background(), hwaccel.H264)
	st := hwaccel.NewState(devices, sw)
	boom := errors.New("exit status 187")
	st.Busy("rt:0", boom, "rt busy")
	for range 3 {
		st.Fail("rt:0", boom, "[h264_rt @ 0x2] on 192.168.50.78 lost /Users/CanaryRtOwnerZq9/Movies/x.mkv")
	}
	only(t, "ffmpeg.json")
	_, files := unzip(t, write(t, Sources{DB: dbtest.Open(t), Accel: st, Boot: &transcode.BootCheck{OK: ok, Tried: tried}}))
	raw := files["ffmpeg.json"]
	for _, leak := range []string{"Zq9", "192.168.50.77", "192.168.50.78"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("%q leaked into ffmpeg.json", leak)
		}
	}
	type run struct {
		Why      string   `json:"why"`
		Command  []string `json:"command"`
		Env      []string `json:"env"`
		ExitCode int      `json:"exitCode"`
		Stdout   string   `json:"stdoutTail"`
		Stderr   string   `json:"stderrTail"`
	}
	type result struct {
		Variant string `json:"variant"`
		OK      bool   `json:"ok"`
		Runs    []run  `json:"runs"`
	}
	var doc struct {
		Hardware struct {
			Adapters []struct {
				Name    string   `json:"name"`
				Devices []string `json:"devices"`
			} `json:"adapters"`
			BootCheck struct {
				EncodesH264 bool `json:"encodesH264"`
				Tried       []struct {
					ID     string              `json:"id"`
					Encode map[string][]result `json:"encode"`
				} `json:"tried"`
			} `json:"bootCheck"`
			Probe struct {
				SoftwareDecodes map[string][]result `json:"softwareDecodes"`
			} `json:"probe"`
			Devices []struct {
				ID      string              `json:"id"`
				Demoted bool                `json:"demoted"`
				Checks  []run               `json:"checks"`
				Decode  map[string][]result `json:"decode"`
				Encode  map[string][]result `json:"encode"`
				Filters map[string]result   `json:"filters"`
			} `json:"devices"`
			Ranking []struct {
				Job     string `json:"job"`
				Choices []struct {
					Rank   *int   `json:"rank"`
					Device string `json:"device"`
					Why    string `json:"why"`
				} `json:"choices"`
			} `json:"ranking"`
			Events []struct {
				Busy    bool   `json:"busy"`
				Demoted bool   `json:"demoted"`
				Stderr  string `json:"stderrTail"`
			} `json:"events"`
		} `json:"hardware"`
	}
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	h := doc.Hardware
	found := false
	for _, a := range h.Adapters {
		found = found || a.Name == "report-test" && len(a.Devices) == 1 && a.Devices[0] == "rt:0"
	}
	if !found {
		t.Errorf("adapters %+v", h.Adapters)
	}
	if !h.BootCheck.EncodesH264 || len(h.BootCheck.Tried) != 1 || len(h.BootCheck.Tried[0].Encode["h264"]) != 1 {
		t.Errorf("boot check %+v", h.BootCheck)
	}
	if len(h.Devices) != 1 {
		t.Fatalf("devices %+v", h.Devices)
	}
	d := h.Devices[0]
	enc := d.Encode["h264"]
	if len(enc) != 1 || !enc[0].OK || len(enc[0].Runs) != 1 {
		t.Fatalf("encode %+v", enc)
	}
	r := enc[0].Runs[0]
	if cmd := strings.Join(r.Command, " "); !strings.HasPrefix(cmd, "ffmpeg -hide_banner -nostdin -v error -init_hw_device rt=r:/dev/dri/renderD128 ") ||
		!strings.Contains(cmd, "-c:v h264_rt -profile:v high") || r.Env[0] != "RT_LOG=1" || r.ExitCode != 0 {
		t.Errorf("the encode's run %+v", r)
	}
	if !strings.Contains(r.Stderr, "opened /home/user-") || !strings.Contains(r.Stderr, "IPv4 private") {
		t.Errorf("the encode's stderr is not scrubbed by pattern: %q", r.Stderr)
	}
	if dec := d.Decode["h264"]; len(dec) == 0 || dec[0].Variant != "8-bit-420" || !dec[0].OK || len(dec[0].Runs) != 1 {
		t.Errorf("decode %+v", dec)
	}
	if hevc := d.Decode["hevc"]; len(hevc) != 3 || hevc[0].OK {
		t.Errorf("hevc, not offered: %+v", hevc)
	}
	if f := d.Filters["scale"]; !f.OK || len(f.Runs) != 1 {
		t.Errorf("scale %+v", f)
	}
	if len(d.Checks) != 2 || !strings.Contains(d.Checks[0].Stderr, "rt driver 2.1 opened") || d.Checks[1].Why != "the vendor's tool" ||
		d.Checks[1].Stdout != "rt sessions: 2 of 3\n" {
		t.Errorf("checks %+v", d.Checks)
	}
	if sd := h.Probe.SoftwareDecodes["h264"]; len(sd) == 0 || len(sd[0].Runs) != 2 {
		t.Errorf("software decodes %+v", h.Probe.SoftwareDecodes)
	}
	if !d.Demoted {
		t.Error("three failures in a row demote the device")
	}
	var job bool
	for _, j := range h.Ranking {
		if j.Job != "h264 8-bit-420 to h264" {
			continue
		}
		job = true
		if len(j.Choices) != 2 || j.Choices[0].Device != "software" || *j.Choices[0].Rank != 1 || j.Choices[1].Device != "rt:0" ||
			j.Choices[1].Rank != nil || !strings.Contains(j.Choices[1].Why, "demoted after 3 runs") {
			t.Errorf("ranking %+v", j.Choices)
		}
	}
	if !job {
		t.Errorf("no ranking of H.264 to H.264: %+v", h.Ranking)
	}
	if len(h.Events) != 4 || !h.Events[0].Busy || !h.Events[3].Demoted || !strings.Contains(h.Events[3].Stderr, "lost /Users/user-") {
		t.Errorf("events %+v", h.Events)
	}
}
