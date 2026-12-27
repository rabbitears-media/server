package diagnostics

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"

	"github.com/rabbitears-media/server/server/internal/db"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// prime gives every object the report may name its token, records every
// name, email and host the scrubber must find in free text, and every
// folder and file path the server stores. Profiles are numbered oldest
// first, so the server's first admin is usually profile-1.
func (r *Report) prime(ctx context.Context) error {
	if err := r.vocabulary(ctx); err != nil {
		return fmt.Errorf("vocabulary: %w", err)
	}
	named := []struct{ kind, q string }{
		{"profile", `SELECT id, name, COALESCE(email, '') FROM account ORDER BY created_at, id`},
		{"household", `SELECT id, name, '' FROM household ORDER BY created_at, id`},
		{"device", `SELECT id, name, '' FROM device ORDER BY created_at, id`},
		{"device-link", `SELECT id, device_name, '' FROM device_link ORDER BY created_at, id`},
		{"library", `SELECT id, name, '' FROM library ORDER BY created_at, id`},
		{"sso", `SELECT id, name, client_id FROM sso_provider ORDER BY created_at, id`},
		{"extension", `SELECT id, name, slug FROM extension ORDER BY created_at, id`},
		{"webhook", `SELECT id, name, '' FROM webhook ORDER BY created_at, id`},
		{"station", `SELECT id, name, '' FROM station ORDER BY created_at, id`},
		{"playlist", `SELECT id, name, '' FROM playlist ORDER BY created_at, id`},
		{"api-key", `SELECT id, name, '' FROM api_key ORDER BY created_at, id`},
	}
	for _, n := range named {
		if err := r.named(ctx, n.kind, n.q); err != nil {
			return fmt.Errorf("%s names: %w", n.kind, err)
		}
	}
	var name string
	var serverID []byte
	if err := r.src.DB.QueryRowContext(ctx, `SELECT name, server_id FROM server_info`).Scan(&name, &serverID); err == nil {
		r.s.Name("server-name", name)
		if len(serverID) == 16 {
			r.s.ID("server", uid.ID(serverID))
		}
	}
	if err := r.folders(ctx); err != nil {
		return err
	}
	if err := r.titles(ctx); err != nil {
		return fmt.Errorf("recent titles: %w", err)
	}
	if host, err := os.Hostname(); err == nil {
		r.s.Name("server-host", host)
		short, _, _ := strings.Cut(host, ".")
		r.s.Name("server-host", short)
	}
	if u, err := user.Current(); err == nil {
		r.s.Name(r.s.Token("user", u.Username), u.Username)
		if u.Name != "" {
			r.s.Name(r.s.Token("user", u.Username), u.Name)
		}
	}
	if u, err := url.Parse(r.src.PublicURL); err == nil && u.Hostname() != "" {
		r.s.Name("public-host", u.Hostname())
	}
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, d := range bi.Deps {
			if host, _, _ := strings.Cut(d.Path, "/"); strings.Contains(host, ".") {
				r.s.KeepHost(host)
			}
		}
	}
	return nil
}

// appWords are the names the apps give the kinds of library, which a
// library is often named after.
var appWords = []string{"movies", "shows", "tv shows", "tv", "music", "youtube", "videos"}

// schemaLiteral is a value the schema itself names, as in a CHECK's list.
var schemaLiteral = regexp.MustCompile(`'([a-z][a-z0-9_.]*)'`)

// vocabulary records the server's own words, so a name equal to one, such
// as a library called Movies, does not rewrite them: its tables and views,
// the values its schema names, such as the kinds of library and item, and
// appWords, each also with an s.
func (r *Report) vocabulary(ctx context.Context) error {
	defs, err := collect(ctx, r, func(s db.Scanner) ([2]string, error) {
		var d [2]string
		return d, s.Scan(&d[0], &d[1])
	}, `SELECT name, COALESCE(sql, '') FROM sqlite_schema`)
	if err != nil {
		return err
	}
	words := slices.Clone(appWords)
	for _, d := range defs {
		words = append(words, d[0])
		for _, m := range schemaLiteral.FindAllStringSubmatch(d[1], -1) {
			words = append(words, m[1])
		}
	}
	for _, w := range words {
		r.s.Vocabulary(w, w+"s")
	}
	return nil
}

// named reads rows of id, name and a second literal, such as an email,
// that stand for the object. A table a database older than the server
// lacks holds no names.
func (r *Report) named(ctx context.Context, kind, q string) error {
	rows, err := r.src.DB.QueryContext(ctx, q)
	if err != nil && strings.Contains(err.Error(), "no such table") {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id uid.ID
		var name, other string
		if err := rows.Scan(&id, &name, &other); err != nil {
			return err
		}
		tok := r.s.ID(kind, id)
		r.s.Name(tok, name)
		if strings.Contains(other, "@") {
			r.s.Name(tok+"-email", other)
		} else if other != "" {
			r.s.Name(tok+"-"+"name", other)
		}
	}
	return rows.Err()
}

// folders makes each library folder, the data folder and the database's
// folder a root, and records every stored path under them.
func (r *Report) folders(ctx context.Context) error {
	rows, err := r.src.DB.QueryContext(ctx, `SELECT f.library_id, f.path FROM library_folder f JOIN library l ON l.id = f.library_id
		ORDER BY l.created_at, l.id, f.created_at, f.id`)
	if err != nil {
		return fmt.Errorf("library folders: %w", err)
	}
	seen := map[uid.ID]int{}
	for rows.Next() {
		var lib uid.ID
		var p string
		if err := rows.Scan(&lib, &p); err != nil {
			_ = rows.Close()
			return err
		}
		seen[lib]++
		tok := r.s.ID("library", lib)
		if n := seen[lib]; n > 1 {
			tok = fmt.Sprintf("%s-f%d", tok, n)
		}
		r.s.Root(filepath.Clean(p), tok)
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if r.src.DataDir != "" {
		r.s.Root(filepath.Clean(r.src.DataDir), "data")
	}
	if r.src.DBPath != "" {
		r.s.Root(filepath.Dir(r.src.DBPath), "database")
	}
	for _, q := range []string{`SELECT path FROM media_file`, `SELECT path FROM item WHERE path IS NOT NULL`} {
		rows, err := r.src.DB.QueryContext(ctx, q)
		if err != nil {
			return fmt.Errorf("stored paths: %w", err)
		}
		for rows.Next() {
			var p string
			if err := rows.Scan(&p); err != nil {
				_ = rows.Close()
				return err
			}
			r.s.Known(p)
		}
		if err := rows.Close(); err != nil {
			return err
		}
	}
	return nil
}
