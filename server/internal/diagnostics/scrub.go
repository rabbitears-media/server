package diagnostics

import (
	"fmt"
	"net/netip"
	"path"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"github.com/rabbitears-media/server/server/internal/uid"
)

// Scrubber pseudonymizes everything a report writes. Its tokens are stable
// within one report, so references still line up, and numbered in the order
// first met; nothing that would reverse them is written out. Text is the
// pass every byte of the archive takes; the other methods name a value
// whose kind the caller knows.
type Scrubber struct {
	mu      sync.Mutex
	keep    map[string]bool // literals left as they are: the reporting admin's
	ids     map[uid.ID]string
	tokens  map[string]string // kind and value to token
	counts  map[string]int
	words   map[string]string          // lower-cased literal to token
	exact   map[string]map[string]bool // a short literal, lower-cased, to the cases it was stored in
	vocab   map[string]bool            // the server's own words, which name nothing
	wordsRE *regexp.Regexp
	keepRE  *regexp.Regexp
	roots   []root
	tree    map[string]map[string]bool // known folder to the names in it
	subnets []subnet
	hosts   map[string]bool // public hosts kept as they are
}

type root struct{ path, token string }

type subnet struct {
	prefix netip.Prefix
	token  string
}

// NewScrubber returns a Scrubber that keeps the literals in keep, the
// reporting admin's name, email and id, as they are.
func NewScrubber(keep ...string) *Scrubber {
	s := &Scrubber{keep: map[string]bool{}, ids: map[uid.ID]string{}, tokens: map[string]string{}, counts: map[string]int{},
		words: map[string]string{}, exact: map[string]map[string]bool{}, vocab: map[string]bool{}, hosts: map[string]bool{},
		tree: map[string]map[string]bool{}}
	for _, h := range publicHosts {
		s.hosts[h] = true
	}
	for _, k := range keep {
		if k != "" {
			s.keep[strings.ToLower(k)] = true
		}
		if _, domain, ok := strings.Cut(k, "@"); ok {
			s.hosts[strings.ToLower(domain)] = true
		}
	}
	return s
}

// publicHosts are services every server talks to; naming them reveals
// nothing about the admin.
var publicHosts = []string{"api.themoviedb.org", "image.tmdb.org", "themoviedb.org", "musicbrainz.org", "coverartarchive.org",
	"gravatar.com", "www.gravatar.com", "github.com", "golang.org", "go.dev", "ffmpeg.org", "www.youtube.com", "youtube.com",
	"i.ytimg.com", "gstatic.com", "www.gstatic.com", "localhost"}

// KeepHost leaves a public host, such as a Go module's, as it is.
func (s *Scrubber) KeepHost(h string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.hosts[strings.ToLower(h)] = true
}

func (s *Scrubber) next(kind string) string {
	s.counts[kind]++
	return fmt.Sprintf("%s-%d", kind, s.counts[kind])
}

// token is the stable token of value among kind.
func (s *Scrubber) token(kind, value string) string {
	k := kind + "\x00" + value
	if t, ok := s.tokens[k]; ok {
		return t
	}
	t := s.next(kind)
	s.tokens[k] = t
	return t
}

// Token is the stable token of value among kind, such as "ssid".
func (s *Scrubber) Token(kind, value string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.token(kind, value)
}

// ID is the token of an object of kind with id; the reporting admin's id is
// kept. An id met first in free text and later named here keeps the token
// it was given there.
func (s *Scrubber) ID(kind string, id uid.ID) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.id(kind, id)
}

func (s *Scrubber) id(kind string, id uid.ID) string {
	if s.keep[id.String()] {
		return id.String()
	}
	if t, ok := s.ids[id]; ok {
		return t
	}
	t := s.next(kind)
	s.ids[id] = t
	return t
}

// shortName is the length under which a name is replaced only in the case
// it was stored in: a host called m4 is not the chip called M4.
const shortName = 4

