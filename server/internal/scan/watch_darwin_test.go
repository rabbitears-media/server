package scan

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/rabbitears-media/server/server/internal/library"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// A volume unmounted by force revokes the descriptors watching it, which
// /dev/fd no longer lists though the process still holds them.
func TestWatcherReleasesTheDescriptorsOfAVolumeUnmountedByForce(t *testing.T) {
	dir := t.TempDir()
	img, vol := filepath.Join(dir, "vol.dmg"), filepath.Join(dir, "vol")
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("hdiutil", args...).CombinedOutput(); err != nil { //nolint:gosec // the test's own arguments
			t.Skipf("hdiutil %v: %v: %s", args, err, out)
		}
	}
	run("create", "-size", "8m", "-fs", "HFS+", img)
	must(t, os.Mkdir(vol, 0o700))
	run("attach", img, "-mountpoint", vol, "-nobrowse")
	t.Cleanup(func() { _ = exec.Command("hdiutil", "detach", vol, "-force").Run() }) //nolint:gosec // the test's own folder
	for i := range 50 {
		must(t, os.WriteFile(filepath.Join(vol, strconv.Itoa(i)+".mkv"), nil, 0o600))
	}

	e := newEnv(t, library.Movies, "")
	err := e.s.Libraries.AddFolder(&library.Folder{LibraryID: e.lib.ID, Path: vol}, nil)
	must(t, err)
	open := func() int {
		out, err := exec.Command("lsof", "-p", strconv.Itoa(os.Getpid())).Output() //nolint:gosec // this process's id
		must(t, err)
		return bytes.Count(out, []byte("\n"))
	}
	before := open()
	w, err := NewWatcher(e.s.Libraries, func(uid.ID) {}, time.Second)
	must(t, err)
	defer func() { _ = w.fsw.Close() }()
	w.Sync()
	if now := open(); now < before+50 {
		t.Fatalf("open descriptors went from %d to %d, want the volume's 50 files watched", before, now)
	}
	run("detach", vol, "-force")
	must(t, os.Remove(vol))
	w.Sync()
	if now := open(); now > before+10 {
		t.Errorf("open descriptors went from %d to %d after the volume left", before, now)
	}
}
