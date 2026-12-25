package detect

import "testing"

func TestFromChapters(t *testing.T) {
	const d = 24 * 60_000
	ch := func(start, end int64, title string) Chapter { return Chapter{start, end, title} }
	span := func(start, end int64) *Span { return &Span{start, end} }
	for _, c := range []struct {
		name           string
		chs            []Chapter
		intro, credits *Span
	}{
		{"named", []Chapter{ch(0, 60_000, "Prologue"), ch(60_000, 150_000, "Intro"), ch(150_000, 1_300_000, "Episode"),
			ch(1_300_000, 1_390_000, "End Credits"), ch(1_390_000, d, "Preview")}, span(60_000, 150_000), span(1_300_000, 1_390_000)},
		{"anime", []Chapter{ch(0, 90_000, "Avant"), ch(90_000, 180_000, "OP"), ch(180_000, 700_000, "Part A"),
			ch(700_000, 1_250_000, "Part B"), ch(1_250_000, 1_340_000, "ED"), ch(1_340_000, d, "Next Episode Preview")},
			span(90_000, 180_000), span(1_250_000, 1_340_000)},
		{"numbered and songs", []Chapter{ch(0, 89_000, "01. OP1"), ch(89_000, 1_200_000, "02. Story"),
			ch(1_200_000, 1_290_000, "03 - Ending: Song of the Sea")}, span(0, 89_000), span(1_200_000, 1_290_000)},
		{"other names", []Chapter{ch(0, 40_000, "Opening Credits"), ch(1_340_000, d, "Credits")}, span(0, 40_000), span(1_340_000, d)},
		{"japanese", []Chapter{ch(0, 90_000, "オープニング"), ch(1_300_000, 1_390_000, "エンディング")}, span(0, 90_000), span(1_300_000, 1_390_000)},
		{"markers and scenes", []Chapter{ch(0, 30_000, "Opening Scene"), ch(30_000, 60_000, "Intro End"),
			ch(1_300_000, 1_390_000, "Ed's Story"), ch(1_390_000, d, "Credits End")}, nil, nil},
		{"unnamed", []Chapter{ch(0, 600_000, "Chapter 1"), ch(600_000, d, "Chapter 2")}, nil, nil},
		{"acts", []Chapter{ch(0, 600_000, "Opening"), ch(600_000, 780_000, "Middle"), ch(780_000, d, "Ending")}, nil, nil},
		{"too short", []Chapter{ch(0, 3_000, "Intro"), ch(1_437_000, d, "Credits")}, nil, nil},
		{"wrong half", []Chapter{ch(0, 60_000, "Credits"), ch(1_300_000, 1_390_000, "Intro")}, nil, nil},
		{"past the end", []Chapter{ch(0, 40_000, "Intro"), ch(1_340_000, d+2_000, "Credits")}, span(0, 40_000), span(1_340_000, d)},
		{"after the end", []Chapter{ch(d-1_000, d+20_000, "Credits")}, nil, nil},
		{"none", nil, nil, nil},
	} {
		intro, credits := FromChapters(c.chs, d)
		if !same(intro, c.intro) || !same(credits, c.credits) {
			t.Errorf("%s: %v %v, want %v %v", c.name, intro, credits, c.intro, c.credits)
		}
	}
}

func same(a, b *Span) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }
