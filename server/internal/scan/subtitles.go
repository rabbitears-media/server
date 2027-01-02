package scan

import (
	"cmp"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/text/language"

	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/mediafile"
)

// A video's subtitle files are beside it, named for it:
// "<video name>.<language>[.forced|.foreign|.sdh|.cc|.hi].srt", as Bazarr
// and yt-dlp write them. The scan only reads their names.

func isSubtitleFile(d fs.DirEntry) bool {
	return d.Type()&^fs.ModeSymlink == 0 && strings.EqualFold(filepath.Ext(d.Name()), ".srt") && !strings.HasPrefix(d.Name(), ".")
}

func stem(path string) string { return strings.TrimSuffix(path, filepath.Ext(path)) }

// attachSubtitles gives each .srt to the videos of the longest name it
// starts with, so "Film.Extended.en.srt" is never "Film"'s beside a
// "Film.Extended".
func attachSubtitles(videos []candidate, srts []string) {
	named := map[string][]int{}
	for i, v := range videos {
		named[stem(v.path)] = append(named[stem(v.path)], i)
	}
	for _, p := range srts {
		for name := stem(p); ; name = stem(name) {
			if is := named[name]; is != nil {
				for _, i := range is {
					videos[i].srts = append(videos[i].srts, p)
				}
				break
			}
			if filepath.Ext(name) == "" {
				break
			}
		}
	}
}

// bibliographic is each language with two ISO 639-2 codes: its terminology
// code, which MP4 uses, to its bibliographic one, which Matroska does.
var bibliographic = map[string]string{"bod": "tib", "ces": "cze", "cym": "wel", "deu": "ger", "ell": "gre", "eus": "baq", "fas": "per",
	"fra": "fre", "hye": "arm", "isl": "ice", "kat": "geo", "mkd": "mac", "mri": "mao", "msa": "may", "mya": "bur", "nld": "dut",
	"ron": "rum", "slk": "slo", "sqi": "alb", "zho": "chi"}

// subtitleTags reads what follows the video's name in an .srt's: its
// language as streams of this container are tagged, "" when it names none,
// and whether it is forced or for the hard of hearing. "hi" is Hindi, or,
// after a language, hearing impaired. Any other word is not a tag, so the
// file is not the video's subtitles.
func subtitleTags(tags, container string) (lang string, forced, sdh, ok bool) {
	if tags == "" {
		return "", false, false, true
	}
	words := strings.Split(strings.ToLower(tags), ".")
	if words[0] != "" {
		return "", false, false, false
	}
	for _, w := range words[1:] {
		switch {
		case w == "forced", w == "foreign":
			forced = true
		case w == "sdh", w == "cc", w == "hi" && lang != "":
			sdh = true
		default:
			t, err := language.Raw.Parse(w)
			if err != nil || lang != "" {
				return "", false, false, false
			}
			base, _, _ := t.Raw()
			lang = base.ISO3()
			for term, bib := range bibliographic {
				if lang == term || lang == bib {
					if lang = bib; container == "mp4" || container == "mov" {
						lang = term
					}
					break
				}
			}
		}
	}
	return lang, forced, sdh, true
}

// syncSubtitles makes the .srt files found beside a video its external
// tracks, those for the hard of hearing last, and reports whether that
// changed any. An unprobed file keeps those it has: a track would pass it
// off as probed.
func (s *Scanner) syncSubtitles(c candidate) (bool, error) {
	f, err := s.Files.FileByPath(c.path)
	if errors.Is(err, db.ErrNotFound) || err == nil && f.ProbedAt == nil {
		return false, nil
	} else if err != nil {
		return false, err
	}
	var ts []*mediafile.Track
	for _, p := range c.srts {
		lang, forced, sdh, ok := subtitleTags(strings.TrimPrefix(stem(p), stem(c.path)), f.Container)
		if !ok {
			continue
		}
		t := &mediafile.Track{Kind: mediafile.Subtitle, Codec: "subrip", Language: lang, IsForced: forced, SubtitleIsText: new(true), ExternalPath: p}
		if sdh {
			t.Title = "SDH"
		}
		ts = append(ts, t)
	}
	slices.SortFunc(ts, func(a, b *mediafile.Track) int {
		return cmp.Or(cmp.Compare(a.Title, b.Title), cmp.Compare(a.ExternalPath, b.ExternalPath))
	})
	return s.Files.ReplaceExternal(f.ID, ts)
}
