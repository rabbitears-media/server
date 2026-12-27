package diagnostics

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

var rlimits = map[string]int{"nofile": unix.RLIMIT_NOFILE, "nproc": unix.RLIMIT_NPROC, "as": unix.RLIMIT_AS, "data": unix.RLIMIT_DATA,
	"stack": unix.RLIMIT_STACK, "core": unix.RLIMIT_CORE}

func kernelLimits() map[string]any {
	out := map[string]any{}
	for _, k := range []string{"kern.maxfiles", "kern.maxfilesperproc", "kern.num_files"} {
		if v, err := unix.SysctlUint32(k); err == nil {
			out[k] = v
		}
	}
	return out
}

func hostUptime() int64 {
	tv, err := unix.SysctlTimeval("kern.boottime")
	if err != nil {
		return 0
	}
	return int64(time.Since(time.Unix(tv.Unix())).Seconds())
}

// openDescriptors reads lsof's fields for this process: the type, and the
// name of files and folders.
func openDescriptors(ctx context.Context) ([]descriptor, error) {
	v, err := command(ctx, "lsof", "-n", "-P", "-p", strconv.Itoa(unixPid()), "-F", "ftn")
	if err != nil && v == "" {
		return nil, err
	}
	var out []descriptor
	var cur *descriptor
	for line := range strings.Lines(v) {
		line = strings.TrimRight(line, "\n")
		if line == "" {
			continue
		}
		switch line[0] {
		case 'f':
			fd := line[1:]
			if _, err := strconv.Atoi(fd); err != nil {
				cur = nil // cwd, txt and other non-descriptors
				continue
			}
			out = append(out, descriptor{})
			cur = &out[len(out)-1]
		case 't':
			if cur != nil {
				cur.kind = line[1:]
			}
		case 'n':
			if cur != nil && (cur.kind == "REG" || cur.kind == "DIR") {
				cur.path = line[1:]
			}
		}
	}
	return out, nil
}

func unixPid() int { return unix.Getpid() }

func statfs(_ string, st *unix.Statfs_t) row {
	return row{{"filesystem", unix.ByteSliceToString(st.Fstypename[:])}, {"mount_point", unix.ByteSliceToString(st.Mntonname[:])}}
}

// gpuKeys are system_profiler's facts of a GPU; the rest, such as its
// displays and their serial numbers, are left out.
var gpuKeys = []string{"sppci_model", "sppci_cores", "sppci_device_type", "sppci_bus", "spdisplays_vendor", "spdisplays_mtlgpufamilysupport",
	"spdisplays_metal", "spdisplays_vram", "spdisplays_vram_shared"}

func platformHardware(ctx context.Context, _ *Report) map[string]any {
	out := map[string]any{}
	sys := map[string]any{}
	for _, k := range []string{"hw.model", "machdep.cpu.brand_string", "hw.optional.arm64"} {
		if v, err := unix.Sysctl(k); err == nil {
			sys[k] = v
		}
	}
	for _, k := range []string{"hw.ncpu", "hw.perflevel0.physicalcpu", "hw.perflevel1.physicalcpu", "hw.optional.arm.FEAT_BF16"} {
		if v, err := unix.SysctlUint32(k); err == nil {
			sys[k] = v
		}
	}
	out["sysctl"] = sys
	v, err := command(ctx, "system_profiler", "-json", "SPDisplaysDataType")
	if err != nil {
		out["gpuError"] = err.Error()
		return out
	}
	var doc map[string][]map[string]any
	if err := json.Unmarshal([]byte(v), &doc); err != nil {
		out["gpuError"] = err.Error()
		return out
	}
	var gpus []map[string]any
	for _, g := range doc["SPDisplaysDataType"] {
		kept := map[string]any{}
		for _, k := range gpuKeys {
			if x, ok := g[k]; ok {
				kept[k] = x
			}
		}
		gpus = append(gpus, kept)
	}
	out["gpus"] = gpus
	return out
}
