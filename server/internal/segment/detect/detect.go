// Package detect finds a TV episode's intro and credits: audio that the
// episode shares with others of its season, or chapters named for them.
package detect

import (
	"math/bits"
	"slices"
)

// Span is a stretch of a file, in milliseconds from its start.
type Span struct{ StartMs, EndMs int64 }

func (s Span) len() int64 { return s.EndMs - s.StartMs }

// Print is one file's audio fingerprint over its head and its tail: a
// value per frame, a frame every FrameMs, 0 where the audio is silent.
type Print struct {
	DurationMs  int64
	Head        []uint32 // frames from 0
	TailStartMs int64
	Tail        []uint32 // frames from TailStartMs
}

// The head window is a quarter of the file, at most HeadMaxMs; the tail
// window a quarter, at most TailMaxMs. A short file's windows are
// WindowMinMs each, but never more than half the file, so the two never
// overlap and credits in a short file never compete with its intro.
const (
	HeadMaxMs   = 10 * 60_000
	TailMaxMs   = 5 * 60_000
	WindowMinMs = 2 * 60_000
)

// Intros and credits must be this long. The minimum rules out a shared
// network ident or a short sting; the intro maximum is longer than any
// title sequence.
const (
	IntroMinMs   = 15_000
	IntroMaxMs   = 120_000
	CreditsMinMs = 15_000
)

func headMs(d int64) int64 { return min(HeadMaxMs, max(d/4, min(d/2, WindowMinMs))) }
func tailMs(d int64) int64 { return min(TailMaxMs, max(d/4, min(d/2, WindowMinMs))) }

// Two frames match when at most maxBitErrors of their 32 bits differ, as
// a few percent of unrelated frames do and most frames of the same audio
// do, re-encoded and off the frame grid. Along a shift, a match scores
// matchScore and a miss -1, so the best-scoring stretch ends at its last
// match; a stretch ends once its score falls maxDrop below its best.
const (
	maxBitErrors = 10
	matchScore   = 2
	maxDrop      = 16
)

// A run's first and last matching frames sit about this far from the
// shared audio's edges, as measured on music off the frame grid.
const (
	startPadMs = -90
	endPadMs   = 140
)

// Intro finds target's intro among its head: the span shared with the most
// of others, then the longest; false when none lies within the intro length
// bounds, or when target has two or more others and shares it with only
// one, as a recap shares a clip with the episode before.
func Intro(target *Print, others []*Print) (Span, bool) {
	heads := make([][]uint32, len(others))
	for i, o := range others {
		heads[i] = o.Head
	}
	return shared(target.Head, 0, -1, heads, IntroMinMs, IntroMaxMs)
}

// Credits finds target's credits in its tail the same way: audio shared
// with others, at least CreditsMinMs long. Credits that run to the end of
// the tail end with the file.
func Credits(target *Print, others []*Print) (Span, bool) {
	tails := make([][]uint32, len(others))
	for i, o := range others {
		tails[i] = o.Tail
	}
	return shared(target.Tail, target.TailStartMs, target.DurationMs, tails, CreditsMinMs, CreditsMaxMs)
}

// shared is the consensus span of target, whose frames start at baseMs,
// among others. When endMs is not negative, target's audio ends there, and
// so does a span through target's last frame.
func shared(target []uint32, baseMs, endMs int64, others [][]uint32, minMs, maxMs int64) (Span, bool) {
	spans := make([][]Span, len(others))
	for i, o := range others {
		for _, r := range runs(target, o, int((minMs-endPadMs+startPadMs)/FrameMs)) {
			s := Span{baseMs + int64(r.from)*FrameMs + startPadMs, baseMs + int64(r.to)*FrameMs + endPadMs}
			s.StartMs = max(s.StartMs, baseMs)
			if endMs >= 0 && (r.to == len(target)-1 || s.EndMs > endMs) {
				s.EndMs = endMs
			}
			if s.len() >= minMs && s.len() <= maxMs {
				spans[i] = append(spans[i], s)
			}
		}
	}
	var best Span
	support, need := 0, min(2, len(others))
	for _, ss := range spans {
		for _, s := range ss {
			n := 0
			for _, other := range spans {
				if slices.ContainsFunc(other, func(o Span) bool { return overlaps(s, o) }) {
					n++
				}
			}
			if n >= need && (n > support || n == support && s.len() > best.len()) {
				best, support = s, n
			}
		}
	}
	return best, support > 0
}

// overlaps reports whether a and b share at least half the shorter.
func overlaps(a, b Span) bool {
	common := min(a.EndMs, b.EndMs) - max(a.StartMs, b.StartMs)
	return 2*common >= min(a.len(), b.len())
}

// run is frames from to to of one print that match frames of another.
type run struct{ from, to, hits int }

// runs finds the stretches of a, at least minFrames long and at least half
// matches, that match b at any shift, the run with the most matching frames
// standing for each. Frames silent in both neither match nor miss.
func runs(a, b []uint32, minFrames int) []run {
	var found []run
	for shift := -(len(b) - 1); shift < len(a); shift++ {
		var cur, best run
		var score, top int
		end := func() {
			if best.to-best.from >= minFrames && 2*best.hits >= best.to-best.from+1 {
				found = append(found, best)
			}
			score, top = 0, 0
		}
		for i := max(0, shift); i < min(len(a), len(b)+shift); i++ {
			x, y := a[i], b[i-shift]
			switch {
			case x == 0 && y == 0:
				continue
			case x != 0 && y != 0 && bits.OnesCount32(x^y) <= maxBitErrors:
				if score == 0 {
					cur = run{from: i}
				}
				score += matchScore
				cur.to = i
				cur.hits++
				if score > top {
					best, top = cur, score
				}
			default:
				if score == 0 {
					continue
				}
				if score--; score == 0 || top-score > maxDrop {
					end()
				}
			}
		}
		if top > 0 {
			end()
		}
	}
	slices.SortStableFunc(found, func(x, y run) int { return y.hits - x.hits })
	var out []run
	for _, r := range found {
		s := Span{int64(r.from), int64(r.to) + 1}
		if !slices.ContainsFunc(out, func(o run) bool { return overlaps(s, Span{int64(o.from), int64(o.to) + 1}) }) {
			out = append(out, r)
		}
	}
	return out
}
