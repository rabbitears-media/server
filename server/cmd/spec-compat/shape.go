package main

import (
	"fmt"
	"slices"
	"strings"
)

// shapePath is the replica's shape, which internal/replica's
// TestShapeFileIsCurrent keeps current. A released client deletes its
// replica when a table, view or column it shipped with is missing, so
// losing one loops it through download and delete.
const shapePath = "internal/replica/shape.txt"

type column struct{ kind, typ, pk string }

// parseShape maps "name.column" to its kind, declared type and key position.
func parseShape(data []byte) (map[string]column, error) {
	out := map[string]column{}
	for i, line := range strings.Split(string(data), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 5 {
			return nil, fmt.Errorf("%s:%d: want 5 tab-separated fields, got %q", shapePath, i+1, line)
		}
		out[f[1]+"."+f[2]] = column{kind: f[0], typ: f[3], pk: f[4]}
	}
	return out, nil
}

// shapeBreaks describes each table, view or column of previous that current
// lacks or changed, unless raised: a client floor rose, so no client still
// served holds the older replica's shape. A table among deprecated, the
// replica's deprecated views, may have become a view with its columns, which
// have no key: clients only read one, a snapshot replaces the replica whole,
// and no change is then sent for it.
func shapeBreaks(previous, current []byte, raised bool, deprecated []string) ([]string, error) {
	if previous == nil || raised {
		return nil, nil
	}
	was, err := parseShape(previous)
	if err != nil {
		return nil, fmt.Errorf("previous replica shape: %w", err)
	}
	is, err := parseShape(current)
	if err != nil {
		return nil, fmt.Errorf("current replica shape: %w", err)
	}
	const instead = "keep it (a dropped column can stay, filled with a constant) or raise a floor in info." + floorsExt + " in the same change"
	var out []string
	for name, w := range was {
		what := "replica " + w.kind + " column " + name
		i, ok := is[name]
		table, _, _ := strings.Cut(name, ".")
		retired := w.kind == "table" && i.kind == "view" && slices.Contains(deprecated, table)
		switch {
		case !ok:
			out = append(out, what+": removed; "+instead)
		case i.kind != w.kind && !retired:
			out = append(out, what+": changed from a "+w.kind+" to a "+i.kind+"; "+instead)
		case i.typ != w.typ:
			out = append(out, fmt.Sprintf("%s: type changed from %q to %q; %s", what, w.typ, i.typ, instead))
		case i.pk != w.pk && !retired:
			out = append(out, fmt.Sprintf("%s: primary-key position changed from %s to %s; %s", what, w.pk, i.pk, instead))
		}
	}
	slices.Sort(out)
	return out, nil
}
