package diagnostics

import (
	"bytes"
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"runtime/debug"
	"runtime/pprof"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/rabbitears-media/server/server/internal/discovery"
	"github.com/rabbitears-media/server/server/internal/playback"
	"github.com/rabbitears-media/server/server/internal/sysinfo"
	"github.com/rabbitears-media/server/server/internal/transcode"
)

// commandTimeout bounds each outside command a collector runs.
const commandTimeout = 15 * time.Second

// command runs name at low priority and returns what it printed, stderr
// after stdout.
func command(ctx context.Context, name string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	if _, err := exec.LookPath(name); err != nil {
		return "", err
	}
	var out bytes.Buffer
	cmd := exec.CommandContext(ctx, "nice", append([]string{"-n", "10", name}, args...)...) //nolint:gosec // fixed tools and arguments
	cmd.Stdout, cmd.Stderr = &out, &out
	err := cmd.Run()
	return strings.TrimSpace(out.String()), err
}

func commit() string {
	bi, ok := debug.ReadBuildInfo()
	if !ok {
		return ""
	}
	for _, s := range bi.Settings {
		if s.Key == "vcs.revision" {
			return s.Value
		}
	}
	return ""
}

func collectBuild(ctx context.Context, r *Report) (any, error) {
	out := map[string]any{"version": r.src.Version, "commit": commit(), "go": runtime.Version(), "os": runtime.GOOS, "arch": runtime.GOARCH,
		"cpus": runtime.NumCPU(), "gomaxprocs": runtime.GOMAXPROCS(0), "goroutines": runtime.NumGoroutine(), "offline": r.src.Engine == nil}
	if bi, ok := debug.ReadBuildInfo(); ok {
		settings := map[string]string{}
		for _, s := range bi.Settings {
			if strings.HasPrefix(s.Key, "vcs.") || s.Key == "CGO_ENABLED" || s.Key == "-trimpath" || s.Key == "GOARCH" || s.Key == "GOOS" {
				settings[s.Key] = s.Value
			}
		}
		out["buildSettings"] = settings
	}
	var u unix.Utsname
	if unix.Uname(&u) == nil {
		out["kernel"] = map[string]string{"sysname": unix.ByteSliceToString(u.Sysname[:]), "release": unix.ByteSliceToString(u.Release[:]),
			"version": unix.ByteSliceToString(u.Version[:]), "machine": unix.ByteSliceToString(u.Machine[:])}
	}
	out["osRelease"] = osRelease(ctx)
	out["container"] = container()
	exe, _ := os.Executable()
	out["executable"] = r.s.Path(exe)
	out["packaging"] = packaging(exe)
	now := time.Now()
	if !r.src.Started.IsZero() {
		out["serverUptimeSeconds"] = int64(now.Sub(r.src.Started).Seconds())
		out["serverStartedAt"] = r.src.Started.UTC()
	}
	out["hostUptimeSeconds"] = hostUptime()
	out["process"] = map[string]any{"pid": os.Getpid(), "uid": os.Getuid(), "gid": os.Getgid(), "euid": os.Geteuid(), "egid": os.Getegid(),
		"groups": groups(), "umask": umask()}
	out["limits"] = limits()
	out["descriptors"] = r.descriptors(ctx)
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	out["memory"] = map[string]any{"heapAllocBytes": m.HeapAlloc, "heapSysBytes": m.HeapSys, "sysBytes": m.Sys, "heapObjects": m.HeapObjects,
		"stackInuseBytes": m.StackInuse, "numGC": m.NumGC, "pauseTotalMs": m.PauseTotalNs / 1e6, "gcCPUFraction": m.GCCPUFraction}
	if f, err := sysinfo.New().Sample(r.src.DataDir); err == nil || f.Cores > 0 {
		out["host"] = map[string]any{"cpuPercent": f.CPUPercent, "memoryUsedBytes": f.MemoryUsed, "memoryTotalBytes": f.MemoryTotal,
			"dataDiskFreeBytes": f.DiskFree, "dataDiskTotalBytes": f.DiskTotal}
	}
	return out, nil
}

