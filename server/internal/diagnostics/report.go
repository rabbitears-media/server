// Package diagnostics writes the report an admin hands to whoever helps
// them: one zip of plain text and JSON about the server, its host, its
// libraries and its recent playback, with everything that identifies the
// admin, their network or their people replaced by stable tokens. It reads
// the database and the host directly, so the command line can write it
// for a server that will not start.
package diagnostics

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/rabbitears-media/server/server/internal/playback"
	"github.com/rabbitears-media/server/server/internal/scan"
	"github.com/rabbitears-media/server/server/internal/transcode"
	"github.com/rabbitears-media/server/server/internal/transcode/hwaccel"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// Format is the version of the report's layout, raised when a file's
// meaning changes.
const Format = 2

// Admin is who asked for the report; they keep their own name, email and
// id in it.
type Admin struct {
	ID          uid.ID
	Name, Email string
}

// Sources is what a report reads. The live sources are nil when the
// command line writes it without a running server.
type Sources struct {
	DB        *sql.DB
	DBPath    string
	DataDir   string
	PublicURL string
	Port      int
	Version   string
	// Admin is nil from the command line: every profile is anonymized.
	Admin *Admin
	// Started is when the server started; zero without one.
	Started   time.Time
	Engine    *transcode.Manager
	Decisions *playback.Recent
	Watcher   *scan.Watcher
	// Accel and Boot are the hardware as probed and the boot check; nil for
	// this host's, probed when the report asks if nothing has yet.
	Accel *hwaccel.State
	Boot  *transcode.BootCheck
}

// section is one file of the report.
type section struct {
	file, about string
	collect     func(ctx context.Context, r *Report) (any, error)
	// limit bounds the file's bytes, timeout the collector's time; zero
	// takes the defaults.
	limit   int
	timeout time.Duration
	// technical marks what the host and ffmpeg print about themselves,
	// scrubbed by pattern alone (Plain): a stored name such as a host
	// called m4 must not rewrite a chip's.
	technical bool
}

// fixed is the report's own text, such as a section's about, which no
// scrubbing rewrites.
type fixed string

// fixedMark tells scrubJSON a string is fixed; it is random, so no stored
// value can pass as one.
var fixedMark = func() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "\x01" + hex.EncodeToString(b) + "\x01"
}()

func (f fixed) MarshalJSON() ([]byte, error) { return marshal(fixedMark + string(f)) }

// scrubbed is text a collector has scrubbed part by part, each part by the
// rule that fits it; encode writes it as it is.
type scrubbed string

const (
	defaultLimit   = 1 << 20
	defaultTimeout = 30 * time.Second
)

// Report is one report being written: its sources and its scrubber.
type Report struct {
	src Sources
	s   *Scrubber
	now time.Time
}

// New prepares a report, reading every name, email and path the scrubber
// must recognize. Its error means no report can be written safely.
func New(ctx context.Context, src Sources) (*Report, error) {
	var keep []string
	if a := src.Admin; a != nil {
		keep = []string{a.ID.String(), a.Name, a.Email}
	}
	r := &Report{src: src, s: NewScrubber(keep...), now: time.Now().UTC()}
	if err := r.prime(ctx); err != nil {
		return nil, fmt.Errorf("diagnostic report: %w", err)
	}
	return r, nil
}

// FileName is the report's file name, of its time in UTC.
func (r *Report) FileName() string {
	return "rabbit-ears-report-" + r.now.Format("20060102T150405Z") + ".zip"
}

type manifestSection struct {
	File  string `json:"file"`
	About fixed  `json:"about"`
	OK    bool   `json:"ok"`
	// Partial is a section written with what could be read, its failures
	// named inside it.
	Partial bool   `json:"partial,omitempty"`
	Error   string `json:"error,omitempty"`
	Bytes   int    `json:"bytes"`
	Cut     bool   `json:"truncated,omitempty"`
	TookMs  int64  `json:"tookMs"`
}

