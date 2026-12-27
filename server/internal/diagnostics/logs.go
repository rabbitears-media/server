package diagnostics

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rabbitears-media/server/server/internal/logstore"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// The server log holds every WARN and ERROR it has room for, then INFO,
// in serverLogBytes, each read from the newest serverLogFetch of its kind;
// the client log holds the newest clientLogMax entries.
const (
	serverLogFetch = 20000
	clientLogMax   = 2000
)

var serverLogBytes = 4 << 20

// attrStart is where the Handler's key=value attributes, appended to a
// stored message, begin.
var attrStart = regexp.MustCompile(` ([a-z][a-z0-9_.]*)=`)

// logAttrs are the attributes the server's log calls pass that the report
// keeps, scrubbed; any other, such as title, collection or release, which
// name media, shows as removed. A new attribute is removed until it is
// listed here.
var logAttrs = map[string]bool{
	"err": true, "stderr": true, "method": true, "path": true, "to": true, "copy": true, "database": true, "size_bytes": true,
	"chapter": true, "folded_id": true, "item_id": true, "album_id": true, "watch_together_id": true, "action_id": true,
	"library": true, "task": true, "from": true, "issuer": true, "provider": true, "reason": true, "extension": true,
	"device_id": true, "entries": true, "budget": true, "free": true, "session_id": true,
}

// logTemplates rewrite messages that carry what a person typed.
var logTemplates = []struct {
	re   *regexp.Regexp
	repl string
}{
	{regexp.MustCompile(`^Failed sign-in for .* on .*$`), "Failed sign-in for [email] on [device name]"},
}

// apiSegment is a word of the API's own paths; any other segment of a
// request path is a value someone chose.
var apiSegment = regexp.MustCompile(`^(?:[a-z][a-z0-9-]*|v\d+|[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$`)

// collectServerLog takes errors first: every WARN and ERROR, newest first
// while they fit, then the newest INFO and DEBUG in the room left, written
// in time order.
func collectServerLog(ctx context.Context, r *Report) (any, error) {
	type line struct {
		e    *logstore.Entry
		text string
	}
	var lines []line
	used := 0
	take := func(minLevel string, levels ...string) error {
		entries, err := logstore.New(r.src.DB).List(logstore.Filter{MinLevel: minLevel, Limit: serverLogFetch})
		if err != nil {
			return err
		}
		for _, e := range entries {
			if e.Client != nil || e.Source == logstore.ClientSource || !slices.Contains(levels, e.Level) {
				continue
			}
			if ctx.Err() != nil {
				return ctx.Err()
			}
			t := r.serverLine(e)
			if used+len(t)+1 > serverLogBytes {
				return nil
			}
			used += len(t) + 1
			lines = append(lines, line{e, t})
		}
		return nil
	}
	if err := take("warn", "warn", "error"); err != nil {
		return nil, err
	}
	if err := take("debug", "info", "debug"); err != nil {
		return nil, err
	}
	slices.SortFunc(lines, func(a, b line) int {
		return cmp.Or(a.e.At.Compare(b.e.At), bytes.Compare(a.e.ID[:], b.e.ID[:]))
	})
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.text)
		b.WriteByte('\n')
	}
	return scrubbed(b.String()), nil
}

// identifier is a client's context written as code names it, as home or
// playback.start: no stored name is looked for in it.
var identifier = regexp.MustCompile(`^[A-Za-z0-9_.:/-]+$`)

func collectClientLog(ctx context.Context, r *Report) (any, error) {
	entries, err := logstore.New(r.src.DB).List(logstore.Filter{Source: logstore.ClientSource, Limit: clientLogMax})
	if err != nil {
		return nil, err
	}
	var lines []string
	for _, e := range entries {
		var b strings.Builder
		fmt.Fprintf(&b, "%s %s", stamp(e.At), r.s.Plain(strings.ToUpper(e.Level)))
		if c := e.Client; c != nil {
			where := r.s.Text(oneLine(c.Context))
			if identifier.MatchString(c.Context) {
				where = r.s.Plain(c.Context)
			}
			fmt.Fprintf(&b, " %s | device %s | profile %s | context: %s", r.s.Plain(c.Platform+" "+c.AppVersion+" on "+c.OSVersion),
				r.optToken("device", c.DeviceID), r.optToken("profile", c.ProfileID), where)
			fmt.Fprintf(&b, " | %s", r.s.Text(oneLine(e.Message)))
			if c.Detail != "" {
				fmt.Fprintf(&b, " | detail: %s", r.s.Text(oneLine(c.Detail)))
			}
		} else {
			fmt.Fprintf(&b, " | %s", r.s.Text(oneLine(e.Message)))
		}
		lines = append(lines, b.String())
	}
	return scrubbed(joinOldestFirst(lines)), nil
}

