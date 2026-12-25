package hwaccel

import "testing"

// VideoToolbox's encoders take frames of either depth, and scale_vt keeps
// the frames' own, so its chains ignore the output depth and its download
// converts to the depth asked for in software, as the encoder does inside.
func TestVideoToolboxDepths(t *testing.T) {
	vt := lookup("videotoolbox")
	d := vt.Devices(Host{OS: "darwin"})[0]
	for _, c := range []struct {
		v     Variant
		depth int
		want  string
	}{
		{sdr8, 8, "hwdownload,format=nv12"},
		{hdr10, 10, "hwdownload,format=p010le"},
		{sdr10, 8, "hwdownload,format=p010le,format=nv12"},
		{hdr10, 8, "hwdownload,format=p010le,format=nv12"},
		{pro422, 10, "hwdownload,format=p210le"},
	} {
		if got := vt.Download(d, c.v, c.depth); got != c.want {
			t.Errorf("download %v at %d bits: %q, want %q", c.v, c.depth, got, c.want)
		}
	}
	for _, out := range []int{8, 10} {
		if got, _ := vt.Filter(d, Frames{Width: 1280, Height: 720, Depth: 10, Out: out}); got != "scale_vt=w=1280:h=720" {
			t.Errorf("chain for %d-bit output: %q", out, got)
		}
	}
	if vt.Env(d) != nil || vt.Busy(d, "anything") {
		t.Error("VideoToolbox needs no environment and is never busy")
	}
}