type manifest struct {
	Format      int               `json:"format"`
	GeneratedAt time.Time         `json:"generatedAt"`
	Version     string            `json:"serverVersion"`
	Commit      string            `json:"commit,omitempty"`
	Offline     bool              `json:"offline"`
	ByAdmin     string            `json:"generatedBy"`
	Sections    []manifestSection `json:"sections"`
}

type file struct {
	name string
	body []byte
}

// Write runs every collector and writes the zip to w: README.txt, then
// manifest.json, then each section. A collector that fails or overruns its
// time is recorded in the manifest and the rest go on.
func (r *Report) Write(ctx context.Context, w io.Writer) error {
	m := manifest{Format: Format, GeneratedAt: r.now, Version: r.src.Version, Commit: commit(), Offline: r.src.Engine == nil,
		ByAdmin: "command line"}
	if a := r.src.Admin; a != nil {
		m.ByAdmin = fmt.Sprintf("%s <%s> (%s)", a.Name, a.Email, a.ID)
	}
	var files []file
	for _, sec := range sections {
		began := time.Now()
		v, err := r.run(ctx, sec)
		ms := manifestSection{File: sec.file, About: fixed(sec.about), OK: err == nil, Partial: err != nil && v != nil}
		if err != nil {
			ms.Error = r.s.Text(err.Error())
		}
		if v != nil {
			body, cut, berr := r.encode(v, cmpLimit(sec.limit), sec.technical)
			if berr != nil {
				ms.OK, ms.Error = false, r.s.Text(berr.Error())
			} else {
				files = append(files, file{sec.file, body})
				ms.Bytes, ms.Cut = len(body), cut
			}
		}
		ms.TookMs = time.Since(began).Milliseconds()
		m.Sections = append(m.Sections, ms)
	}
	man, _, err := r.encode(m, 0, false)
	if err != nil {
		return err
	}
	// The README is constant text but for the manifest's errors, which
	// are scrubbed already.
	readme := []byte(readmeText(m))
	z := zip.NewWriter(w)
	for _, f := range append([]file{{"README.txt", readme}, {"manifest.json", man}}, files...) {
		fw, err := z.CreateHeader(&zip.FileHeader{Name: f.name, Method: zip.Deflate, Modified: r.now})
		if err != nil {
			return err
		}
		if _, err := fw.Write(f.body); err != nil {
			return err
		}
	}
	return z.Close()
}

func cmpLimit(n int) int {
	if n == 0 {
		return defaultLimit
	}
	return n
}

// run calls the section's collector under its timeout. A collector still
// running at the deadline is abandoned; its commands end with ctx.
func (r *Report) run(ctx context.Context, sec section) (v any, err error) {
	timeout := sec.timeout
	if timeout == 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	type result struct {
		v   any
		err error
	}
	done := make(chan result, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				done <- result{nil, fmt.Errorf("collector panicked: %v", p)}
			}
		}()
		v, err := sec.collect(ctx, r)
		done <- result{v, err}
	}()
	select {
	case res := <-done:
		return res.v, res.err
	case <-ctx.Done():
		return nil, fmt.Errorf("gave up after %s: %w", timeout, ctx.Err())
	}
}

// encode is v as the report writes it, scrubbed: a string as text, any
// other value as indented JSON with every string in it scrubbed; technical
// ones by pattern alone. Text past limit is cut at a line's end and marked;
// zero is no limit.
func (r *Report) encode(v any, limit int, technical bool) ([]byte, bool, error) {
	var out []byte
	switch t := v.(type) {
	case scrubbed:
		out = []byte(t)
	case string:
		if technical {
			out = []byte(r.s.Plain(t))
		} else {
			out = []byte(r.s.Text(t))
		}
	default:
		raw, err := marshal(v)
		if err != nil {
			return nil, false, err
		}
		clean, err := r.scrubJSON(raw, technical)
		if err != nil {
			return nil, false, err
		}
		var b bytes.Buffer
		if err := json.Indent(&b, clean, "", "  "); err != nil {
			return nil, false, err
		}
		b.WriteByte('\n')
		out = b.Bytes()
	}
	if limit == 0 || len(out) <= limit {
		return out, false, nil
	}
	cut := out[:limit]
	if i := bytes.LastIndexByte(cut, '\n'); i > 0 {
		cut = cut[:i+1]
	}
	return append(cut, fmt.Sprintf("[cut at %d bytes]\n", limit)...), true, nil
}

