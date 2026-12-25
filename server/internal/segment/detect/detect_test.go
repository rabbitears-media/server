package detect

import (
	"math"
	"math/rand/v2"
	"testing"
)

// toleranceMs is how far a found edge may sit from the true one.
const toleranceMs = 500

// melody is seconds of notes of seeded pitch and length, two voices with
// overtones, each note struck and decaying, like a theme or a score.
func melody(seed uint64, seconds float64) []float64 {
	r := rand.New(rand.NewPCG(seed, 1)) //nolint:gosec // seeded, so a signal repeats
	out := make([]float64, int(seconds*sampleRate))
	for voice := range 2 {
		for at := 0; at < len(out); {
			n := int((0.15 + 0.35*r.Float64()) * sampleRate)
			hz := 110 * math.Pow(2, float64(12+voice*7+r.IntN(30))/12)
			for i := 0; i < n && at+i < len(out); i++ {
				t := float64(i) / sampleRate
				env := math.Min(1, t/0.01) * math.Exp(-4*t)
				for h := 1.0; h <= 3; h++ {
					out[at+i] += 0.25 / h * env * math.Sin(2*math.Pi*hz*h*t)
				}
			}
			at += n
		}
	}
	return out
}

// babble is seconds of seeded noise in bursts, like speech under a score.
func babble(seed uint64, seconds float64) []float64 {
	r := rand.New(rand.NewPCG(seed, 2)) //nolint:gosec // seeded, so a signal repeats
	out := make([]float64, int(seconds*sampleRate))
	var lp float64
	for i := range out {
		lp += 0.3 * (r.NormFloat64() - lp)
		out[i] = 0.4 * lp * (0.6 + 0.4*math.Sin(2*math.Pi*float64(i)/sampleRate*(2+float64(seed%5))))
	}
	return add(out, melody(seed+1000, seconds))
}

func add(a, b []float64) []float64 {
	for i := range min(len(a), len(b)) {
		a[i] += b[i]
	}
	return a
}

func silence(seconds float64) []float64 { return make([]float64, int(seconds*sampleRate)) }

// episode joins parts into samples at a seeded gain with seeded noise 30 dB
// down, as a lossy encode at its own level would differ from another.
func episode(seed uint64, parts ...[]float64) []int16 {
	r := rand.New(rand.NewPCG(seed, 3)) //nolint:gosec // seeded, so a signal repeats
	gain := 6000 * (0.8 + 0.4*r.Float64())
	var out []int16
	for _, p := range parts {
		for _, v := range p {
			if v != 0 {
				v += 0.03 * r.NormFloat64()
			}
			out = append(out, int16(math.Max(-32768, math.Min(32767, gain*v))))
		}
	}
	return out
}

// printOf fingerprints pcm over the windows Read would decode.
func printOf(pcm []int16) *Print {
	d := int64(len(pcm)) * 1000 / sampleRate
	tailStart := d - tailMs(d)
	return &Print{
		DurationMs:  d,
		Head:        fingerprint(pcm[:headMs(d)*sampleRate/1000]),
		TailStartMs: tailStart,
		Tail:        fingerprint(pcm[tailStart*sampleRate/1000:]),
	}
}

func secs(s float64) int64 { return int64(math.Round(s * 1000)) }

func near(got, want Span) bool {
	return math.Abs(float64(got.StartMs-want.StartMs)) <= toleranceMs && math.Abs(float64(got.EndMs-want.EndMs)) <= toleranceMs
}

// season builds episodes of a cold open of each length, the shared intro,
// a body of their own and the shared credits, and returns their prints and
// each one's intro and credits.
func season(colds []float64, intro, credits []float64) (prints []*Print, intros, creditss []Span) {
	introS, creditsS := float64(len(intro))/sampleRate, float64(len(credits))/sampleRate
	for i, cold := range colds {
		seed := uint64(100 * (i + 1))
		pcm := episode(seed, babble(seed, cold), intro, babble(seed+1, 200), credits)
		prints = append(prints, printOf(pcm))
		start := cold + introS + 200
		intros = append(intros, Span{secs(cold), secs(cold + introS)})
		creditss = append(creditss, Span{secs(start), secs(start + creditsS)})
	}
	return prints, intros, creditss
}

func others(prints []*Print, i int) []*Print {
	var out []*Print
	for j, p := range prints {
		if j != i {
			out = append(out, p)
		}
	}
	return out
}

// Cold opens of every length, off the frame grid, put the intro anywhere;
// each episode's intro and credits are found to within the tolerance.
func TestIntroAndCreditsAtAnyOffset(t *testing.T) {
	t.Parallel()
	prints, intros, credits := season([]float64{0, 7.3, 18.66, 23.11}, melody(1, 36), melody(2, 25))
	var worst int64
	for i, p := range prints {
		got, ok := Intro(p, others(prints, i))
		if !ok || !near(got, intros[i]) {
			t.Errorf("episode %d intro %v %v, want %v", i, got, ok, intros[i])
		}
		worst = max(worst, abs(got.StartMs-intros[i].StartMs), abs(got.EndMs-intros[i].EndMs))
		got, ok = Credits(p, others(prints, i))
		if !ok || !near(got, credits[i]) {
			t.Errorf("episode %d credits %v %v, want %v", i, got, ok, credits[i])
		}
		worst = max(worst, abs(got.StartMs-credits[i].StartMs), abs(got.EndMs-credits[i].EndMs))
	}
	t.Logf("worst edge error %d ms", worst)
}

func abs(n int64) int64 { return max(n, -n) }

