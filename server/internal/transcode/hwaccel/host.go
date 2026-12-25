package hwaccel

import (
	"io/fs"
	"os"
	"runtime"
	"slices"
	"strings"
)

// ThisHost is the machine the server runs on.
func ThisHost() Host { return Host{OS: runtime.GOOS, FS: os.DirFS("/")} }

// PCI vendor ids, as sysfs gives them.
const (
	VendorIntel  = "0x8086"
	VendorAMD    = "0x1002"
	VendorNVIDIA = "0x10de"
)

// RenderNode is a Linux DRM render node and the PCI vendor of its GPU.
type RenderNode struct {
	Path   string // as /dev/dri/renderD128
	Vendor string // as 0x8086; empty when sysfs does not say
}

// RenderNodes lists h's DRM render nodes in order, none off Linux.
func RenderNodes(h Host) []RenderNode {
	if h.OS != "linux" {
		return nil
	}
	ents, _ := fs.ReadDir(h.FS, "dev/dri")
	var out []RenderNode
	for _, e := range ents {
		n := e.Name()
		if !strings.HasPrefix(n, "renderD") {
			continue
		}
		v, _ := fs.ReadFile(h.FS, "sys/class/drm/"+n+"/device/vendor")
		out = append(out, RenderNode{Path: "/dev/dri/" + n, Vendor: strings.TrimSpace(string(v))})
	}
	slices.SortFunc(out, func(a, b RenderNode) int { return strings.Compare(a.Path, b.Path) })
	return out
}
