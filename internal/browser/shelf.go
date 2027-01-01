package browser

import (
	"bytes"
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"mime"
	"net/textproto"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/gotry-io/webb/internal/clock"
)

const (
	mostShelved = 500 << 20 // bytes of all files of a shelf
	mostOfOne   = 16 << 20  // bytes of a script, unpacked
	mostHands   = 4         // scripts that are handed to the browser at a time, each of which is in memory whole

	// forGood is how long a site lets a script be kept that it never changes: a new one has
	// another address.
	forGood = 30 * 24 * time.Hour
	// trusted is how long such a script is used without asking. A site that changes it all the
	// same is shown with the old one for no longer.
	trusted = 7 * 24 * time.Hour
)

// A shelf keeps the scripts and styles of pages in a directory, for as long as their sites
// allow (docs/design/reading.md, What is kept of a page). Each has a file, whose time is that
// of its last use. What cannot be written or read is not there, and is asked of its site.
type shelf struct {
	directory string
	clock     clock.Clock
	most      int64         // bytes of all files
	hands     chan struct{} // holds one for each script that is handed to the browser
	enc       *zstd.Encoder
	dec       *zstd.Decoder

	mu   sync.Mutex
	size int64 // of the files, -1 until they were counted
}

// newShelf is a shelf in a directory, which is made when something is kept. It is nil without one.
func newShelf(directory string, c clock.Clock) *shelf {
	if directory == "" {
		return nil
	}
	s := &shelf{directory: directory, clock: c, most: mostShelved, hands: make(chan struct{}, mostHands), size: -1}
	// Their errors are about options, and there are only these.
	s.enc, _ = zstd.NewWriter(nil, zstd.WithEncoderLevel(zstd.SpeedDefault), zstd.WithEncoderConcurrency(1))
	s.dec, _ = zstd.NewReader(nil, zstd.WithDecoderMaxMemory(mostOfOne), zstd.WithDecoderConcurrency(1))
	return s
}

// A kept is a script or a style as its site sent it.
type kept struct {
	Headers [][2]string `json:"headers"` // those that the browser goes by
	Until   time.Time   `json:"until"`   // when its site is asked about it again, zero for each time
	Tag     string      `json:"etag,omitzero"`
	Changed string      `json:"last_modified,omitzero"`

	packed []byte
}

