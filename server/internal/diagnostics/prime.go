package diagnostics

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/user"
	"path/filepath"
	"runtime/debug"
	"strings"

	"github.com/rabbitears-media/server/server/internal/uid"
)

// prime gives every object the report may name its token, records every
// name, email and host the scrubber must find in free text, and every
// folder and file path the server stores. Profiles are numbered oldest
// first, so the server's first admin is usually profile-1.
func (r *Report) prime(ctx context.Context) error {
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

// named reads rows of id, name and a second literal, such as an email,
// that stand for the object.
func (r *Report) named(ctx context.Context, kind, q string) error {
	rows, err := r.src.DB.QueryContext(ctx, q)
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