// Name records literal, a name or email of the object token stands for,
// so Text replaces it wherever it stands as a whole word; it returns what
// the report shows in its place. Literals shorter than two characters, and
// the server's own words, are left alone: they would shred every line and
// identify no one.
func (s *Scrubber) Name(token, literal string) string {
	literal = strings.TrimSpace(literal)
	lower := strings.ToLower(literal)
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.keep[lower] {
		return literal
	}
	n := utf8.RuneCountInString(literal)
	if n < 2 || s.vocab[lower] {
		return token
	}
	if n < shortName {
		if s.exact[lower] == nil {
			s.exact[lower] = map[string]bool{}
		}
		s.exact[lower][literal] = true
	}
	if t, ok := s.words[lower]; ok {
		return t
	}
	s.words[lower] = token
	s.wordsRE, s.keepRE = nil, nil
	return token
}

// Vocabulary records the server's own words, such as its kinds of library
// and item, which Name then leaves out of the dictionary. Call it before
// Name.
func (s *Scrubber) Vocabulary(words ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range words {
		s.vocab[strings.ToLower(w)] = true
	}
}

// Secret is what a report shows of a secret: whether it is set.
func Secret(v string) string {
	if v == "" {
		return "not set"
	}
	return "set"
}

// Root makes everything under dir show as token followed by a tokenized
// path, such as library-2:/dir-14/file-1203.mkv.
func (s *Scrubber) Root(dir, token string) {
	dir = strings.TrimRight(dir, "/")
	if dir == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.roots = append(s.roots, root{dir, token})
	// Longest first, so a library inside the data folder is its library.
	sort.SliceStable(s.roots, func(i, j int) bool { return len(s.roots[i].path) > len(s.roots[j].path) })
}

// Known records a path the server stores, such as a media file's, so Text
// finds where it ends though its names hold spaces, colons or hyphens.
func (s *Scrubber) Known(p string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for p != "/" && p != "." && p != "" {
		dir, name := path.Split(p)
		dir = strings.TrimSuffix(dir, "/")
		if dir == "" {
			dir = "/"
		}
		if s.tree[dir][name] {
			return
		}
		if s.tree[dir] == nil {
			s.tree[dir] = map[string]bool{}
		}
		s.tree[dir][name] = true
		p = dir
	}
}

// Subnet names a network the server is on, so its addresses show which one.
func (s *Scrubber) Subnet(p netip.Prefix) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.subnet(p.Masked())
}

func (s *Scrubber) subnet(p netip.Prefix) string {
	for _, n := range s.subnets {
		if n.prefix == p {
			return n.token
		}
	}
	t := s.next("net")
	s.subnets = append(s.subnets, subnet{p, t})
	return t
}

// Class is an address's kind, for a network diagnosis.
func Class(a netip.Addr) string {
	a = a.Unmap()
	switch {
	case a.IsLoopback():
		return "loopback"
	case a.IsUnspecified():
		return "unspecified"
	case a.IsLinkLocalUnicast():
		return "link-local"
	case a.IsMulticast():
		return "multicast"
	case a.Is4() && cgnat.Contains(a):
		return "cgnat"
	case a.Is6() && a.IsPrivate():
		return "ula"
	case a.IsPrivate():
		return "private"
	case a.IsGlobalUnicast():
		return "public"
	}
	return "other"
}

var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// IP is an address's token with its family, class and network, such as
// "lan-ip-4 (IPv4 private, net-1)". Loopback and unspecified addresses
// identify nothing and are kept.
func (s *Scrubber) IP(a netip.Addr) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ip(a)
}

func (s *Scrubber) ip(a netip.Addr) string {
	a = a.Unmap()
	class := Class(a)
	if class == "loopback" || class == "unspecified" {
		return a.String()
	}
	kind := "lan-ip"
	if class == "public" {
		kind = "public-ip"
	}
	family := "IPv4"
	if a.Is6() {
		family = "IPv6"
	}
	net := ""
	for _, n := range s.subnets {
		if n.prefix.Contains(a) {
			net = n.token
			break
		}
	}
	if net == "" {
		bits := 24
		if a.Is6() {
			bits = 64
		}
		p, _ := a.Prefix(bits)
		net = s.subnet(p)
	}
	return fmt.Sprintf("%s (%s %s, %s)", s.token(kind, a.WithZone("").String()), family, class, net)
}

