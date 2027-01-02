package playback

import (
	"cmp"
	"regexp"
	"strings"

	"golang.org/x/text/language"

	"github.com/rabbitears-media/server/server/internal/account"
	"github.com/rabbitears-media/server/server/internal/mediafile"
)

// bibliographic maps the ISO 639-2/B codes that differ from their /T code,
// which files use as often as the /T one.
var bibliographic = map[string]string{
	"alb": "sqi", "arm": "hye", "baq": "eus", "bur": "mya", "chi": "zho", "cze": "ces", "dut": "nld", "fre": "fra", "geo": "kat", "ger": "deu",
	"gre": "ell", "ice": "isl", "mac": "mkd", "mao": "mri", "may": "msa", "per": "fas", "rum": "ron", "slo": "slk", "tib": "bod", "wel": "cym",
}

// langKey is a language's ISO 639-2/T code, from its primary subtag in
// either its two- or three-letter form; a code without one is itself.
func langKey(tag string) string {
	p, _, _ := strings.Cut(strings.ToLower(tag), "-")
	if t, ok := bibliographic[p]; ok {
		return t
	}
	if b, err := language.ParseBase(p); err == nil {
		return b.ISO3()
	}
	return p
}

// sameLanguage reports whether two language tags are one language. A blank
// tag is none.
func sameLanguage(a, b string) bool {
	return a != "" && b != "" && langKey(a) == langKey(b)
}

// untagged reports audio whose language the file does not say.
func untagged(lang string) bool { return lang == "" || strings.EqualFold(lang, "und") }

var (
	commentary = regexp.MustCompile(`(?i)commentary`)
	hearing    = regexp.MustCompile(`(?i)sdh|hearing|deaf|captions|\bcc\b`)
)

// subtitleRule is the subtitle a profile's subtitleMode picks when the
// viewer named none; Account.subtitleMode in the spec states it.
func subtitleRule(subs []*mediafile.Track, sel Selection, audio *mediafile.Track) *mediafile.Track {
	if sel.SubtitleMode == account.SubtitlesNever {
		return nil
	}
	heard := ""
	if audio != nil && !untagged(audio.Language) {
		heard = audio.Language
	}
	named := sel.SubtitleLanguage != "" || sel.AudioLanguage != ""
	want := heard
	if named {
		want = cmp.Or(sel.SubtitleLanguage, sel.AudioLanguage)
	}
	var usable []*mediafile.Track
	for _, t := range subs {
		if !commentary.MatchString(t.Title) {
			usable = append(usable, t)
		}
	}
	full := func() *mediafile.Track {
		var sdh *mediafile.Track
		for _, t := range usable {
			if t.IsForced || !sameLanguage(t.Language, want) {
				continue
			}
			if !hearing.MatchString(t.Title) {
				return t
			}
			if sdh == nil {
				sdh = t
			}
		}
		return sdh
	}
	forced := func() *mediafile.Track {
		var first *mediafile.Track
		for _, t := range usable {
			switch {
			case !t.IsForced:
			case named && sameLanguage(t.Language, want), !named && sameLanguage(t.Language, heard):
				return t
			case first == nil:
				first = t
			}
		}
		if named {
			return nil
		}
		return first
	}
	if sel.SubtitleMode == account.SubtitlesAlways {
		return cmp.Or(full(), forced())
	}
	if heard != "" && want != "" && !sameLanguage(heard, want) {
		return full()
	}
	return forced()
}
