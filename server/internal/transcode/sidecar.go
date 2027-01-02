package transcode

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/unicode"

	"github.com/rabbitears-media/server/server/internal/mediafile"
	"github.com/rabbitears-media/server/server/internal/uid"
)

// sidecarTimeout bounds one extraction, which reads the whole file: long
// enough for an 80 GB remux on a volume reading 45 MB/s.
var sidecarTimeout = 30 * time.Minute

// maxSRT is the largest external subtitle read, far past a real one.
const maxSRT = 16 << 20

// Subtitle is the text subtitle track t of f as WebVTT: the file beside f
// that t is, else the stream of f, whose tracks are tracks (see Sidecar).
func (m *Manager) Subtitle(ctx context.Context, f *mediafile.File, t *mediafile.Track, tracks []*mediafile.Track) (string, error) {
	if t.ExternalPath != "" {
		return m.external(ctx, t.ExternalPath)
	}
	return m.Sidecar(ctx, f.ID, f.Path, t.StreamIndex, tracks)
}

// external converts the .srt at path to WebVTT once per path and
// modification time. Writing it removes those of path from before.
func (m *Manager) external(ctx context.Context, path string) (string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > maxSRT {
		return "", fmt.Errorf("%s is not a subtitle file", path)
	}
	dir, stamp := filepath.Join(m.root(), "sidecars"), info.ModTime().UnixNano()
	prefix := fmt.Sprintf("srt%x", sha256.Sum256([]byte(path)))
	out := filepath.Join(dir, fmt.Sprintf("%s-%d.vtt", prefix, stamp))
	if exists(out) {
		return out, nil
	}
	_, err = m.shared(ctx, out, func() ([]int, error) {
		b, err := os.ReadFile(path) //nolint:gosec // a path a scan found beside a library file
		if err != nil {
			return nil, err
		}
		if b, err = utf8Text(b); err != nil {
			return nil, err
		}
		return nil, extractSidecars(ctx, bytes.NewReader(b), []string{"-f", "srt", "-i", "pipe:0"}, dir, []int{0}, func(int) string { return out }, prefix, stamp)
	})
	return out, err
}

var utf8BOM = []byte("\ufeff")

// utf8Text is the text of an .srt as UTF-8: UTF-16 by its byte order mark,
// or by the zero byte in its first character, a digit or a line break; UTF-8
// by its mark or by being valid; else Windows-1252.
//
// shortcut: text in another legacy code page, such as Windows-1251, reads as
// Windows-1252; pick the page by the track's language if such files turn up.
func utf8Text(b []byte) ([]byte, error) {
	switch {
	case len(b) < 2:
		return b, nil
	case b[0] == 0:
		return unicode.UTF16(unicode.BigEndian, unicode.UseBOM).NewDecoder().Bytes(b)
	case b[1] == 0 || b[0] == 0xff && b[1] == 0xfe || b[0] == 0xfe && b[1] == 0xff:
		return unicode.UTF16(unicode.LittleEndian, unicode.UseBOM).NewDecoder().Bytes(b)
	case bytes.HasPrefix(b, utf8BOM):
		return bytes.ToValidUTF8(b[len(utf8BOM):], []byte("\ufffd")), nil
	case utf8.Valid(b):
		return b, nil
	}
	return charmap.Windows1252.NewDecoder().Bytes(b)
}

// shared runs read once for the callers that arrive under key while it
// runs. As with Bounds, a read outlives the request that started it. It
// reports the stream indexes it read, which its starter chose.
func (m *Manager) shared(ctx context.Context, key string, read func() ([]int, error)) ([]int, error) {
	ch := m.probes.DoChan(key, func() (any, error) { return read() })
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case r := <-ch:
		ids, _ := r.Val.([]int)
		return ids, r.Err
	}
}

// Sidecar extracts the text subtitle track at streamIndex as WebVTT once per
// file, track and modification time. The first read takes the file's other
// text tracks among tracks with it, so asking for each in turn reads the
// file once; a track that read fails on is read alone, so a track ffmpeg
// cannot convert fails only itself. Writing sidecars removes the file's
// from before its modification time.
func (m *Manager) Sidecar(ctx context.Context, fileID uid.ID, input string, streamIndex int, tracks []*mediafile.Track) (string, error) {
	info, err := os.Stat(input)
	if err != nil {
		return "", err
	}
	dir, stamp := filepath.Join(m.root(), "sidecars"), info.ModTime().UnixNano()
	name := func(i int) string {
		return filepath.Join(dir, fmt.Sprintf("%s-%d-%d.vtt", fileID, i, stamp))
	}
	out := name(streamIndex)
	if exists(out) {
		return out, nil
	}
	extract := func(key string, ids func() []int) ([]int, error) {
		return m.shared(ctx, key, func() ([]int, error) {
			read := ids()
			return read, extractSidecars(ctx, nil, []string{"-i", input}, dir, read, name, fileID.String(), stamp)
		})
	}
	read, err := extract(fmt.Sprintf("sidecars %s %d", fileID, stamp), func() []int {
		ids := []int{streamIndex}
		for _, t := range tracks {
			if t.StreamIndex != streamIndex && t.ExternalPath == "" && t.Kind == mediafile.Subtitle && t.SubtitleIsText != nil && *t.SubtitleIsText && !exists(name(t.StreamIndex)) {
				ids = append(ids, t.StreamIndex)
			}
		}
		return ids
	})
	switch {
	case exists(out):
		return out, nil
	case ctx.Err() != nil:
		return "", ctx.Err()
	case err != nil && slices.Equal(read, []int{streamIndex}):
		return "", err
	}
	// The shared read failed on some track or did not take this one.
	if _, err := extract(fmt.Sprintf("sidecar %s %d %d", fileID, streamIndex, stamp), func() []int { return []int{streamIndex} }); err != nil {
		return "", err
	}
	return out, nil
}

// extractSidecars writes the text tracks at the stream indexes ids, each to
// its name, which starts with prefix, in one read of input (see
// SidecarArgs), all or none. Each read writes in a directory of its own, so
// reads of one track that overlap never write one file.
func extractSidecars(ctx context.Context, stdin io.Reader, input []string, dir string, ids []int, name func(int) string, prefix string, stamp int64) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(dir, "tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(tmp) }()
	outs := map[int]string{}
	for _, i := range ids {
		outs[i] = filepath.Join(tmp, filepath.Base(name(i)))
	}
	xctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), sidecarTimeout)
	defer cancel()
	//nolint:gosec // arguments are built from probed facts and server paths
	cmd := exec.CommandContext(xctx, "nice", append([]string{"-n", "19", "ffmpeg"}, SidecarArgs(outs, input...)...)...)
	cmd.Stdin = stdin
	if b, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%w: %w: %s", ErrEncoder, err, strings.TrimSpace(string(b)))
	}
	for _, i := range ids {
		if err := os.Rename(outs[i], name(i)); err != nil {
			return err
		}
	}
	// The sidecars of prefix named with another modification time, or with
	// none, are stale.
	old, _ := filepath.Glob(filepath.Join(dir, prefix+"-*.vtt"))
	for _, p := range old {
		if !strings.HasSuffix(p, fmt.Sprintf("-%d.vtt", stamp)) {
			_ = os.Remove(p)
		}
	}
	return nil
}