func umask() string {
	m := unix.Umask(0)
	unix.Umask(m)
	return fmt.Sprintf("%#o", m)
}

func collectGoroutines(_ context.Context, r *Report) (any, error) {
	if r.src.Engine == nil {
		return nil, errors.New("no running server: only a running server's goroutines tell anything")
	}
	var b bytes.Buffer
	if err := pprof.Lookup("goroutine").WriteTo(&b, 2); err != nil {
		return nil, err
	}
	return b.String(), nil
}

// osRelease names the operating system's release.
func osRelease(ctx context.Context) string {
	if runtime.GOOS == "darwin" {
		v, _ := command(ctx, "sw_vers", "-productVersion")
		return "macOS " + v
	}
	b, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(b)) {
		if v, ok := strings.CutPrefix(strings.TrimSpace(line), "PRETTY_NAME="); ok {
			return strings.Trim(v, `"`)
		}
	}
	return ""
}

// container names what the server runs inside, as far as the host shows.
func container() []string {
	var out []string
	exists := func(p string) bool { _, err := os.Stat(p); return err == nil }
	if exists("/.dockerenv") {
		out = append(out, "docker")
	}
	if exists("/run/.containerenv") {
		out = append(out, "podman")
	}
	if b, err := os.ReadFile("/proc/1/cgroup"); err == nil {
		for _, k := range []string{"docker", "kubepods", "containerd", "lxc", "libpod"} {
			if bytes.Contains(b, []byte(k)) {
				out = append(out, "cgroup:"+k)
			}
		}
	}
	if exists("/etc/synoinfo.conf") || exists("/etc.defaults/VERSION") {
		out = append(out, "synology")
	}
	if os.Getenv("container") != "" {
		out = append(out, "container="+os.Getenv("container"))
	}
	return out
}

// packaging guesses how the server was installed from where it runs.
func packaging(exe string) string {
	switch {
	case strings.Contains(exe, "/Cellar/") || strings.HasPrefix(exe, "/opt/homebrew/") || strings.HasPrefix(exe, "/home/linuxbrew/"):
		return "homebrew"
	case strings.HasPrefix(exe, "/nix/store/"):
		return "nix"
	case strings.HasPrefix(exe, "/var/packages/") || strings.HasPrefix(exe, "/volume"):
		return "synology package"
	case strings.Contains(exe, "go-build"):
		return "go run"
	case exe == "/usr/bin/rabbit-ears":
		if _, err := os.Stat("/var/lib/dpkg/info/rabbit-ears.list"); err == nil {
			return "apt"
		}
		return "system package (rpm or other)"
	}
	return "release archive or other"
}

func collectHardware(ctx context.Context, r *Report) (any, error) {
	f, _ := sysinfo.New().Sample(r.src.DataDir)
	out := map[string]any{"cpuModel": f.CPUModel, "cores": f.Cores, "memoryBytes": f.MemoryTotal, "serverChoseVideoToolbox": transcode.Hardware()}
	for k, v := range platformHardware(ctx, r) {
		out[k] = v
	}
	return out, nil
}

// hwNames are what hardware encoding and decoding look like in ffmpeg's
// listings.
var hwNames = regexp.MustCompile(`(?i)videotoolbox|vaapi|qsv|nvenc|nvdec|cuvid|cuda|amf|v4l2m2m|vulkan|rkmpp|mediacodec|opencl|libplacebo|` +
	`tonemap|zscale|hwupload|hwdownload|libx264|libx265|libsvtav1|libdav1d|libfdk|aac_at|h264_|hevc_|av1_`)

