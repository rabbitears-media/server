package diagnostics

import (
	"net/netip"
	"strings"
	"testing"

	"github.com/rabbitears-media/server/server/internal/uid"
)

func scrubber() *Scrubber {
	s := NewScrubber("Ada Admin", "ada@admin.example.org", uid.N(1).String())
	s.Root("/Volumes/Media Drive/Movies", "library-1")
	s.Root("/srv/data/rabbit", "data")
	s.Subnet(netip.MustParsePrefix("192.168.7.0/24"))
	s.Known("/Volumes/Media Drive/Movies/Star Wars - A New Hope (1977) [1080p]/Star Wars: A New Hope, Part 1.mkv")
	s.Name(s.ID("profile", uid.N(2)), "Bob Builder")
	s.Name("profile-1-email", "bob@builder.example.net")
	s.Name(s.ID("device", uid.N(3)), "Living Room")
	s.Name(s.ID("device", uid.N(4)), "Living Room TV")
	s.Name("profile-9", "Al")
	return s
}

func TestTextReplacesWhatIdentifies(t *testing.T) {
	cases := []struct {
		name, in string
		want     []string // substrings of the output
		gone     []string // substrings the output must not hold
	}{
		{name: "private IPv4 keeps its network and port", in: "dial tcp 192.168.7.20:8477 and 192.168.7.21",
			want: []string{"lan-ip-1 (IPv4 private, net-1):8477", "lan-ip-2 (IPv4 private, net-1)"}, gone: []string{"192.168"}},
		{name: "another network", in: "10.0.0.5 then 10.0.0.6 then 10.0.1.5",
			want: []string{"(IPv4 private, net-2)", "(IPv4 private, net-3)"}, gone: []string{"10.0."}},
		{name: "classes", in: "100.101.102.103 169.254.1.2 8.8.4.4 fd12:3456::1 fe80::1%en0 2001:db8::7",
			want: []string{"IPv4 cgnat", "IPv4 link-local", "public-ip-1 (IPv4 public", "IPv6 ula", "IPv6 link-local", "IPv6 public"},
			gone: []string{"100.101", "169.254", "8.8.4.4", "fd12", "fe80", "2001:db8"}},
		{name: "loopback and unspecified identify nothing", in: "127.0.0.1:8477 ::1 0.0.0.0", want: []string{"127.0.0.1:8477", "::1", "0.0.0.0"}},
		{name: "times are not addresses", in: "took 00:01:23.5 at 12:34:56", want: []string{"00:01:23.5", "12:34:56"}},
		{name: "MAC", in: "hw a4:83:e7:01:02:03", want: []string{"mac-1"}, gone: []string{"a4:83"}},
		{name: "known path with spaces, colons, hyphens and brackets",
			in:   "open /Volumes/Media Drive/Movies/Star Wars - A New Hope (1977) [1080p]/Star Wars: A New Hope, Part 1.mkv: permission denied",
			want: []string{"library-1:/dir-1/file-1.mkv: permission denied"}, gone: []string{"Star", "Hope", "1977", "Media Drive"}},
		{name: "ffmpeg arguments around a known path",
			in:   "ffmpeg -i /Volumes/Media Drive/Movies/Star Wars - A New Hope (1977) [1080p]/Star Wars: A New Hope, Part 1.mkv -map 0:v",
			want: []string{"-i library-1:/dir-1/file-1.mkv -map 0:v"}, gone: []string{"Wars"}},
		{name: "unknown path under a root ends at a colon and space",
			in: "stat /Volumes/Media Drive/Movies/Unscanned Film/x.mp4: no such file", want: []string{"library-1:/dir-1/file-1.mp4: no such file"},
			gone: []string{"Unscanned"}},
		{name: "data folder", in: "/srv/data/rabbit/transcode/abc/g1.m4s", want: []string{"data:/transcode/dir-1/file-1.m4s"}},
		{name: "home folder user", in: "cd /home/carol/Videos/Secret Film.mkv", want: []string{"/home/user-1/dir-1/file-1.mkv"},
			gone: []string{"carol", "Secret"}},
		{name: "other mounts keep their first folder", in: "/mnt/old disk/Film.mkv", want: []string{"/mnt/dir-1/file-1.mkv"}, gone: []string{"old"}},
		{name: "system paths stay", in: "/usr/lib/libva.so and /dev/dri/renderD128 and /opt/homebrew/bin/ffmpeg",
			want: []string{"/usr/lib/libva.so", "/dev/dri/renderD128", "/opt/homebrew/bin/ffmpeg"}},
		{name: "a URL's own path is not a file path", in: "GET https://nas.example.org/api/v2/x?token=abc#f",
			want: []string{"https://host-1/…"}, gone: []string{"nas.example", "token", "abc"}},
		{name: "public services stay", in: "Get https://api.themoviedb.org/3/movie/5 failed", want: []string{"https://api.themoviedb.org/3/movie/5"}},
		{name: "bare hosts and domains", in: "lookup nas.local and media.home.arpa; github.com/x", want: []string{"host-1", "host-2", "github.com/x"},
			gone: []string{"nas.local", "home.arpa"}},
		{name: "known names, longest first, as words, any case", in: "living room tv and Living Room, also Bob builder; Al but not Also",
			want: []string{"device-2 and device-1", "profile-1", "profile-9 but not Also"}, gone: []string{"Living", "Bob"}},
		{name: "known and unknown emails", in: "bob@builder.example.net and eve@else.example.com", want: []string{"profile-1-email", "email-1"},
			gone: []string{"bob@", "eve@"}},
		{name: "the reporting admin stays", in: "Ada Admin <ada@admin.example.org> " + uid.N(1).String(),
			want: []string{"Ada Admin <ada@admin.example.org> " + uid.N(1).String()}},
		{name: "ids by their kind", in: uid.N(2).String() + " " + uid.N(3).String() + " " + uid.N(77).String(),
			want: []string{"profile-1 device-1 id-1"}},
		{name: "secrets", in: "Authorization: Bearer abc.def api_key=s3cret&x=1 key=zzz 0123456789abcdef0123456789ABCDEFxyz",
			want: []string{"Bearer [secret]", "api_key=[secret]&x=1", "key=[secret]", " [secret]"}, gone: []string{"abc.def", "s3cret", "zzz", "0123456789abcdef"}},
		{name: "commits stay", in: "commit 58f3cb7aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", want: []string{"58f3cb7aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}},
		{name: "stream keys in paths", in: "/api/v2/streams/0123abcd/index.m3u8", want: []string{"/api/v2/streams/[secret]/index.m3u8"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := scrubber().Text(c.in)
			for _, w := range c.want {
				if !strings.Contains(got, w) {
					t.Errorf("%q lacks %q", got, w)
				}
			}
			for _, g := range c.gone {
				if strings.Contains(got, g) {
					t.Errorf("%q holds %q", got, g)
				}
			}
		})
	}
}

// Tokens are stable within a report and Text leaves its own output alone,
// so a value scrubbed twice, as JSON strings are, reads the same.
func TestTextIsStableAndIdempotent(t *testing.T) {
	s := scrubber()
	in := "from 192.168.7.9 at /Volumes/Media Drive/Movies/Star Wars - A New Hope (1977) [1080p]/Star Wars: A New Hope, Part 1.mkv by " +
		"Bob Builder on nas.local " + uid.N(3).String() + " a4:83:e7:01:02:03 eve@else.example.com"
	once := s.Text(in)
	if again := s.Text(in); again != once {
		t.Fatalf("not stable:\n%s\n%s", once, again)
	}
	if twice := s.Text(once); twice != once {
		t.Fatalf("not idempotent:\n%s\n%s", once, twice)
	}
	if p := s.Path("/Volumes/Media Drive/Movies/Star Wars - A New Hope (1977) [1080p]/Star Wars: A New Hope, Part 1.mkv"); !strings.Contains(once, p) {
		t.Fatalf("Path %q and Text %q disagree", p, once)
	}
}

func TestPathKeepsDepthLibraryAndExtension(t *testing.T) {
	s := scrubber()
	a := s.Path("/Volumes/Media Drive/Movies/A/B/c.mkv")
	b := s.Path("/Volumes/Media Drive/Movies/A/D/c.mkv")
	if a != "library-1:/dir-1/dir-2/file-1.mkv" || b != "library-1:/dir-1/dir-3/file-2.mkv" {
		t.Fatalf("%s %s", a, b)
	}
	if got := s.Path("/Volumes/Media Drive/Movies"); got != "library-1:" {
		t.Fatalf("root: %q", got)
	}
}

func TestClass(t *testing.T) {
	for in, want := range map[string]string{"127.0.0.1": "loopback", "10.1.2.3": "private", "172.16.0.1": "private", "192.168.1.1": "private",
		"100.64.0.1": "cgnat", "169.254.0.1": "link-local", "1.1.1.1": "public", "fd00::1": "ula", "fe80::1": "link-local", "2606:4700::1": "public",
		"::ffff:192.168.1.1": "private", "224.0.0.251": "multicast"} {
		if got := Class(netip.MustParseAddr(in)); got != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
}

func TestSplitAttrsAllowsOnlyKnownKeys(t *testing.T) {
	r := &Report{s: NewScrubber()}
	head, attrs := splitAttrs("Metadata lookup failed; will retry item_id=x title=Secret Movie err=open /a b: code=3")
	if head != "Metadata lookup failed; will retry" || len(attrs) != 4 || attrs[1] != [2]string{"title", "Secret Movie"} || attrs[3][0] != "code" {
		t.Fatalf("%q %q", head, attrs)
	}
	_ = r
	if got := apiPath("/api/v2/link/ABC123/approve"); got != "/api/v2/link/{value}/approve" {
		t.Fatal(got)
	}
}

// A known name inside the reporting admin's own name or email leaves them
// whole.
func TestKeptLiteralsAreWhole(t *testing.T) {
	s := NewScrubber("Test Person", "admin@example.test")
	s.Name("server-name", "test")
	got := s.Text("by Test Person <admin@example.test> on test server")
	if got != "by Test Person <admin@example.test> on server-name server" {
		t.Fatal(got)
	}
}

// The reporting admin's name is kept only as a word of its own, and a
// recorded name that holds it is still replaced.
func TestKeptLiteralsHideNoOtherName(t *testing.T) {
	s := NewScrubber("Chris", "chris@example.test")
	s.Name("profile-1", "Christina")
	s.Name("device-1", "Chris Jr")
	got := s.Text("Chris played to Christina and Chris Jr; chris@example.test, Christopher")
	if got != "Chris played to profile-1 and device-1; chris@example.test, Christopher" {
		t.Fatal(got)
	}
}

// A path the server does not know runs to the next of ffmpeg's flags, past
// the " - " and " -x" a file's own name holds.
func TestUnknownPathsRunToTheNextFlag(t *testing.T) {
	for in, want := range map[string]string{
		"ffmpeg -i /Volumes/Media Drive/Movies/CanaryArtist - CanaryAlbum/01 - CanaryTitle.opus -map 0:0 -c:a copy out.m3u8": "ffmpeg -i library-1:/dir-1/file-1.opus -map 0:0 -c:a copy out.m3u8",
		"ffmpeg -i /Volumes/Media Drive/Movies/CanaryAlbum/Canary -xCanary Mix.flac -vn -f null -":                           "ffmpeg -i library-1:/dir-1/file-1.flac -vn -f null -",
		"open /Volumes/Media Drive/Movies/Canary - Canary/01 - Canary.mkv: permission denied":                                "open library-1:/dir-1/file-1.mkv: permission denied",
	} {
		if got := scrubber().Text(in); got != want || strings.Contains(got, "Canary") {
			t.Errorf("%q\n got %q\nwant %q", in, got, want)
		}
	}
}

// A short name, such as a host called m4, is replaced only as a whole word
// in its own case, and Plain, for what the host and ffmpeg print about
// themselves, replaces no stored name at all.
func TestShortNamesAndPlainText(t *testing.T) {
	s := scrubber()
	s.Name("server-host", "m4")
	if got := s.Text("Apple M4 Max, from m4 and m4x"); got != "Apple M4 Max, from server-host and m4x" {
		t.Errorf("Text: %q", got)
	}
	if got := s.Plain("Bob Builder's m4 at 192.168.7.3 in /home/carol/x.mkv"); got != "Bob Builder's m4 at lan-ip-1 (IPv4 private, net-1) in /home/user-1/file-1.mkv" {
		t.Errorf("Plain: %q", got)
	}
}

// A name that is one of the server's own words, as a library called
// Movies, identifies no one and is left out of the dictionary.
func TestVocabularyIsNotScrubbed(t *testing.T) {
	s := scrubber()
	s.Vocabulary("movies", "shows")
	if tok := s.Name("library-5", "Movies"); tok != "library-5" {
		t.Errorf("Name: %q", tok)
	}
	s.Name("library-6", "Shows")
	if got := s.Text("top-level items (movies, shows) in Movies"); got != "top-level items (movies, shows) in Movies" {
		t.Errorf("Text: %q", got)
	}
}