// name is the name of the file for what was asked for in the same way.
func (s *shelf) name(asked ...string) string {
	h := sha256.New()
	for _, text := range asked {
		h.Write([]byte(strconv.Quote(text)))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// find is what is kept under a name, nil when nothing is.
func (s *shelf) find(name string) *kept {
	at := filepath.Join(s.directory, name)
	text, err := os.ReadFile(at)
	if err != nil {
		return nil
	}
	head, packed, _ := bytes.Cut(text, []byte("\n"))
	k := &kept{packed: packed}
	if json.Unmarshal(head, k) != nil {
		s.forget(name)
		return nil
	}
	now := s.clock.Now()
	os.Chtimes(at, now, now)
	return k
}

// body is the script itself. It has a sum of its own, by which a damaged file is known.
func (s *shelf) body(k *kept) ([]byte, error) { return s.dec.DecodeAll(k.packed, nil) }

// keep keeps a script under a name, in the place of what was there.
func (s *shelf) keep(name string, k *kept, body []byte) {
	head, err := json.Marshal(k)
	if err != nil {
		return
	}
	text := s.enc.EncodeAll(body, append(head, '\n'))
	if os.MkdirAll(s.directory, 0o700) != nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.size < 0 {
		s.sweep()
	}
	// A file is there whole or not at all: it gets its name last.
	f, err := os.CreateTemp(s.directory, "new-")
	if err != nil {
		return
	}
	_, err = f.Write(text)
	now, at := s.clock.Now(), filepath.Join(s.directory, name)
	if err = errors.Join(err, f.Close()); err == nil {
		os.Chtimes(f.Name(), now, now)
		if before, gone := os.Stat(at); gone == nil {
			s.size -= before.Size()
		}
		err = os.Rename(f.Name(), at)
	}
	if err != nil {
		os.Remove(f.Name())
		s.size = -1
		return
	}
	if s.size += int64(len(text)); s.size > s.most {
		s.sweep()
	}
}

// forget lets go of what is kept under names.
func (s *shelf) forget(names ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, name := range names {
		at := filepath.Join(s.directory, name)
		if f, err := os.Stat(at); err == nil && os.Remove(at) == nil && s.size > 0 {
			s.size -= f.Size()
		}
	}
}

// sweep counts the files, and when they are too large, removes those that were not used for the
// longest time, until a tenth of the room is free. s.mu is held.
func (s *shelf) sweep() {
	entries, _ := os.ReadDir(s.directory)
	var files []fs.FileInfo
	s.size = 0
	for _, e := range entries {
		if f, err := e.Info(); err == nil && f.Mode().IsRegular() {
			files = append(files, f)
			s.size += f.Size()
		}
	}
	if s.size <= s.most {
		return
	}
	slices.SortFunc(files, func(a, b fs.FileInfo) int {
		return cmp.Or(a.ModTime().Compare(b.ModTime()), strings.Compare(a.Name(), b.Name()))
	})
	for _, f := range files {
		if s.size <= s.most-s.most/10 {
			return
		}
		if os.Remove(filepath.Join(s.directory, f.Name())) == nil {
			s.size -= f.Size()
		}
	}
}

// replayed are the headers of an answer that the browser goes by once it has the script.
var replayed = []string{"Access-Control-Allow-Origin", "Access-Control-Allow-Credentials", "Cross-Origin-Resource-Policy", "Referrer-Policy", "Timing-Allow-Origin", "X-Content-Type-Options"}

// told are the headers by which an answer may differ: those that are part of a file's name, and
// what the browser sends with every script alike.
var told = []string{"Accept", "Accept-Encoding", "Accept-Language", "Origin", "Access-Control-Request-Headers", "Access-Control-Request-Method"}

// permits says how an answer that came at a time may be kept, by the rules for a browser's own
// cache (RFC 9111), and nil when it may not. It is kept only where its site says for how long, or
// gives something to ask by whether it is still the same.
func permits(h textproto.MIMEHeader, now time.Time) *kept {
	kind, _, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil || kind != "text/css" && !strings.HasSuffix(kind, "javascript") && !strings.HasSuffix(kind, "ecmascript") {
		return nil // such as a page that says no, with the status of one that says yes
	}
	for _, list := range h.Values("Vary") {
		for name := range strings.SplitSeq(list, ",") {
			if name = textproto.CanonicalMIMEHeaderKey(strings.TrimSpace(name)); name != "" && !slices.Contains(told, name) {
				return nil
			}
		}
	}
	says := map[string]string{}
	for _, list := range h.Values("Cache-Control") {
		for part := range strings.SplitSeq(list, ",") {
			name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
			says[strings.ToLower(name)] = strings.Trim(value, `"`)
		}
	}
	has := func(name string) bool { _, ok := says[name]; return ok }
	if has("no-store") || has("private") {
		return nil
	}
	k := &kept{Tag: h.Get("Etag"), Changed: h.Get("Last-Modified")}
	// Chromium gives the script as text, whatever it came in.
	k.Headers = append(k.Headers, [2]string{"Content-Type", kind + "; charset=utf-8"})
	for _, name := range replayed {
		for _, value := range h.Values(name) {
			k.Headers = append(k.Headers, [2]string{name, value})
		}
	}
	// What the site says of the script counts, and not how much of it is left: a server on the way
	// may have had it for weeks.
	if allowed := lifetime(h, says, now); !has("no-cache") && (allowed >= forGood || has("immutable")) {
		if left := allowed - age(h); left > 0 {
			k.Until = now.Add(min(left, trusted))
		}
	}
	if k.Until.IsZero() && k.Tag == "" && k.Changed == "" {
		return nil
	}
	return k
}

// lifetime is how long an answer may be used from when the site gave it.
func lifetime(h textproto.MIMEHeader, says map[string]string, now time.Time) time.Duration {
	const most = 10 * 365 * 24 * time.Hour // more is said, and does not fit
	if text, ok := says["max-age"]; ok {
		seconds, err := strconv.ParseInt(text, 10, 64)
		if err != nil || seconds < 0 {
			return 0
		}
		return time.Duration(min(seconds, int64(most/time.Second))) * time.Second
	}
	until, err := parseTime(h.Get("Expires"))
	if err != nil {
		return 0
	}
	since, err := parseTime(h.Get("Date"))
	if err != nil {
		since = now
	}
	return until.Sub(since)
}

// age is for how long a server on the way has had an answer.
func age(h textproto.MIMEHeader) time.Duration {
	seconds, err := strconv.ParseInt(h.Get("Age"), 10, 32)
	if err != nil || seconds < 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

// parseTime reads a time as headers have it.
func parseTime(text string) (time.Time, error) {
	return time.Parse("Mon, 02 Jan 2006 15:04:05 GMT", text)
}