func collectFFmpeg(ctx context.Context, r *Report) (any, error) {
	out := map[string]any{}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		p, err := exec.LookPath(tool)
		if err != nil {
			out[tool] = map[string]any{"found": false, "error": err.Error()}
			continue
		}
		v, _ := command(ctx, tool, "-hide_banner", "-version")
		out[tool] = map[string]any{"found": true, "path": r.s.Path(p), "version": strings.Split(v, "\n")}
	}
	list := func(args ...string) []string {
		v, err := command(ctx, "ffmpeg", append([]string{"-hide_banner"}, args...)...)
		if err != nil {
			return []string{"error: " + err.Error()}
		}
		var keep []string
		for line := range strings.Lines(v) {
			if line = strings.TrimSpace(line); hwNames.MatchString(line) || args[0] == "-hwaccels" {
				keep = append(keep, line)
			}
		}
		return keep
	}
	out["hwaccels"] = list("-hwaccels")
	out["encoders"] = list("-encoders")
	out["decoders"] = list("-decoders")
	out["filters"] = list("-filters")
	var probes []map[string]any
	for _, p := range transcode.HardwareProbes(ctx) {
		probes = append(probes, map[string]any{"name": p.Name, "used": p.Used, "reason": p.Reason, "runs": probeRuns(p.Runs)})
	}
	out["hardwareProbes"] = probes
	out["softwareBaseline"] = probeRuns([]transcode.ProbeRun{transcode.RunProbe(ctx, "-hide_banner", "-nostdin", "-v", "error", "-f", "lavfi",
		"-i", "testsrc2=size=1920x1080:rate=30", "-t", "2", "-c:v", "libx264", "-preset", "veryfast", "-f", "null", "-")})
	out["about"] = fixed("each test encode is 2 s of 1080p30 video; an elapsed time under 2 s is faster than realtime")
	return out, nil
}

func probeRuns(runs []transcode.ProbeRun) []map[string]any {
	out := make([]map[string]any, 0, len(runs))
	for _, run := range runs {
		out = append(out, map[string]any{"args": strings.Join(run.Args, " "), "exitCode": run.ExitCode, "error": run.Err, "stderrTail": run.Stderr,
			"elapsedSeconds": run.Elapsed.Seconds()})
	}
	return out
}

// genericInterface is a name an operating system gives an interface, which
// identifies nothing; any other name is the admin's and is tokenized.
var genericInterface = regexp.MustCompile(`^(lo|en|eth|wl|wlan|br|bridge|docker|veth|utun|tun|tap|tailscale|awdl|llw|ap|anpi|gif|stf|bond|vmnet|virbr|wg|ens|enp|eno|wlp|ovs|ppp|ipsec|zt|cni|flannel|cali|vxlan|macvlan|ham)[0-9a-z]*$`)

func collectNetwork(ctx context.Context, r *Report) (any, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, err
	}
	var list []map[string]any
	for _, ifc := range ifaces {
		name := ifc.Name
		if !genericInterface.MatchString(name) {
			name = r.s.Token("interface", name)
		}
		e := map[string]any{"name": name, "flags": ifc.Flags.String(), "mtu": ifc.MTU}
		if len(ifc.HardwareAddr) > 0 {
			e["mac"] = r.s.Token("mac", ifc.HardwareAddr.String())
		}
		addrs, _ := ifc.Addrs()
		var as []string
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok {
				p, ok := netip.AddrFromSlice(n.IP)
				if !ok {
					continue
				}
				ones, _ := n.Mask.Size()
				prefix := netip.PrefixFrom(p.Unmap(), ones)
				r.s.Subnet(prefix)
				as = append(as, fmt.Sprintf("%s/%d", r.s.IP(p), ones))
			}
		}
		e["addresses"] = as
		list = append(list, e)
	}
	var lan []string
	for _, ip := range playback.LocalAddresses(playback.InterfaceSubnets()) {
		if a, ok := netip.AddrFromSlice(ip); ok {
			lan = append(lan, r.s.IP(a))
		}
	}
	var subnets []string
	for _, n := range playback.InterfaceSubnets() {
		if a, ok := netip.AddrFromSlice(n.IP); ok {
			ones, _ := n.Mask.Size()
			// Each address of an interface gives its subnet again.
			if n := fmt.Sprintf("%s/%d (%s)", r.s.Subnet(netip.PrefixFrom(a.Unmap(), ones)), ones, Class(a)); !slices.Contains(subnets, n) {
				subnets = append(subnets, n)
			}
		}
	}
	tools := map[string]bool{}
	for _, t := range discovery.Tools {
		_, err := exec.LookPath(t)
		tools[t] = err == nil
	}
	udp := "free: no discovery responder is listening"
	if c, err := net.ListenPacket("udp", fmt.Sprintf(":%d", r.src.Port)); err != nil {
		udp = "in use, as by this server's discovery responder: " + err.Error()
	} else {
		_ = c.Close()
	}
	out := map[string]any{
		"interfaces": list,
		"lanRule":    fixed("a client is local when its address is in one of these subnets and it found the server by local discovery"),
		"lanSubnets": subnets, "lanAddresses": lan,
		"discovery": map[string]any{"bonjourTools": tools, "udpPort": r.src.Port, "udp": udp},
		"public":    r.public(ctx),
	}
	clients, err := r.clientClasses(ctx)
	if err != nil {
		return out, fmt.Errorf("recent clients: %w", err)
	}
	out["recentClients"] = clients
	return out, nil
}

