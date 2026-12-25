package detect

import (
	"regexp"
	"strings"
	"unicode"
)

// Chapter is a chapter as the prober stores it.
type Chapter struct {
	StartMs, EndMs int64
	Title          string
}

// A chapter names an intro or credits by its title, lowered, its words
// joined by single spaces and a leading number dropped: as players, rippers
// and anime releases name them ("OP", "ED2", "Opening", "End Credits"),
// perhaps followed by a song's name, but not "Intro End" or "Opening
// Scene". OP and ED stand alone, as they are also words and names.
var (
	introTitle   = regexp.MustCompile(`^(intro|opening|opening (credits|titles|theme|song)|title sequence|main titles?|theme song|abertura|オープニング)( .*)?$|^op ?\d*$`)
	creditsTitle = regexp.MustCompile(`^(credits?|end credits|ending credits|closing credits|end titles|ending|ending (theme|song)|outro|closing|エンディング)( .*)?$|^ed ?\d*$`)
	notTitle     = regexp.MustCompile(`^\S+ (end|ends|scene)( |$)`)
)

// A chapter is an intro or credits only if it is at least ChapterMinMs
// long, an intro no longer than IntroMaxMs and ending in the first half of
// the file, credits no longer than CreditsMaxMs and starting in the second
// half, so that a first act named "Opening" or a last act named "Ending" is
// neither.
const (
	ChapterMinMs = 5_000
	CreditsMaxMs = 10 * 60_000
)

// FromChapters reads an intro and credits from chapter titles: the first
// chapter of each within bounds, cut off where the file ends; nil for each
// it does not find.
func FromChapters(chs []Chapter, durationMs int64) (intro, credits *Span) {
	d := durationMs
	for _, c := range chs {
		d = max(d, c.EndMs)
	}
	for _, c := range chs {
		title, s := normalize(c.Title), Span{c.StartMs, c.EndMs}
		if durationMs > 0 {
			s.EndMs = min(s.EndMs, durationMs)
		}
		if s.len() < ChapterMinMs || notTitle.MatchString(title) {
			continue
		}
		if intro == nil && introTitle.MatchString(title) && s.len() <= IntroMaxMs && 2*s.EndMs <= d {
			intro = &s
		}
		if credits == nil && creditsTitle.MatchString(title) && s.len() <= CreditsMaxMs && 2*s.StartMs >= d {
			credits = &s
		}
	}
	return intro, credits
}

func normalize(title string) string {
	words := strings.FieldsFunc(strings.ToLower(title), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) > 1 && strings.IndexFunc(words[0], func(r rune) bool { return !unicode.IsDigit(r) }) < 0 {
		words = words[1:]
	}
	return strings.Join(words, " ")
}