// Path is a tokenized path: under a root, the root's token and a token for
// each component; under a home folder, the user's token; under a system
// folder, as it is. Depth and the file's extension are kept.
func (s *Scrubber) Path(p string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.path(p)
}

// systemDirs hold the operating system's and package managers' files, not
// the admin's; their paths are kept.
var systemDirs = []string{"/usr/", "/bin/", "/sbin/", "/lib/", "/lib64/", "/lib32/", "/etc/", "/dev/", "/proc/", "/sys/", "/System/",
	"/opt/homebrew/", "/nix/store/", "/Applications/", "/api/", "/var/run/", "/run/", "/private/var/folders/", "/var/folders/"}

// mounts are first folders that say where a path lives without naming it.
var mounts = map[string]bool{"Volumes": true, "mnt": true, "media": true, "srv": true, "data": true, "share": true, "shares": true,
	"tmp": true, "private": true, "var": true, "opt": true, "home": true, "Users": true, "volume1": true, "volume2": true, "volumeUSB1": true,
	"config": true, "app": true, "storage": true}

// dataFolders are the folders the server makes in its data folder.
var dataFolders = map[string]bool{"transcode": true, "cache": true, "images": true, "thumbnails": true, "previews": true}

var tokenPart = regexp.MustCompile(`^(dir|file|user|library|data|database)-\d+(\.[A-Za-z0-9]{1,5})?$`)

func (s *Scrubber) path(p string) string {
	if p == "" || p == "/" {
		return p
	}
	for _, r := range s.roots {
		if p == r.path || strings.HasPrefix(p, r.path+"/") {
			rel := strings.TrimPrefix(p, r.path)
			if r.token == "data" || r.token == "database" {
				// The data folder's own folders are the server's names.
				if first, rest, _ := strings.Cut(strings.TrimPrefix(rel, "/"), "/"); dataFolders[first] {
					if rest == "" {
						return r.token + ":/" + first
					}
					return r.token + ":/" + first + s.components(r.token+"/"+first, "/"+rest)
				}
			}
			return r.token + ":" + s.components(r.token, rel)
		}
	}
	for _, d := range systemDirs {
		if strings.HasPrefix(p, d) {
			return p
		}
	}
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	var out []string
	switch {
	case (parts[0] == "Users" || parts[0] == "home") && len(parts) > 1:
		user := parts[1]
		if !tokenPart.MatchString(user) && user != "Shared" {
			user = s.token("user", user)
		}
		out = append(out, parts[0], user)
		rest := s.components(parts[0]+"/"+parts[1], "/"+strings.Join(parts[2:], "/"))
		if len(parts) == 2 {
			rest = ""
		}
		return "/" + strings.Join(out, "/") + rest
	case mounts[parts[0]]:
		return "/" + parts[0] + s.components(parts[0], "/"+strings.Join(parts[1:], "/"))
	}
	return s.components("", p)
}

// components tokenizes each component of rel, a path from base beginning
// with a slash; the last, with an extension, is a file.
func (s *Scrubber) components(base, rel string) string {
	if rel == "" || rel == "/" {
		return rel
	}
	parts := strings.Split(strings.TrimPrefix(rel, "/"), "/")
	prefix := base
	var b strings.Builder
	for i, c := range parts {
		b.WriteByte('/')
		prefix += "/" + c
		switch {
		case c == "" || c == "." || c == "..":
			b.WriteString(c)
		case tokenPart.MatchString(c):
			b.WriteString(c)
		case i == len(parts)-1 && extension(c) != "":
			b.WriteString(s.token("file", prefix) + extension(c))
		default:
			b.WriteString(s.token("dir", prefix))
		}
	}
	return b.String()
}

// extension is a file name's extension when it reads as one: a dot, then
// one to five letters or digits.
func extension(name string) string {
	e := path.Ext(name)
	if len(e) < 2 || len(e) > 6 || e == name {
		return ""
	}
	for _, r := range e[1:] {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) || r > unicode.MaxASCII {
			return ""
		}
	}
	return e
}