// public is what the server finds at its public address: what its name
// resolves to and whether its health answers.
func (r *Report) public(ctx context.Context) map[string]any {
	if r.src.PublicURL == "" {
		return map[string]any{"set": false}
	}
	out := map[string]any{"set": true}
	u, err := url.Parse(r.src.PublicURL)
	if err != nil {
		out["error"] = err.Error()
		return out
	}
	rctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	addrs, err := net.DefaultResolver.LookupNetIP(rctx, "ip", u.Hostname())
	if err != nil {
		out["resolveError"] = err.Error()
	}
	var as []string
	for _, a := range addrs {
		as = append(as, r.s.IP(a))
	}
	out["resolvesTo"] = as
	hctx, hcancel := context.WithTimeout(ctx, 10*time.Second)
	defer hcancel()
	req, _ := http.NewRequestWithContext(hctx, http.MethodGet, r.src.PublicURL+"/api/v2/health", nil)
	began := time.Now()
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		out["healthError"] = err.Error()
		var cert *tls.CertificateVerificationError
		out["certificateProblem"] = errors.As(err, &cert)
	} else {
		_ = resp.Body.Close()
		out["healthStatus"] = resp.StatusCode
		out["healthMs"] = time.Since(began).Milliseconds()
	}
	return out
}

// clientClasses counts recent sessions by their client's address class,
// whether the server took them as local, and the client's platform, so a
// public address taken as local can be chased to its app.
func (r *Report) clientClasses(ctx context.Context) ([]row, error) {
	rows, err := r.src.DB.QueryContext(ctx, `SELECT COALESCE(s.client_ip, ''), COALESCE(s.local, -1), COALESCE(d.platform, '') FROM playback_session s
		LEFT JOIN device d ON d.id = s.device_id ORDER BY s.started_at DESC LIMIT 200`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	counts := map[[3]string]int{}
	for rows.Next() {
		var ip, platform string
		var local int
		if err := rows.Scan(&ip, &local, &platform); err != nil {
			return nil, err
		}
		class := "unknown"
		if a, err := netip.ParseAddr(ip); err == nil {
			class = Class(a)
		}
		counts[[3]string{class, map[int]string{1: "local", 0: "remote", -1: "unrecorded"}[local], platform}]++
	}
	keys := slices.SortedFunc(maps.Keys(counts), func(a, b [3]string) int { return slices.Compare(a[:], b[:]) })
	out := []row{}
	for _, k := range keys {
		out = append(out, row{{"address_class", k[0]}, {"taken_as", k[1]}, {"platform", k[2]}, {"sessions", counts[k]}})
	}
	return out, rows.Err()
}
