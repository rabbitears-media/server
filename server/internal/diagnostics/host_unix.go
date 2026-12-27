package diagnostics

import (
	"context"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// descriptor is one open descriptor of the process.
type descriptor struct {
	kind, path string
}

// descriptors counts the process's open descriptors by kind, its files and
// folders by the root they are under, and those whose path is gone, such
// as on a volume unmounted while open.
func (r *Report) descriptors(ctx context.Context) map[string]any {
	ds, err := openDescriptors(ctx)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	kinds, roots := map[string]int{}, map[string]int{}
	gone := 0
	for _, d := range ds {
		kinds[d.kind]++
		if d.path == "" || !strings.HasPrefix(d.path, "/") {
			continue
		}
		if strings.HasSuffix(d.path, " (deleted)") {
			gone++
			continue
		}
		if _, err := os.Stat(d.path); err != nil {
			gone++
		}
		p := r.s.Path(d.path)
		root, _, ok := strings.Cut(p, ":")
		if !ok || strings.HasPrefix(p, "/") {
			root = "other"
		}
		roots[root]++
	}
	return map[string]any{"total": len(ds), "byKind": kinds, "pathsByRoot": roots, "pathGone": gone}
}

func limits() map[string]any {
	out := map[string]any{}
	for name, res := range rlimits {
		var l unix.Rlimit
		if unix.Getrlimit(res, &l) == nil {
			out[name] = map[string]uint64{"soft": l.Cur, "hard": l.Max}
		}
	}
	for k, v := range kernelLimits() {
		out[k] = v
	}
	return out
}