var (
	urlRE   = regexp.MustCompile(`\b([a-zA-Z][a-zA-Z0-9+.-]*)://(?:[^\s/?#@"'<>\\]*@)?(\[[0-9A-Fa-f:.%]+\]|[^\s/?#:"'<>\\]+)(:\d+)?([^\s"'<>\\]*)`)
	emailRE = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`)
	macRE   = regexp.MustCompile(`\b[0-9A-Fa-f]{2}(?:[:-][0-9A-Fa-f]{2}){5}\b`)
	ipv4RE  = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}\b`)
	ipv6RE  = regexp.MustCompile(`[0-9A-Fa-f]{0,4}(?::[0-9A-Fa-f]{0,4}){2,7}(?:%[A-Za-z0-9_.]+)?`)
	uuidRE  = regexp.MustCompile(`\b[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\b`)
	// A path begins a value or follows a space, quote, bracket, comma or
	// equals sign, never another word: the path of a URL went with it.
	pathStartRE = regexp.MustCompile(`(?:^|[\s"'=(\[,])(/)[^\s/]`)
	domainRE    = regexp.MustCompile(`(?i)\b(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+(?:local|lan|home|internal|localdomain|arpa|` +
		`com|net|org|io|dev|app|me|tv|co|uk|de|fr|nl|ca|us|eu|au|info|biz|xyz|cloud|online|site|tech|club|space|host|network|link|` +
		`casa|family|media|digital|systems|services|ch|at|be|se|no|dk|fi|es|it|pl|cz|jp|nz|in|br|ru|cn)\b`)
	secretTextRE = regexp.MustCompile(`(?i)((?:api_?key|access_token|token|password|passwd|pin|secret|code|verifier|key)=)[^&\s"]+|(bearer\s+)\S+`)
	streamPathRE = regexp.MustCompile(`(/(?:streams|channels)/)[^/\s"]+`)
	opaqueRE     = regexp.MustCompile(`[A-Za-z0-9_+/=-]{32,}`)
	hexRunRE     = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// pathEnd is where a path the server does not know stops in free text: a
// double quote, a backslash, a line break, or a colon and a space, as an
// error puts after it. A path holds spaces and hyphens, so neither alone
// ends it; what follows a path up to its end is taken with it, which hides
// too much rather than too little.
var pathEndRE = regexp.MustCompile(`["\n\r\t\\]|: `)

// flagRE is a space, then one of ffmpeg's flags. It ends a path only after a
// media file's extension, so a file named "01 - Song.flac" or "A -x B.mkv"
// runs to the flag after it.
var (
	flagRE     = regexp.MustCompile(` -[A-Za-z]`)
	mediaExtRE = regexp.MustCompile(`(?i)\.(?:mkv|mp4|m4v|mov|avi|wmv|mpg|mpeg|ts|m2ts|mts|webm|flv|ogv|vob|iso|flac|mp3|m4a|m4b|opus|ogg|oga|aac|` +
		`ac3|eac3|dts|wav|aiff|alac|wma|ape|wv|mka|srt|ass|ssa|vtt|sub|sup|idx|m3u8|m4s|jpg|jpeg|png|webp|gif|nfo|txt|json|log|sqlite|db)$`)
)

// flagEnd is where a flag after a media file's name ends p, or -1.
func flagEnd(p string) int {
	for _, l := range flagRE.FindAllStringIndex(p, -1) {
		if mediaExtRE.MatchString(p[:l[0]]) {
			return l[0]
		}
	}
	return -1
}

// Text is s with every name, email, id, address, host, path and secret
// replaced. It is idempotent: its tokens pass through it unchanged.
func (s *Scrubber) Text(in string) string { return s.text(in, true) }

// Plain is Text but for the dictionary of stored names: for what the host
// and ffmpeg print about themselves, and the report's own words, in which a
// stored name, such as a host called m4, would rewrite a chip's.
func (s *Scrubber) Plain(in string) string { return s.text(in, false) }

