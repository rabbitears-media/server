package diagnostics

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

var rlimits = map[string]int{"nofile": unix.RLIMIT_NOFILE, "nproc": unix.RLIMIT_NPROC, "as": unix.RLIMIT_AS, "data": unix.RLIMIT_DATA,
	"stack": unix.RLIMIT_STACK, "core": unix.RLIMIT_CORE}

func kernelLimits() map[string]any {
	out := map[string]any{}
	for _, f := range []string{"/proc/sys/fs/file-max", "/proc/sys/fs/file-nr", "/proc/sys/fs/inotify/max_user_watches",
		"/proc/sys/fs/inotify/max_user_instances"} {
		if b, err := os.ReadFile(f); err == nil { //nolint:gosec // fixed /proc and /sys files
			out[strings.TrimPrefix(f, "/proc/sys/")] = strings.TrimSpace(string(b))
		}
	}
	return out
}

func hostUptime() int64 {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	f, _ := strconv.ParseFloat(strings.Fields(string(b))[0], 64)
	return int64(f)
}

func openDescriptors(context.Context) ([]descriptor, error) {
	entries, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		return nil, err
	}
	var out []descriptor
	for _, e := range entries {
		target, err := os.Readlink(filepath.Join("/proc/self/fd", e.Name()))
		if err != nil {
			continue
		}
		switch {
		case strings.HasPrefix(target, "socket:"):
			out = append(out, descriptor{kind: "socket"})
		case strings.HasPrefix(target, "pipe:"):
			out = append(out, descriptor{kind: "pipe"})
		case strings.HasPrefix(target, "anon_inode:"):
			out = append(out, descriptor{kind: strings.Trim(strings.TrimPrefix(target, "anon_inode:"), "[]")})
		case strings.HasPrefix(target, "/dev/"):
			out = append(out, descriptor{kind: "device", path: target})
		default:
			out = append(out, descriptor{kind: "file", path: target})
		}
	}
	return out, nil
}

// statfs names the file system holding p and its mount point, from the
// mount table.
func statfs(p string, _ *unix.Statfs_t) row {
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		real = p
	}
	f, err := os.Open("/proc/self/mountinfo")
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	var mount, fstype, source string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		left, right, ok := strings.Cut(sc.Text(), " - ")
		lf, rf := strings.Fields(left), strings.Fields(right)
		if !ok || len(lf) < 5 || len(rf) < 2 {
			continue
		}
		mp := unescapeMount(lf[4])
		if (real == mp || strings.HasPrefix(real, strings.TrimSuffix(mp, "/")+"/")) && len(mp) >= len(mount) {
			mount, fstype, source = mp, rf[0], rf[1]
		}
	}
	return row{{"filesystem", fstype}, {"mount_point", mount}, {"mount_source_kind", sourceKind(source)}}
}

// sourceKind says what a mount comes from without naming it.
func sourceKind(s string) string {
	switch {
	case strings.HasPrefix(s, "//"):
		return "smb share"
	case strings.Contains(s, ":/"):
		return "nfs export"
	case strings.HasPrefix(s, "/dev/"):
		return "block device"
	}
	return s
}

func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// platformHardware lists every GPU the kernel shows, its device nodes with
// whether the process can open them, the GPU drivers loaded, and what
// nvidia-smi and vainfo say when present.
func platformHardware(ctx context.Context, _ *Report) map[string]any {
	out := map[string]any{}
	if b, err := os.ReadFile("/proc/cpuinfo"); err == nil {
		for line := range strings.Lines(string(b)) {
			if k, v, ok := strings.Cut(line, ":"); ok && (strings.TrimSpace(k) == "flags" || strings.TrimSpace(k) == "Features") {
				out["cpuFlags"] = strings.Fields(v)
				break
			}
		}
	}
	var gpus []map[string]any
	cards, _ := filepath.Glob("/sys/class/drm/card[0-9]*")
	for _, c := range cards {
		if strings.Contains(filepath.Base(c), "-") {
			continue // a connector, not a card
		}
		g := map[string]any{"card": filepath.Base(c)}
		for _, f := range []string{"vendor", "device", "subsystem_vendor", "subsystem_device", "class"} {
			if b, err := os.ReadFile(filepath.Join(c, "device", f)); err == nil { //nolint:gosec // a DRM card's sysfs files
				g[f] = strings.TrimSpace(string(b))
			}
		}
		if d, err := os.Readlink(filepath.Join(c, "device", "driver")); err == nil {
			g["driver"] = filepath.Base(d)
		}
		gpus = append(gpus, g)
	}
	out["drmCards"] = gpus
	var nodes []row
	devs, _ := filepath.Glob("/dev/dri/*")
	nv, _ := filepath.Glob("/dev/nvidia*")
	for _, d := range append(devs, nv...) {
		var st unix.Stat_t
		n := row{{"node", d}}
		if unix.Stat(d, &st) == nil {
			n = append(n, field{"mode", fmt.Sprintf("%#o", st.Mode&0o7777)}, field{"uid", st.Uid}, field{"gid", st.Gid})
		}
		fh, err := os.OpenFile(d, os.O_RDWR, 0) //nolint:gosec // device nodes under /dev
		if err == nil {
			_ = fh.Close()
		}
		n = append(n, field{"opens", err == nil})
		if err != nil {
			n = append(n, field{"open_error", err.Error()})
		}
		nodes = append(nodes, n)
	}
	out["deviceNodes"] = nodes
	if b, err := os.ReadFile("/proc/modules"); err == nil {
		var mods []string
		for line := range strings.Lines(string(b)) {
			name := strings.Fields(line)[0]
			for _, m := range []string{"i915", "xe", "amdgpu", "radeon", "nouveau", "nvidia", "v3d", "vc4", "panfrost", "lima", "rockchip", "mali"} {
				if name == m || strings.HasPrefix(name, m+"_") {
					mods = append(mods, name)
				}
			}
		}
		out["gpuKernelModules"] = mods
	}
	if v, err := command(ctx, "nvidia-smi", "--query-gpu=name,driver_version,memory.total,encoder.stats.sessionCount,utilization.encoder",
		"--format=csv"); err == nil || v != "" {
		out["nvidiaSmi"] = strings.Split(v, "\n")
	}
	for _, d := range devs {
		if strings.Contains(d, "renderD") {
			if v, err := command(ctx, "vainfo", "--display", "drm", "--device", d); err == nil || v != "" {
				out["vainfo "+d] = strings.Split(v, "\n")
			}
		}
	}
	return out
}
