package detect

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"math/cmplx"
	"os/exec"
	"strconv"
	"strings"
)

// Audio is fingerprinted at sampleRate in frames of frameLen samples, one
// every hop: 8 frames a second, each 372 ms long, so a frame shares two
// thirds of its audio with the next and a sibling's audio that lies off
// the frame grid still yields mostly the same bits.
const (
	sampleRate = 5512
	frameLen   = 2048
	hop        = 689
	// FrameMs is the time from one frame to the next.
	FrameMs = 1000 * hop / sampleRate
)

// Each frame's bits compare the energy of neighboring bands, log-spaced over
// loHz to hiHz where speech and music carry most energy and lossy codecs
// keep it, against the same comparison in the frame before (Haitsma and
// Kalker). Energies are logarithms, so a change of loudness, which moves
// every band alike, changes no bit. A frame quieter than silentRMS has no
// bits.
const (
	bands     = 33
	loHz      = 300
	hiHz      = 2000
	silentRMS = 32768 / 1000 // -60 dBFS
)

// Read decodes the audio stream at index stream of the file at path at low
// priority, over the head window and the tail window that durationMs
// implies, and fingerprints both.
func Read(ctx context.Context, path string, stream int, durationMs int64) (*Print, error) {
	if durationMs <= 0 {
		return nil, fmt.Errorf("audio %s: no duration", path)
	}
	head, err := decode(ctx, path, stream, 0, headMs(durationMs))
	if err != nil {
		return nil, err
	}
	tailStart := durationMs - tailMs(durationMs)
	tail, err := decode(ctx, path, stream, tailStart, 0)
	if err != nil {
		return nil, err
	}
	return &Print{DurationMs: durationMs, Head: fingerprint(head), TailStartMs: tailStart, Tail: fingerprint(tail)}, nil
}

// decode returns the stream from fromMs, for forMs when that is positive,
// as mono samples at sampleRate.
func decode(ctx context.Context, path string, stream int, fromMs, forMs int64) ([]int16, error) {
	args := []string{"-n", "19", "ffmpeg", "-nostdin", "-v", "error", "-threads", "1"}
	if fromMs > 0 {
		args = append(args, "-ss", seconds(fromMs))
	}
	if forMs > 0 {
		args = append(args, "-t", seconds(forMs))
	}
	args = append(args, "-i", path, "-map", "0:"+strconv.Itoa(stream), "-ac", "1", "-ar", strconv.Itoa(sampleRate), "-f", "s16le", "-")
	cmd := exec.CommandContext(ctx, "nice", args...) //nolint:gosec // fixed binary, path from the library scan
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("ffmpeg audio %s: %w: %s", path, err, strings.TrimSpace(stderr.String()))
	}
	pcm := make([]int16, len(out)/2)
	if err := binary.Read(bytes.NewReader(out[:2*len(pcm)]), binary.LittleEndian, pcm); err != nil {
		return nil, err
	}
	return pcm, nil
}

func seconds(ms int64) string { return strconv.FormatFloat(float64(ms)/1000, 'f', 3, 64) }

// fingerprint returns one value per whole frame of pcm; frame n starts at
// sample n*hop. A frame that is silent, or follows one, or is the first, is
// 0, which matches nothing.
func fingerprint(pcm []int16) []uint32 {
	if len(pcm) < frameLen {
		return nil
	}
	edges := bandEdges()
	window := make([]float64, frameLen)
	for i := range window {
		window[i] = 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/frameLen)
	}
	buf := make([]complex128, frameLen)
	out := make([]uint32, (len(pcm)-frameLen)/hop+1)
	var prev []float64
	for n := range out {
		frame := pcm[n*hop : n*hop+frameLen]
		var power float64
		for i, s := range frame {
			power += float64(s) * float64(s)
			buf[i] = complex(float64(s)*window[i], 0)
		}
		if math.Sqrt(power/frameLen) < silentRMS {
			prev = nil
			continue
		}
		fft(buf)
		energy := make([]float64, bands)
		for b := range energy {
			var e float64
			for k := edges[b]; k < edges[b+1]; k++ {
				e += real(buf[k])*real(buf[k]) + imag(buf[k])*imag(buf[k])
			}
			energy[b] = math.Log(e + 1)
		}
		if prev != nil {
			var v uint32
			for m := range bands - 1 {
				if energy[m]-energy[m+1]-(prev[m]-prev[m+1]) > 0 {
					v |= 1 << m
				}
			}
			out[n] = v
		}
		prev = energy
	}
	return out
}

// bandEdges are the FFT bins that bound each band; band b is bins
// edges[b] to edges[b+1].
func bandEdges() []int {
	edges := make([]int, bands+1)
	for b := range edges {
		hz := loHz * math.Pow(float64(hiHz)/loHz, float64(b)/bands)
		edges[b] = int(math.Round(hz * frameLen / sampleRate))
	}
	return edges
}

// fft transforms x in place; len(x) is a power of two.
func fft(x []complex128) {
	n := len(x)
	for i, j := 1, 0; i < n; i++ {
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		step := cmplx.Exp(complex(0, -2*math.Pi/float64(size)))
		for start := 0; start < n; start += size {
			w := complex(1, 0)
			for k := range size / 2 {
				a, b := x[start+k], x[start+k+size/2]*w
				x[start+k], x[start+k+size/2] = a+b, a-b
				w *= step
			}
		}
	}
}