func TestWindows(t *testing.T) {
	for _, c := range []struct{ d, head, tail int64 }{
		{3 * 60_000, 90_000, 90_000},
		{6 * 60_000, 120_000, 120_000},
		{22 * 60_000, 330_000, 300_000},
		{60 * 60_000, 600_000, 300_000},
	} {
		if h, tl := headMs(c.d), tailMs(c.d); h != c.head || tl != c.tail {
			t.Errorf("%d ms: head %d tail %d, want %d %d", c.d, h, tl, c.head, c.tail)
		}
	}
}

func clip(p []float64, from, to float64) []float64 {
	return append([]float64(nil), p[int(from*sampleRate):int(to*sampleRate)]...)
}

// Episodes that share nothing have no intro and no credits.
func TestNothingShared(t *testing.T) {
	t.Parallel()
	var prints []*Print
	for i := range 4 {
		seed := uint64(10*i + 7)
		prints = append(prints, printOf(episode(seed, babble(seed, 300))))
	}
	for i, p := range prints {
		if s, ok := Intro(p, others(prints, i)); ok {
			t.Errorf("episode %d intro %v", i, s)
		}
		if s, ok := Credits(p, others(prints, i)); ok {
			t.Errorf("episode %d credits %v", i, s)
		}
	}
}

// Shared silence, a shared sting shorter than IntroMinMs and a shared theme
// longer than IntroMaxMs are no intro.
func TestIntroBounds(t *testing.T) {
	t.Parallel()
	sting, long := melody(5, 8), melody(6, 130)
	var short, tooLong []*Print
	for i := range 3 {
		seed := uint64(20*i + 3)
		short = append(short, printOf(episode(seed, babble(seed, 3+float64(i)), sting, silence(30), babble(seed+1, 300))))
		tooLong = append(tooLong, printOf(episode(seed, babble(seed, 3+float64(i)), long, babble(seed+1, 430))))
	}
	for i := range 3 {
		if s, ok := Intro(short[i], others(short, i)); ok {
			t.Errorf("episode %d: sting and silence are intro %v", i, s)
		}
		if s, ok := Intro(tooLong[i], others(tooLong, i)); ok {
			t.Errorf("episode %d: a long theme is intro %v", i, s)
		}
	}
}

// A scene that two episodes recap, longer than the intro, loses to the
// intro shared with every sibling, in the recaps and in the episode of the
// scene.
func TestConsensusBeatsRecap(t *testing.T) {
	t.Parallel()
	intro, recapped := melody(1, 30), babble(201, 300)
	prints := []*Print{
		printOf(episode(1, babble(101, 4), intro, recapped)),
		printOf(episode(2, clip(recapped, 20, 70), babble(102, 3), intro, babble(202, 300))),
		printOf(episode(3, clip(recapped, 20, 70), babble(103, 6), intro, babble(203, 300))),
		printOf(episode(4, intro, babble(204, 300))),
	}
	for i, want := range []Span{{4000, 34000}, {53000, 83000}, {56000, 86000}, {0, 30000}} {
		if got, ok := Intro(prints[i], others(prints, i)); !ok || !near(got, want) {
			t.Errorf("episode %d intro %v %v, want %v", i, got, ok, want)
		}
	}
}

// Audio shared with only one of several siblings is no intro, but shared
// with the only sibling it is.
func TestOneOfSeveralIsNoIntro(t *testing.T) {
	t.Parallel()
	shared := melody(9, 30)
	prints := []*Print{
		printOf(episode(1, babble(1, 10), shared, babble(2, 300))),
		printOf(episode(2, babble(3, 20), shared, babble(4, 300))),
		printOf(episode(3, babble(5, 330))),
		printOf(episode(4, babble(6, 330))),
	}
	if got, ok := Intro(prints[0], prints[1:]); ok {
		t.Errorf("one of three: %v", got)
	}
	if got, ok := Intro(prints[0], prints[1:2]); !ok || !near(got, Span{10000, 40000}) {
		t.Errorf("the only sibling: %v %v", got, ok)
	}
}

// An episode whose intro is cut short has the short intro; its siblings
// keep the whole.
func TestShortenedIntro(t *testing.T) {
	t.Parallel()
	intro := melody(1, 36)
	prints := []*Print{
		printOf(episode(1, intro, babble(11, 300))),
		printOf(episode(2, babble(12, 5.2), intro, babble(13, 300))),
		printOf(episode(3, babble(14, 8.4), clip(intro, 0, 24), babble(15, 300))),
		printOf(episode(4, babble(16, 11.7), intro, babble(17, 300))),
	}
	for i, want := range []Span{{0, 36000}, {5200, 41200}, {8400, 32400}, {11700, 47700}} {
		if got, ok := Intro(prints[i], others(prints, i)); !ok || !near(got, want) {
			t.Errorf("episode %d intro %v %v, want %v", i, got, ok, want)
		}
	}
}

// Credits end where a stinger after them begins, and with the file
// otherwise.
func TestCreditsBeforeStinger(t *testing.T) {
	t.Parallel()
	credits := melody(2, 25)
	prints := []*Print{
		printOf(episode(1, babble(21, 300), credits)),
		printOf(episode(2, babble(22, 310.3), credits, babble(23, 12))),
		printOf(episode(3, babble(24, 290.6), credits)),
	}
	for i, want := range []Span{{300000, 325000}, {310300, 335300}, {290600, 315600}} {
		got, ok := Credits(prints[i], others(prints, i))
		if !ok || !near(got, want) {
			t.Errorf("episode %d credits %v %v, want %v", i, got, ok, want)
		}
		if i != 1 && got.EndMs != prints[i].DurationMs {
			t.Errorf("episode %d credits end %d, want the file's end %d", i, got.EndMs, prints[i].DurationMs)
		}
	}
}