func (s *Scrubber) text(in string, names bool) string {
	if in == "" {
		return in
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out, kept := s.shield(in)
	out = s.secrets(out)
	out = urlRE.ReplaceAllStringFunc(out, s.url)
	out = s.paths(out)
	if names {
		out = s.dictionary(out)
	}
	out = emailRE.ReplaceAllStringFunc(out, func(e string) string {
		if s.keep[strings.ToLower(e)] {
			return e
		}
		return s.token("email", strings.ToLower(e))
	})
	out = macRE.ReplaceAllStringFunc(out, func(m string) string { return s.token("mac", strings.ToLower(m)) })
	out = uuidRE.ReplaceAllStringFunc(out, func(u string) string {
		id, err := uid.Parse(strings.ToLower(u))
		if err != nil {
			return u
		}
		return s.id("id", id)
	})
	out = ipv4RE.ReplaceAllStringFunc(out, s.ipText)
	out = ipv6RE.ReplaceAllStringFunc(out, s.ipText)
	out = domainRE.ReplaceAllStringFunc(out, s.host)
	return unshield(out, kept)
}

// shield swaps every kept literal in in for a mark no rule matches, so no
// rule rewrites part of one, as a server named "test" would the admin's
// own address at example.test. A kept literal is swapped only as a word of
// its own and not inside a longer recorded name, so "Christina" and
// "Chris Jr" are still replaced when the admin is Chris.
func (s *Scrubber) shield(in string) (string, []string) {
	if s.keepRE == nil {
		lits := make([]string, 0, len(s.keep)+len(s.words))
		for k := range s.keep {
			if len(k) >= 2 {
				lits = append(lits, regexp.QuoteMeta(k))
			}
		}
		if len(lits) == 0 {
			return in, nil
		}
		for w := range s.words {
			lits = append(lits, regexp.QuoteMeta(w))
		}
		sort.Slice(lits, func(i, j int) bool { return len(lits[i]) > len(lits[j]) })
		s.keepRE = regexp.MustCompile(`(?i)(` + strings.Join(lits, "|") + `)`)
	}
	var kept []string
	var b strings.Builder
	last := 0
	for _, m := range s.keepRE.FindAllStringIndex(in, -1) {
		lit := in[m[0]:m[1]]
		if !s.keep[strings.ToLower(lit)] || !boundary(in, m[0], m[1]) {
			continue
		}
		b.WriteString(in[last:m[0]])
		kept = append(kept, lit)
		fmt.Fprintf(&b, "\x00%d\x00", len(kept)-1)
		last = m[1]
	}
	b.WriteString(in[last:])
	return b.String(), kept
}

var shieldRE = regexp.MustCompile("\x00(\\d+)\x00")

func unshield(s string, kept []string) string {
	if len(kept) == 0 {
		return s
	}
	return shieldRE.ReplaceAllStringFunc(s, func(m string) string {
		i, err := strconv.Atoi(strings.Trim(m, "\x00"))
		if err != nil || i >= len(kept) {
			return m
		}
		return kept[i]
	})
}

func (s *Scrubber) secrets(in string) string {
	out := streamPathRE.ReplaceAllString(secretTextRE.ReplaceAllString(in, "${1}${2}[secret]"), "${1}[secret]")
	return opaqueRE.ReplaceAllStringFunc(out, func(run string) string {
		if hexRunRE.MatchString(run) || uuidRE.MatchString(run) || strings.Contains(run, "/") || !strings.ContainsAny(run, "0123456789") && len(run) < 40 {
			return run
		}
		return "[secret]"
	})
}

func (s *Scrubber) ipText(m string) string {
	a, err := netip.ParseAddr(m)
	if err != nil || a.Is6() && strings.Count(m, ":") < 7 && !strings.Contains(m, "::") {
		return m
	}
	return s.ip(a)
}

func (s *Scrubber) host(h string) string {
	l := strings.ToLower(strings.TrimSuffix(h, "."))
	if s.hosts[l] || s.keep[l] {
		return h
	}
	return s.token("host", l)
}

// url keeps a URL's scheme and port, drops its user and query, and keeps
// its host and path only for a public service's.
func (s *Scrubber) url(u string) string {
	m := urlRE.FindStringSubmatch(u)
	scheme, host, port, rest := m[1], m[2], m[3], m[4]
	trail := rest[len(strings.TrimRight(rest, ".,;:)!")):]
	rest = strings.TrimRight(rest, ".,;:)!")
	rest, _, _ = strings.Cut(rest, "?")
	rest, _, _ = strings.Cut(rest, "#")
	var h string
	if a, err := netip.ParseAddr(strings.Trim(host, "[]")); err == nil {
		h = s.ip(a)
	} else {
		h = s.host(host)
	}
	if h == host {
		return scheme + "://" + host + port + rest + trail
	}
	if rest != "" && rest != "/" {
		rest = "/…"
	}
	return scheme + "://" + h + port + rest + trail
}

// paths tokenizes every absolute path in in.
func (s *Scrubber) paths(in string) string {
	var b strings.Builder
	for {
		loc := pathStartRE.FindStringSubmatchIndex(in)
		if loc == nil {
			b.WriteString(in)
			return b.String()
		}
		start := loc[2]
		b.WriteString(in[:start])
		rest := in[start:]
		end := len(rest)
		if !s.system(rest) {
			known := s.knownLen(rest)
			if known > 0 && (known == len(rest) || rest[known] != '/') {
				end = known
			} else {
				tail := rest[known:]
				if l := pathEndRE.FindStringIndex(tail); l != nil {
					tail = tail[:l[0]]
				}
				if f := flagEnd(tail); f >= 0 {
					tail = tail[:f]
				}
				end = known + len(tail)
			}
		} else if i := strings.IndexFunc(rest, func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(`"'\`, r) }); i >= 0 {
			end = i
		}
		p := rest[:end]
		trimmed := strings.TrimRight(p, ".,;:!) ")
		b.WriteString(s.path(trimmed))
		b.WriteString(p[len(trimmed):])
		in = rest[end:]
	}
}

// knownLen is how much of the start of p is a known path: a root, then
// the longest known name at each level.
func (s *Scrubber) knownLen(p string) int {
	cur, n := "", 0
	for _, r := range s.roots {
		if strings.HasPrefix(p, r.path) && (len(p) == len(r.path) || p[len(r.path)] == '/' || !wordByte(p[len(r.path)])) {
			cur, n = r.path, len(r.path)
			break
		}
	}
	if cur == "" {
		return 0
	}
	for n < len(p) && p[n] == '/' {
		best := ""
		for name := range s.tree[cur] {
			if len(name) > len(best) && strings.HasPrefix(p[n+1:], name) {
				best = name
			}
		}
		if best == "" {
			break
		}
		cur, n = cur+"/"+best, n+1+len(best)
	}
	return n
}

func (s *Scrubber) system(p string) bool {
	for _, r := range s.roots {
		if strings.HasPrefix(p, r.path) {
			return false
		}
	}
	return slices.ContainsFunc(systemDirs, func(d string) bool { return strings.HasPrefix(p, d) })
}

// dictionary replaces every recorded literal, longest first, where it
// stands as a word of its own: a letter or digit on neither side.
func (s *Scrubber) dictionary(in string) string {
	if len(s.words) == 0 {
		return in
	}
	if s.wordsRE == nil {
		lits := make([]string, 0, len(s.words))
		for w := range s.words {
			lits = append(lits, regexp.QuoteMeta(w))
		}
		sort.Slice(lits, func(i, j int) bool { return len(lits[i]) > len(lits[j]) })
		s.wordsRE = regexp.MustCompile(`(?i)(` + strings.Join(lits, "|") + `)`)
	}
	var b strings.Builder
	last := 0
	for _, m := range s.wordsRE.FindAllStringIndex(in, -1) {
		lit := in[m[0]:m[1]]
		if cases := s.exact[strings.ToLower(lit)]; !boundary(in, m[0], m[1]) || cases != nil && !cases[lit] {
			continue
		}
		b.WriteString(in[last:m[0]])
		b.WriteString(s.words[strings.ToLower(lit)])
		last = m[1]
	}
	b.WriteString(in[last:])
	return b.String()
}

func wordByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b >= 0x80
}

func boundary(s string, i, j int) bool {
	word := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }
	if i > 0 {
		if r, _ := utf8.DecodeLastRuneInString(s[:i]); word(r) {
			return false
		}
	}
	if j < len(s) {
		if r, _ := utf8.DecodeRuneInString(s[j:]); word(r) {
			return false
		}
	}
	return true
}
