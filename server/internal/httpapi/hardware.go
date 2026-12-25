package httpapi

import (
	"github.com/rabbitears-media/server/server/api"
	"github.com/rabbitears-media/server/server/internal/transcode/hwaccel"
)

// accelerators serves s's devices, each cell and filter row in the
// matrix's order; the lists are empty, never null.
func accelerators(s *hwaccel.State) []api.HardwareAccelerator {
	out := make([]api.HardwareAccelerator, 0, len(s.Devices))
	for _, m := range s.Devices {
		d, f := m.Device, s.Failures(m.Device.ID)
		a := api.HardwareAccelerator{Id: d.ID, Mechanism: d.Adapter, Name: d.Name, Vendor: d.Vendor,
			Decode: codecCells(hwaccel.DecodeColumns, m.Decode), Encode: codecCells(hwaccel.EncodeColumns, m.Encode),
			Filters: make([]api.HardwareFilterRow, 0, len(hwaccel.Filters)), FailuresInARow: f.InARow, LastFailure: optStr(f.Last), Demoted: s.Demoted(d.ID)}
		for _, name := range hwaccel.Filters {
			r := m.Filters[name]
			a.Filters = append(a.Filters, api.HardwareFilterRow{Filter: api.HardwareFilterRowFilter(name), Supported: r.OK, Reason: optStr(r.Reason)})
		}
		out = append(out, a)
	}
	return out
}

func codecCells(cols []hwaccel.Column, cells map[hwaccel.Codec][]hwaccel.Result) []api.HardwareCodecCell {
	out := make([]api.HardwareCodecCell, 0, len(cols))
	for _, col := range cols {
		vs := make([]api.HardwareVariant, 0, len(cells[col.Codec]))
		for _, r := range cells[col.Codec] {
			vs = append(vs, api.HardwareVariant{BitDepth: r.Variant.Depth, Chroma: r.Variant.Chroma, Hdr: r.Variant.HDR, Interlaced: r.Variant.Interlaced,
				Supported: r.OK, Seconds: r.Seconds, Reason: optStr(r.Reason)})
		}
		out = append(out, api.HardwareCodecCell{Codec: string(col.Codec), Variants: vs})
	}
	return out
}
