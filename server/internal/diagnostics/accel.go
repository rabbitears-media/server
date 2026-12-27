package diagnostics

import (
	"context"
	"fmt"

	"github.com/rabbitears-media/server/server/internal/transcode"
	"github.com/rabbitears-media/server/server/internal/transcode/hwaccel"
)

// accel is what the server knows of this host's hardware conversion, all
// from the one prober the server converts by: each adapter and the devices
// it found, the boot check, every probe's command and how it ended, each
// device's matrix and checks, the ranking of every job the matrix has a
// column for, and each failure and busy run since, with ffmpeg's stderr. It
// probes now when nothing has yet.
func (r *Report) accel(ctx context.Context) row {
	boot, st := r.src.Boot, r.src.Accel
	if boot == nil {
		b := transcode.HardwareCheck()
		boot = &b
	}
	if st == nil {
		st = transcode.Accel()
	}
	adapters := []row{}
	for _, a := range hwaccel.Adapters() {
		ids := []string{}
		for _, m := range st.Devices {
			if m.Device.Adapter == a.Name() {
				ids = append(ids, m.Device.ID)
			}
		}
		adapters = append(adapters, row{{"name", a.Name()}, {"devices", ids}})
	}
	tried := []row{}
	for _, m := range boot.Tried {
		tried = append(tried, append(r.device(m.Device), field{"encode", r.cells(hwaccel.EncodeColumns, m.Encode)}))
	}
	devices := []row{}
	for _, m := range st.Devices {
		f := st.Failures(m.Device.ID)
		filters := row{}
		for _, name := range hwaccel.Filters {
			filters = append(filters, field{string(name), r.result(m.Filters[name])})
		}
		devices = append(devices, append(r.device(m.Device), field{"summary", m.Summary()}, field{"failuresInARow", f.InARow},
			field{"lastFailure", f.Last}, field{"demoted", st.Demoted(m.Device.ID)}, field{"checks", r.runs(m.Checks)},
			field{"decode", r.cells(hwaccel.DecodeColumns, m.Decode)}, field{"encode", r.cells(hwaccel.EncodeColumns, m.Encode)},
			field{"filters", filters}))
	}
	events := []row{}
	for _, e := range st.Events() {
		events = append(events, row{{"at", e.At.UTC()}, {"device", e.Device}, {"busy", e.Busy}, {"failuresInARow", e.InARow},
			{"demoted", e.Demoted}, {"error", e.Err}, {"stderrTail", e.Stderr}})
	}
	baseline := hwaccel.Prober{Run: hwaccel.Exec}.Baseline(ctx)
	return row{
		{"about", fixed("adapters name the devices each found from the operating system; bootCheck is the H.264 encode that decides at boot " +
			"whether plans offer hardware conversion; devices hold each probe's command and how it ended, with a decode held to software's " +
			"frames, bit for bit or by SSIM, and filters by SSIM; ranking orders the pipelines of each job, fastest by the probes first, " +
			"software always last of those ranked, then devices the job never runs on and why; events are runs on a device after probing " +
			"that failed or found it busy, three failures in a row demoting it")},
		{"adapters", adapters},
		{"bootCheck", row{{"encodesH264", boot.OK}, {"tried", tried}}},
		{"probe", row{{"seconds", st.Took.Seconds()}, {"error", st.Err}, {"softwareDecodes", r.cells(hwaccel.DecodeColumns, st.Software.Decode)},
			{"softwareEncodeBaseline", r.result(baseline)}}},
		{"devices", devices},
		{"ranking", r.ranking(st)},
		{"events", events},
	}
}

func (r *Report) device(d hwaccel.Device) row {
	return row{{"id", d.ID}, {"adapter", d.Adapter}, {"name", d.Name}, {"vendor", d.Vendor}, {"node", d.Node}}
}

// cells is a matrix's codecs in the columns' order, each variant's result
// in its column's.
func (r *Report) cells(cols []hwaccel.Column, cells map[hwaccel.Codec][]hwaccel.Result) row {
	out := row{}
	for _, col := range cols {
		if rs, ok := cells[col.Codec]; ok {
			vs := []row{}
			for _, res := range rs {
				vs = append(vs, r.result(res))
			}
			out = append(out, field{string(col.Codec), vs})
		}
	}
	return out
}

func (r *Report) result(res hwaccel.Result) row {
	out := row{{"ok", res.OK}, {"seconds", res.Seconds}, {"reason", res.Reason}, {"runs", r.runs(res.Runs)}}
	if res.Variant.Depth > 0 {
		out = append(row{{"variant", res.Variant.String()}}, out...)
	}
	return out
}

func (r *Report) runs(runs []hwaccel.Run) []row {
	out := []row{}
	for _, run := range runs {
		rw := row{{"command", r.args(run.Command)}, {"env", run.Env}, {"exitCode", run.ExitCode}, {"error", run.Err},
			{"seconds", run.Seconds}, {"stderrTail", run.Stderr}}
		if run.Why != "" {
			rw = append(row{{"why", run.Why}}, append(rw, field{"stdoutTail", run.Stdout})...)
		}
		out = append(out, rw)
	}
	return out
}

// ranking explains every job a device could take: each decode column's
// variants to H.264, tone-mapped from HDR, and to HEVC.
func (r *Report) ranking(st *hwaccel.State) []row {
	out := []row{}
	for _, col := range hwaccel.DecodeColumns {
		for _, v := range col.Variants {
			for _, j := range []hwaccel.Job{{Source: col.Codec, Variant: v, Output: hwaccel.H264, ToneMap: v.HDR}, {Source: col.Codec, Variant: v, Output: hwaccel.HEVC}} {
				job := fmt.Sprintf("%s %s to %s", j.Source, j.Variant, j.Output)
				if j.ToneMap {
					job += ", tone-mapped"
				}
				choices := []row{}
				for i, c := range st.Explain(j) {
					dev, decode, rank := "software", "", any(nil)
					if c.Pipeline.Device != nil {
						dev = c.Pipeline.Device.ID
					}
					if c.Ranked {
						decode, rank = "software", i+1
					}
					if c.Pipeline.Decode {
						decode = "device"
					}
					choices = append(choices, row{{"rank", rank}, {"device", dev}, {"decode", decode}, {"seconds", c.Pipeline.Seconds}, {"why", c.Why}})
				}
				out = append(out, row{{"job", job}, {"choices", choices}})
			}
		}
	}
	return out
}
