package discovery

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/rabbitears-media/server/server/internal/logstore"
)

// Service is the Bonjour type the server advertises, with the HTTP port in
// the record, the server name as the instance name and the server id as the
// TXT record id.
const Service = "_rabbit-ears._tcp"

// fallbackName stands in before first run, when the server has no name.
const fallbackName = "Rabbit Ears"

// maxInstance is the longest a DNS-SD instance name may be, in bytes.
const maxInstance = 63

// instance turns a server name into a valid instance name.
func instance(name string) string {
	name = strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ").Replace(name))
	if name == "" {
		return fallbackName
	}
	for len(name) > maxInstance {
		_, size := utf8.DecodeLastRuneInString(name)
		name = name[:len(name)-size]
	}
	return name
}

// Tools are the Bonjour advertisers tried in order: dns-sd, as on macOS,
// then Avahi's, as on Linux.
var Tools = []string{"dns-sd", "avahi-publish-service"}

// maxBackoff is the longest Advertise waits to restart a tool that keeps
// exiting at once.
const maxBackoff = 10 * time.Minute

// Advertise registers the server over Bonjour through the first of tools
// found until ctx ends, with a TXT record id=<id> once id is not empty. The
// registration lives as long as the tool runs, so it is restarted when it
// exits and, every interval, when the server name or id has changed. A tool
// that exits within every of starting is restarted after twice the last
// wait, up to maxBackoff, and its error logged the first time. With no
// tool, discovery is left to the UDP responder and typed addresses.
func Advertise(ctx context.Context, tools []string, port int, name, id func() string, every time.Duration) {
	path := ""
	for _, t := range tools {
		if p, err := exec.LookPath(t); err == nil {
			path = p
			break
		}
	}
	if path == "" {
		logstore.Log("discovery").Warn("Bonjour LAN discovery is off: neither dns-sd nor avahi-publish-service was found; " +
			"on Linux install avahi-utils and run avahi-daemon")
		return
	}
	wait, warned := every, false
	for ctx.Err() == nil {
		started := time.Now()
		exited, stderr := register(ctx, path, port, instance(name()), id(), name, id, every)
		if !exited || time.Since(started) >= every {
			wait, warned = every, false
		} else if !warned {
			logstore.Log("discovery").Warn("Bonjour registration exited at once; retrying less often", "tool", filepath.Base(path),
				"stderr", strings.TrimSpace(stderr))
			warned = true
		}
		select {
		case <-ctx.Done():
		case <-time.After(wait):
		}
		if warned {
			wait = min(2*wait, maxBackoff)
		}
	}
}

// firstBytes keeps the first 4 KiB written to it.
type firstBytes struct{ b []byte }

func (f *firstBytes) Write(p []byte) (int, error) {
	f.b = append(f.b, p[:min(len(p), 4096-len(f.b))]...)
	return len(p), nil
}

// args are the arguments that make the tool at path register instance n
// on port, with id in a TXT record unless it is empty.
func args(path, n string, port int, id string) []string {
	out := []string{"-R", n, Service, ".", strconv.Itoa(port)}
	if filepath.Base(path) == "avahi-publish-service" {
		out = []string{n, Service, strconv.Itoa(port)}
	}
	if id != "" {
		out = append(out, "id="+id)
	}
	return out
}

// leash runs its arguments as a command that is terminated once fd 3 reaches
// end of file, which happens when every holder of the pipe's write end has
// closed it or died. A background job's stdin is /dev/null, hence fd 3.
const leash = `"$@" 3<&- &
pid=$!
{ read -r _ <&3; kill "$pid"; } &
watcher=$!
wait "$pid"
kill "$watcher"`

// register runs one registration of n and i until the tool exits, ctx ends
// or the name or id changes, and reports whether the tool exited by itself,
// with the start of what it wrote to stderr. The tool runs on a leash held
// by this process, so it stops however the server exits, and has stopped
// by the time register returns.
func register(ctx context.Context, path string, port int, n, i string, name, id func() string, every time.Duration) (exited bool, stderr string) {
	rctx, cancel := context.WithCancel(ctx)
	defer cancel()
	r, w, err := os.Pipe()
	if err != nil {
		logstore.Log("discovery").Warn("Bonjour registration failed to start", "err", err)
		return false, ""
	}
	defer func() { _ = w.Close() }()
	//nolint:gosec // path is a Bonjour tool and the arguments a server name, port and id
	cmd := exec.CommandContext(rctx, "/bin/sh", append([]string{"-c", leash, "sh", path}, args(path, n, port, i)...)...)
	cmd.ExtraFiles = []*os.File{r}
	cmd.Cancel = w.Close
	cmd.WaitDelay = 5 * time.Second
	var errs firstBytes
	cmd.Stderr = &errs
	err = cmd.Start()
	_ = r.Close()
	if err != nil {
		logstore.Log("discovery").Warn("Bonjour registration failed to start", "err", err)
		return false, ""
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-done:
			return true, string(errs.b)
		case <-t.C:
			if instance(name()) != n || id() != i {
				cancel()
				<-done
				return false, ""
			}
		case <-ctx.Done():
			<-done
			return false, ""
		}
	}
}