func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	err := e.Encode(v)
	return bytes.TrimSpace(b.Bytes()), err
}

// scrubJSON scrubs every string of compact JSON, keeping the document's
// order: a value through Text, or through Plain when technical; a key, one
// of the report's own names or a value tokenized already, through Plain; a
// fixed string not at all.
func (r *Report) scrubJSON(raw []byte, technical bool) ([]byte, error) {
	var b bytes.Buffer
	for i := 0; i < len(raw); {
		if raw[i] != '"' {
			b.WriteByte(raw[i])
			i++
			continue
		}
		j := i + 1
		for ; j < len(raw) && raw[j] != '"'; j++ {
			if raw[j] == '\\' {
				j++
			}
		}
		if j >= len(raw) {
			return nil, errors.New("unterminated string")
		}
		var s string
		if err := json.Unmarshal(raw[i:j+1], &s); err != nil {
			return nil, err
		}
		key := j+1 < len(raw) && raw[j+1] == ':'
		switch {
		case strings.HasPrefix(s, fixedMark):
			s = s[len(fixedMark):]
		case key || technical:
			s = r.s.Plain(s)
		default:
			s = r.s.Text(s)
		}
		q, err := marshal(s)
		if err != nil {
			return nil, err
		}
		b.Write(q)
		i = j + 1
	}
	return b.Bytes(), nil
}

func readmeText(m manifest) string {
	var b strings.Builder
	b.WriteString(`Rabbit Ears diagnostic report

This archive describes one Rabbit Ears server so someone helping its admin
can find what is wrong. Every file is plain text or JSON.

What was removed or replaced
- Names and emails of every profile, other admins included, and their ids,
  appear as tokens such as profile-3. Only the admin who made the report
  keeps their own name, email and id.
- Device names, household names, library names, station, playlist and
  webhook names, single sign-on providers and extension names appear as
  tokens such as device-7 or library-2.
- The server's name, id, public address, host names and domains appear as
  tokens such as host-1.
- IP addresses appear as tokens such as lan-ip-4 (IPv4 private, net-1),
  which keep the address family, its kind (loopback, link-local, private,
  cgnat, ula, public) and which network it shares with others. Ports stay.
  MAC addresses appear as mac-1.
- Paths inside libraries, home folders and the data folder appear as
  library-2:/dir-14/file-1203.mkv: depth, the library and the extension
  stay; folder and file names do not.
- Media titles, people's names, playlist contents, reviews and searches are
  not included.
- Passwords, API keys, tokens, session keys, join codes, provider keys,
  client secrets, mail credentials, webhook addresses and the TLS key are
  never included; the report says only whether each is set.
- Times are in UTC.
- A section that could read only part of the database, as one older or
  newer than the server, is marked partial and names each failed query in
  failedQueries.

What was kept
- Versions, the operating system, the hardware and what ffmpeg can do.
- Technical facts of media files: containers, codecs, profiles, levels, bit
  depth, HDR, resolution, frame rate, bitrate, audio layouts, subtitle
  formats, durations and sizes.
- Settings, permissions, counts, recent sessions, tasks and log lines, with
  the replacements above.

Free text such as log lines and errors is scrubbed by pattern and by a list
of every name the server knows. A name is replaced only where it stands as
a whole word, with no letter or digit on either side; one shorter than four
characters, such as a host called m4, only in the case it was stored in. A
name that is one of the server's own words, such as a library called
Movies, is not replaced. hardware.json and ffmpeg.json, which hold what the
host and ffmpeg print about themselves, are scrubbed by pattern alone, so a
name cannot rewrite a chip's. A name the server never stored, such as a
file name inside an error from another program, can slip through. Skim the
files before posting them publicly.

Files
`)
	for _, s := range m.Sections {
		status := "ok"
		if !s.OK {
			status = "failed: " + s.Error
		}
		fmt.Fprintf(&b, "- %s: %s (%s)\n", s.File, s.About, status)
	}
	return b.String()
}
