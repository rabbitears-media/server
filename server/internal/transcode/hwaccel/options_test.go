package hwaccel

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// optionCheck is an adapter TestOptionsInJellyfinFFmpeg can run: a device
// to build its options for, and what ffmpeg says, beyond deviceErrors,
// when it stops for want of that device or its driver.
type optionCheck struct {
	adapter      Adapter
	device       Device
	deviceErrors []string
}

// optionChecks are the adapters TestOptionsInJellyfinFFmpeg can run, by
// name; each adapter's own test file adds its check.
var optionChecks = map[string]optionCheck{}

// optionErrors are what a run says when ffmpeg rejects an option, a value,
// a filter, a decoder or an encoder, rather than the device it could not
// open.
var optionErrors = []string{"Option not found", "Unable to parse option value", "Error applying option", "Error setting option",
	"Undefined constant or missing", "Unrecognized option", "No such filter", "Unknown decoder", "Unknown encoder",
	"No option name near", "Error parsing filterchain", "Error parsing a filter description"}

// deviceErrors are what a run says when it got past every option and
// stopped where it needed frames on a device, or the device itself.
var deviceErrors = []string{"Impossible to convert between the formats", "No hw context provided", "hardware frame", "hardware device",
	"Device creation failed"}

// The options of the adapter JELLYFIN_FFMPEG_ADAPTER names parse in the
// jellyfin-ffmpeg JELLYFIN_FFMPEG names, on a host without its hardware,
// as CI's: every run the adapter builds, its probe's and its conversions',
// gets past every option, value, filter, decoder and encoder, and fails only
// where it needs the device. Encoders and decoders run without Init, whose
// failure would come before them.
func TestOptionsInJellyfinFFmpeg(t *testing.T) {
	bin := os.Getenv("JELLYFIN_FFMPEG")
	if bin == "" {
		t.Skip("JELLYFIN_FFMPEG names no jellyfin-ffmpeg")
	}
	name := os.Getenv("JELLYFIN_FFMPEG_ADAPTER")
	c, ok := optionChecks[name]
	if !ok {
		t.Fatalf("no option check for adapter %q", name)
	}
	a, d := c.adapter, c.device
	run := func(env []string, args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, bin, append([]string{"-hide_banner", "-nostdin", "-y"}, args...)...) //nolint:gosec // the test's own ffmpeg and arguments
		cmd.Env = append(os.Environ(), env...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	failsAtTheDevice := func(what string, args ...string) {
		t.Helper()
		out, err := run(a.Env(d), args...)
		has := func(s string) bool { return strings.Contains(out, s) }
		switch {
		case err == nil:
			t.Errorf("%s ran without the device:\n%s", what, out)
		case slices.ContainsFunc(optionErrors, has):
			t.Errorf("%s: ffmpeg rejected an option:\n%s", what, out)
		case !slices.ContainsFunc(deviceErrors, has) && !slices.ContainsFunc(c.deviceErrors, has):
			t.Errorf("%s did not fail at the device:\n%s", what, out)
		default:
			t.Logf("%s: %s", what, strings.TrimSpace(out))
		}
	}
	src := []string{"-f", "lavfi", "-i", "testsrc2=s=640x360:r=24", "-frames:v", "2"}
	failsAtTheDevice("init", append(slices.Clone(a.Init(d)), append(src, "-f", "null", "-")...)...)
	for _, col := range EncodeColumns {
		pix, up := a.Upload(d, col.Variants[0].Depth)
		if up != "" {
			failsAtTheDevice("upload "+pix, append(slices.Clone(src), "-vf", "format="+pix+","+up, "-f", "null", "-")...)
		}
		if enc := a.Encode(d, col.Codec); enc != nil {
			args := append(append(append(slices.Clone(src), "-vf", "format="+pix), enc...), Profile(col.Codec)...)
			args = append(args, Rate(probeBitrate, 1)...)
			failsAtTheDevice("encode "+string(col.Codec), append(args, "-f", "null", "-")...)
		}
	}
	dir := t.TempDir()
	for _, col := range DecodeColumns {
		dec := a.Decode(d, col.Codec)
		if dec == nil {
			continue
		}
		sample := filepath.Join(dir, string(col.Codec)+".mkv")
		if out, err := run(nil, append(append(slices.Clone(src), sampleArgs[col.Codec][0]...), sample)...); err != nil {
			t.Fatalf("the %s sample: %v\n%s", col.Codec, err, out)
		}
		failsAtTheDevice("decode "+string(col.Codec), append(slices.Clone(dec), "-i", sample, "-f", "null", "-")...)
	}
	for _, v := range []Variant{sdr8, hdr10} {
		failsAtTheDevice("download "+v.String(), append(slices.Clone(src), "-vf", "format="+SemiPlanar(v)+","+a.Download(d, v, v.Depth), "-f", "null", "-")...)
	}
	for _, r := range []struct {
		v Variant
		f Frames
	}{
		{sdr8, Frames{Width: 320, Height: 180, Depth: 8, Out: 8}},
		{sdr10, Frames{Width: 320, Height: 180, Depth: 10, Out: 8}},
		{hdr10, Frames{Width: 320, Height: 180, Depth: 10, Out: 10}},
		{hdr10, Frames{Width: 320, Height: 180, Depth: 10, Out: 8, ToneMap: true}},
		{interlaced, Frames{Width: 320, Height: 180, Depth: 8, Out: 8, Deinterlace: true}},
	} {
		chain, ok := a.Filter(d, r.f)
		if !ok {
			t.Logf("%+v: not offered", r.f)
			continue
		}
		failsAtTheDevice("filter "+chain, append(slices.Clone(src), "-vf", "format="+SemiPlanar(r.v)+","+chain+","+a.Download(d, r.v, r.f.Out), "-f", "null", "-")...)
	}
}