// titles records the titles of what recent sessions played, and their
// shows', so a client's free text naming them is scrubbed. Short one-word
// titles, such as Up or It, are left out: replacing them would shred every
// line.
func (r *Report) titles(ctx context.Context) error {
	rows, err := r.src.DB.QueryContext(ctx, `SELECT i.id, i.parsed_title, COALESCE(m.title, '') FROM item i
		LEFT JOIN item_metadata m ON m.item_id = i.id
		WHERE i.id IN (SELECT item_id FROM playback_session ORDER BY started_at DESC LIMIT 200)
		OR i.id IN (SELECT parent_id FROM item WHERE id IN (SELECT item_id FROM playback_session ORDER BY started_at DESC LIMIT 200))
		OR i.id IN (SELECT p.parent_id FROM item p WHERE p.id IN (SELECT parent_id FROM item WHERE id IN (SELECT item_id FROM playback_session ORDER BY started_at DESC LIMIT 200)))`)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id uid.ID
		var parsed, title string
		if err := rows.Scan(&id, &parsed, &title); err != nil {
			return err
		}
		tok := r.s.ID("item", id)
		for _, t := range []string{parsed, title} {
			if len(strings.Fields(t)) >= 2 || utf8.RuneCountInString(t) >= 10 {
				r.s.Name(tok, t)
			}
		}
	}
	return rows.Err()
}

func (r *Report) optToken(kind string, id *uid.ID) string {
	if id == nil {
		return "gone"
	}
	return r.s.ID(kind, *id)
}

func stamp(t time.Time) string { return t.UTC().Format("2006-01-02T15:04:05.000Z") }

func oneLine(s string) string { return strings.NewReplacer("\r", `\r`, "\n", `\n`).Replace(s) }

func joinOldestFirst(lines []string) string {
	var b strings.Builder
	for i := len(lines) - 1; i >= 0; i-- {
		b.WriteString(lines[i])
		b.WriteByte('\n')
	}
	return b.String()
}

// serverLine is one server entry, scrubbed part by part: its references by
// token, its message and each attribute logAttrs keeps by Text, every
// other attribute removed.
func (r *Report) serverLine(e *logstore.Entry) string {
	msg := e.Message
	if e.Parts != nil {
		var b strings.Builder
		for _, p := range e.Parts {
			if p.Ref == nil {
				b.WriteString(p.Text)
				continue
			}
			tok := r.s.ID(refKinds[p.Ref.Kind], p.Ref.ID)
			if tok == p.Ref.ID.String() && p.Ref.Name != "" { // the reporting admin
				tok = p.Ref.Name + " [" + tok + "]"
			}
			b.WriteString(tok)
		}
		msg = b.String()
	}
	head, attrs := splitAttrs(msg)
	for _, t := range logTemplates {
		head = t.re.ReplaceAllString(head, t.repl)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s %s %s", stamp(e.At), strings.ToUpper(e.Level), r.s.Plain(e.Source), r.s.Text(oneLine(head)))
	for _, a := range attrs {
		v := a[1]
		switch {
		case !logAttrs[a[0]]:
			v = "[removed]"
		case a[0] == "path" && strings.HasPrefix(v, "/api/"):
			v = apiPath(v)
		default:
			v = r.s.Text(v)
		}
		fmt.Fprintf(&b, " %s=%s", a[0], oneLine(v))
	}
	if e.SessionID != nil {
		fmt.Fprintf(&b, " | session %s", r.s.ID("session", *e.SessionID))
	}
	if e.ItemID != nil {
		fmt.Fprintf(&b, " | item %s", r.s.ID("item", *e.ItemID))
	}
	if e.TranscodeReason != "" {
		fmt.Fprintf(&b, " | reason: %s", r.s.Text(oneLine(e.TranscodeReason)))
	}
	if e.FFmpegCommand != "" {
		fmt.Fprintf(&b, " | ffmpeg: %s", r.s.Text(oneLine(e.FFmpegCommand)))
	}
	return b.String()
}

var refKinds = map[logstore.Kind]string{
	logstore.Profile: "profile", logstore.Household: "household", logstore.Device: "device", logstore.DeviceLink: "device-link",
	logstore.Library: "library", logstore.Session: "session", logstore.Task: "task", logstore.Conversion: "conversion",
	logstore.SSOProvider: "sso", logstore.APIKey: "api-key",
}

// splitAttrs parses the key=value attributes the Handler appended to a
// message. A value runs to the next key, so a value holding " word=" is
// split there, and the part after it is removed as an unknown attribute:
// more is hidden, never less.
func splitAttrs(msg string) (string, [][2]string) {
	locs := attrStart.FindAllStringSubmatchIndex(msg, -1)
	if locs == nil {
		return msg, nil
	}
	head := msg[:locs[0][0]]
	var attrs [][2]string
	for i, l := range locs {
		end := len(msg)
		if i+1 < len(locs) {
			end = locs[i+1][0]
		}
		attrs = append(attrs, [2]string{msg[l[2]:l[3]], msg[l[1]:end]})
	}
	return head, attrs
}

// apiPath is a request path with every segment that is not the API's own
// word or an id shown as {value}: a code or key typed into a URL.
func apiPath(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		if s != "" && !apiSegment.MatchString(s) {
			parts[i] = "{value}"
		}
	}
	return strings.Join(parts, "/")
}
