// Package session holds logins: what a browser keeps so that a site knows its visitor
// again, and the hosts it is for (docs/design/sessions.md). What is in one is a
// credential: no failure of this package repeats any of it.
package session

import (
	"maps"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/http/httpguts"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/wire"
)

const (
	// MaxSize is how large a session is at most, as JSON.
	MaxSize = 4 << 20
	// MaxHosts is how many hosts it is for at most.
	MaxHosts = 20
)

// A State is a login. Its JSON is the API's: a storage state as Playwright writes it, with
// the hosts it is for.
type State struct {
	Hosts   []string `json:"hosts"` // each with its scheme: https://app.example.com
	Cookies []Cookie `json:"cookies"`
	Origins []Origin `json:"origins"`
}

// A Cookie is one of a browser's.
type Cookie struct {
	Name     string  `json:"name"`
	Value    string  `json:"value"`
	Domain   string  `json:"domain"` // begins with a dot when it is for the hosts below it too
	Path     string  `json:"path"`
	Expires  float64 `json:"expires"` // in Unix seconds, -1 for never
	HTTPOnly bool    `json:"httpOnly"`
	Secure   bool    `json:"secure"`
	SameSite string  `json:"sameSite,omitzero"` // Strict, Lax or None
}

// An Origin is what the pages of a host keep in local storage.
type Origin struct {
	Origin       string  `json:"origin"`
	LocalStorage []Entry `json:"localStorage"`
}

// An Entry is one of local storage's.
type Entry struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

// OriginOf is the local storage of a host, in an order that stays.
func OriginOf(host string, entries map[string]string) Origin {
	o := Origin{Origin: host}
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		o.LocalStorage = append(o.LocalStorage, Entry{name, entries[name]})
	}
	return o
}

// Place is what a session's login is tied to: the hosts it is made for. A proxy that leads out
// in many places keeps to the same one for it, when the login is made and with each page after.
func Place(hosts []string) string { return strings.Join(slices.Sorted(slices.Values(hosts)), " ") }

func invalid(format string, args ...any) error {
	return failure.New(failure.InvalidRequest, format, args...)
}

// Read reads a session and checks it whole.
func Read(text []byte, now time.Time) (*State, error) {
	s := &State{}
	if err := wire.Read(text, s); err != nil {
		return nil, err
	}
	return s, s.Check(now)
}

// Held reads a session that was checked when it was written. What has expired since is
// still in it.
func Held(text []byte) (*State, error) {
	s := &State{}
	return s, wire.Read(text, s)
}

// Write is what Read reads.
func (s *State) Write() ([]byte, error) {
	text, err := wire.Write(s)
	if err == nil && len(text) > MaxSize {
		return nil, invalid("the session is larger than %d MB", MaxSize>>20)
	}
	return text, err
}

// Host is the scheme and host of an address, as a session names them.
func Host(u *url.URL) string { return u.Scheme + "://" + u.Host }

// named checks the hosts, and writes each in the one form it is compared by.
func (s *State) named() error {
	if n := len(s.Hosts); n == 0 || n > MaxHosts {
		return invalid("hosts: a session names 1 to %d hosts, not %d", MaxHosts, n)
	}
	var hosts []string
	for i, text := range s.Hosts {
		u, err := address.Parse(text)
		if err != nil {
			return invalid("hosts.%d: %s", i, failure.Of(err).Message)
		}
		if strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
			return invalid("hosts.%d: this is a scheme and a host, as in https://app.example.com", i)
		}
		if !slices.Contains(hosts, Host(u)) {
			hosts = append(hosts, Host(u))
		}
	}
	s.Hosts = hosts
	return nil
}

// Check checks a session whole, and leaves out what is for none of its hosts and what has
// expired.
func (s *State) Check(now time.Time) error {
	if err := s.named(); err != nil {
		return err
	}
	var cookies []Cookie
	for i, c := range s.Cookies {
		if c.Path == "" {
			c.Path = "/"
		}
		c.Domain = strings.ToLower(c.Domain)
		switch {
		case c.Name == "" && c.Value == "" || strings.Contains(c.Name, "=") || strings.Contains(c.pair(), ";") || !httpguts.ValidHeaderFieldValue(c.pair()):
			return invalid("cookies.%d: this is not a cookie webb can send", i)
		case strings.Trim(c.Domain, ".") == "":
			return invalid("cookies.%d.domain: this names the host the cookie is for", i)
		case c.Path[0] != '/':
			return invalid("cookies.%d.path: a path begins with /", i)
		case c.SameSite != "" && c.SameSite != "Strict" && c.SameSite != "Lax" && c.SameSite != "None":
			return invalid("cookies.%d.sameSite: this is Strict, Lax or None", i)
		}
		if s.wants(c) && !c.ended(now) {
			cookies = append(cookies, c)
		}
	}
	s.Cookies = cookies
	var origins []Origin
	for i, o := range s.Origins {
		u, err := address.Parse(o.Origin)
		if err != nil {
			return invalid("origins.%d.origin: this is a scheme and a host, as in https://app.example.com", i)
		}
		if o.Origin = Host(u); slices.Contains(s.Hosts, o.Origin) && len(o.LocalStorage) > 0 {
			origins = append(origins, o)
		}
	}
	s.Origins = origins
	if len(cookies)+len(origins) == 0 {
		return invalid("the session holds nothing for %s: neither a cookie that has not expired nor local storage", strings.Join(s.Hosts, ", "))
	}
	return nil
}

// Entries counts those of local storage.
func (s *State) Entries() (n int) {
	for _, o := range s.Origins {
		n += len(o.LocalStorage)
	}
	return n
}

// Ends is when the last of its cookies does, the zero time when that is never or there is
// local storage, which does not end.
func (s *State) Ends() (at time.Time) {
	if len(s.Origins) > 0 {
		return time.Time{}
	}
	for _, c := range s.Cookies {
		if c.Expires <= 0 {
			return time.Time{}
		}
		if ends := time.Unix(int64(c.Expires), 0).UTC(); ends.After(at) {
			at = ends
		}
	}
	return at
}

// wants reports whether a cookie is for one of the session's hosts.
func (s *State) wants(c Cookie) bool { return (&Visit{hosts: s.Hosts}).Host(c) != "" }

func (c Cookie) pair() string {
	if c.Name == "" {
		return c.Value
	}
	return c.Name + "=" + c.Value
}

// reaches reports whether a cookie is for a host, whatever the path.
func (c Cookie) reaches(u *url.URL) bool {
	if c.Secure && u.Scheme != "https" {
		return false
	}
	host := u.Hostname()
	return host == c.Domain || c.Domain[0] == '.' && (host == c.Domain[1:] || strings.HasSuffix(host, c.Domain) && !numeric(host))
}

func (c Cookie) ended(now time.Time) bool {
	return c.Expires > 0 && c.Expires <= float64(now.Unix())
}

func numeric(host string) bool {
	_, err := netip.ParseAddr(host)
	return err == nil
}
