package diagnostics

import (
	"bytes"
	"context"
	"strings"
	"time"

	"github.com/rabbitears-media/server/server/internal/uid"
)

// row is one result row that keeps its columns' order in JSON.
type row []field

type field struct {
	key string
	val any
}

func (r row) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, f := range r {
		if i > 0 {
			b.WriteByte(',')
		}
		k, err := marshal(f.key)
		if err != nil {
			return nil, err
		}
		v, err := marshal(f.val)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// query runs q and returns its rows as the report shows them. A column
// aliased "kind:name" holds an id shown as kind's token, "path:name" a path
// shown tokenized; a column whose name ends in _at holds Unix milliseconds,
// shown as a UTC time. No other blob is shown.
func (r *Report) query(ctx context.Context, q string, args ...any) ([]row, error) {
	rows, err := r.src.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	out := []row{}
	for rows.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, err
		}
		rw := make(row, 0, len(cols))
		for i, c := range cols {
			rw = append(rw, r.cell(c, vals[i]))
		}
		out = append(out, rw)
	}
	return out, rows.Err()
}

func (r *Report) cell(col string, v any) field {
	kind, name, typed := strings.Cut(col, ":")
	if !typed {
		name = col
	}
	switch val := v.(type) {
	case []byte:
		if typed && kind != "path" && len(val) == 16 {
			return field{name, r.s.ID(kind, uid.ID(val))}
		}
		if typed && kind == "path" {
			return field{name, r.s.Path(string(val))}
		}
		return field{name, "[blob]"}
	case string:
		if typed && kind == "path" {
			return field{name, r.s.Path(val)}
		}
		return field{name, val}
	case int64:
		if strings.HasSuffix(name, "_at") {
			return field{name, time.UnixMilli(val).UTC()}
		}
	}
	return field{name, v}
}

// one is the first value of q, or nil.
func (r *Report) one(ctx context.Context, q string, args ...any) (any, error) {
	var v any
	err := r.src.DB.QueryRowContext(ctx, q, args...).Scan(&v)
	return v, err
}
