package session

import (
	"cmp"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
)

// A Visit is a session used for one page: what it held at first, and what the site has
// changed since. It is safe for concurrent use.
type Visit struct {
	Name string
	Made int64 // tells the login from others under the same name

	clock clock.Clock
	hosts []string

	mu      sync.Mutex
	cookies map[place]Cookie
	stored  map[string]map[string]string // local storage, by host
	changed Changes
}

// A place is what tells one cookie from another.
type place struct{ name, domain, path string }

func (c Cookie) place() place { return place{c.Name, c.Domain, c.Path} }

// Changes are what a site did to a session.
type Changes struct {
	cookies map[place]*Cookie             // nil for one that was cleared
	stored  map[string]map[string]*string // likewise, by host
}

// None reports whether there are none.
func (c Changes) None() bool { return len(c.cookies)+len(c.stored) == 0 }

// Visit begins the reading of a page with a session.
func (s *State) Visit(name string, made int64, c clock.Clock) *Visit {
	v := &Visit{Name: name, Made: made, clock: c, hosts: s.Hosts, cookies: map[place]Cookie{}, stored: map[string]map[string]string{},
		changed: Changes{map[place]*Cookie{}, map[string]map[string]*string{}}}
	for _, c := range s.Cookies {
		v.cookies[c.place()] = c
	}
	for _, o := range s.Origins {
		v.stored[o.Origin] = map[string]string{}
		for _, e := range o.LocalStorage {
			v.stored[o.Origin][e.Name] = e.Value
		}
	}
	return v
}

// Change applies what a site changed. Everything else stays as it is by now.
func (s *State) Change(c Changes, now time.Time) error {
	s.Cookies = slices.DeleteFunc(slices.Clone(s.Cookies), func(old Cookie) bool {
		_, other := c.cookies[old.place()]
		return other
	})
	for _, at := range slices.SortedFunc(maps.Keys(c.cookies), func(a, b place) int {
		return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.domain, b.domain), cmp.Compare(a.path, b.path))
	}) {
		if set := c.cookies[at]; set != nil {
			s.Cookies = append(s.Cookies, *set)
		}
	}
	for _, host := range slices.Sorted(maps.Keys(c.stored)) {
		held := map[string]string{}
		s.Origins = slices.DeleteFunc(slices.Clone(s.Origins), func(o Origin) bool {
			if o.Origin != host {
				return false
			}
			for _, e := range o.LocalStorage {
				held[e.Name] = e.Value
			}
			return true
		})
		for name, value := range c.stored[host] {
			if delete(held, name); value != nil {
				held[name] = *value
			}
		}
		s.Origins = append(s.Origins, OriginOf(host, held))
	}
	return s.Check(now)
}

// Changes are what the site changed so far.
func (v *Visit) Changes() Changes {
	v.mu.Lock()
	defer v.mu.Unlock()
	out := Changes{maps.Clone(v.changed.cookies), map[string]map[string]*string{}}
	for host, entries := range v.changed.stored {
		out.stored[host] = maps.Clone(entries)
	}
	return out
}

// Hosts are those the session is for.
func (v *Visit) Hosts() []string { return v.hosts }

// Host is the first of the hosts that a cookie is for.
func (v *Visit) Host(c Cookie) string {
	for _, host := range v.hosts {
		if u, err := url.Parse(host); err == nil && c.reaches(u) {
			return host
		}
	}
	return ""
}

// For reports whether the session is for an address.
func (v *Visit) For(u *url.URL) bool { return slices.Contains(v.hosts, Host(u)) }

// Bars reports whether an address is one that a browser might send the session's cookies
// to although it is not for it: of the same domain as one of its hosts.
func (v *Visit) Bars(u *url.URL) bool {
	return !v.For(u) && slices.ContainsFunc(v.hosts, func(host string) bool {
		to, err := url.Parse(host)
		return err == nil && address.Site(to.Hostname()) == address.Site(u.Hostname())
	})
}

// Spent reports whether nothing is left to be sent: each cookie has ended.
func (v *Visit) Spent() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	for _, c := range v.cookies {
		if !c.ended(v.clock.Now()) {
			return false
		}
	}
	return len(v.stored) == 0
}

// Cookie is the header that a request to an address the session is for carries, empty for
// none.
func (v *Visit) Cookie(u *url.URL) string {
	path := cmp.Or(u.EscapedPath(), "/")
	var sent []Cookie
	for _, c := range v.Cookies() {
		if c.reaches(u) && (path == c.Path || strings.HasPrefix(path, c.Path) && (c.Path[len(c.Path)-1] == '/' || path[len(c.Path)] == '/')) {
			sent = append(sent, c)
		}
	}
	slices.SortStableFunc(sent, func(a, b Cookie) int { return len(b.Path) - len(a.Path) })
	var pairs []string
	for _, c := range sent {
		pairs = append(pairs, c.pair())
	}
	return strings.Join(pairs, "; ")
}

// Cookies are those that have not ended, in an order that stays.
func (v *Visit) Cookies() []Cookie {
	v.mu.Lock()
	defer v.mu.Unlock()
	now := v.clock.Now()
	out := slices.DeleteFunc(slices.Collect(maps.Values(v.cookies)), func(c Cookie) bool { return c.ended(now) })
	slices.SortFunc(out, func(a, b Cookie) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.Domain, b.Domain), cmp.Compare(a.Path, b.Path))
	})
	return out
}

// Answered takes the cookies that an answer from one of the session's hosts sets.
func (v *Visit) Answered(u *url.URL, h http.Header) {
	for _, line := range h["Set-Cookie"] {
		if c, ok := read(line, u, v.clock.Now()); ok {
			v.set(c)
		}
	}
}

// read reads a line that sets a cookie, as RFC 6265 has it. One that is not the host's to
// set is none.
func read(line string, u *url.URL, now time.Time) (Cookie, bool) {
	pair, attributes, _ := strings.Cut(line, ";")
	name, value, ok := strings.Cut(pair, "=")
	// Browsers take values that the library does not, such as JSON.
	said, err := http.ParseSetCookie("of=webb;" + attributes)
	c := Cookie{Name: strings.TrimSpace(name), Value: strings.TrimSpace(value), Domain: u.Hostname(), Path: "/", Expires: -1}
	if err != nil || !ok || c.Name == "" {
		return c, false
	}
	c.HTTPOnly, c.Secure = said.HttpOnly, said.Secure
	if c.Secure && u.Scheme != "https" {
		return c, false
	}
	if domain := strings.ToLower(strings.TrimPrefix(said.Domain, ".")); domain != "" && domain != c.Domain || domain == c.Domain && !shared(domain) {
		if c.Domain = "." + domain; shared(domain) || !c.reaches(u) {
			return c, false
		}
	}
	switch at := strings.LastIndexByte(u.EscapedPath(), '/'); {
	case strings.HasPrefix(said.Path, "/"):
		c.Path = said.Path
	case at > 0:
		c.Path = u.EscapedPath()[:at]
	}
	c.SameSite = map[http.SameSite]string{http.SameSiteStrictMode: "Strict", http.SameSiteLaxMode: "Lax", http.SameSiteNoneMode: "None"}[said.SameSite]
	switch {
	case said.MaxAge < 0:
		c.Expires = 1
	case said.MaxAge > 0:
		c.Expires = float64(now.Unix() + int64(said.MaxAge))
	case !said.Expires.IsZero():
		c.Expires = max(float64(said.Expires.Unix()), 1)
	}
	return c, true
}

// shared reports whether a name is no domain of anybody's own, such as co.uk, or an
// address, below which there is nothing.
func shared(domain string) bool {
	suffix, _ := publicsuffix.PublicSuffix(domain)
	return suffix == domain || numeric(domain)
}

// set takes a cookie, or clears one when it has ended.
func (v *Visit) set(c Cookie) {
	v.mu.Lock()
	defer v.mu.Unlock()
	at := c.place()
	old, held := v.cookies[at]
	switch {
	case !c.ended(v.clock.Now()):
		if old != c {
			v.cookies[at], v.changed.cookies[at] = c, &c
		}
	case held:
		delete(v.cookies, at)
		v.changed.cookies[at] = nil
	}
}

// Browsed takes what a browser did to the cookies while it had them: those it held before
// and after. It may keep one for less long than it was told, so what it was given does not
// say what has changed.
func (v *Visit) Browsed(before, after []Cookie) {
	was := map[place]Cookie{}
	for _, c := range before {
		was[c.place()] = c
	}
	for _, c := range after {
		if old, held := was[c.place()]; (!held || old != c) && v.Host(c) != "" {
			v.set(c)
		}
		delete(was, c.place())
	}
	for _, c := range was {
		c.Expires = 1
		v.set(c)
	}
}

// Stores reports whether the session has local storage for the pages of an address.
func (v *Visit) Stores(u *url.URL) bool { return len(v.Stored(Host(u))) > 0 }

// Stored is the local storage for one of the hosts.
func (v *Visit) Stored(host string) map[string]string {
	v.mu.Lock()
	defer v.mu.Unlock()
	return maps.Clone(v.stored[host])
}

// Store takes the local storage of one of the hosts as a page has left it.
func (v *Visit) Store(host string, now map[string]string) {
	v.mu.Lock()
	defer v.mu.Unlock()
	changed := map[string]*string{}
	for name := range v.stored[host] {
		if _, held := now[name]; !held {
			changed[name] = nil
		}
	}
	for name, value := range now {
		if old, held := v.stored[host][name]; !held || old != value {
			changed[name] = &value
		}
	}
	if len(changed) == 0 || !slices.Contains(v.hosts, host) {
		return
	}
	v.stored[host] = maps.Clone(now)
	if v.changed.stored[host] == nil {
		v.changed.stored[host] = map[string]*string{}
	}
	maps.Copy(v.changed.stored[host], changed)
}

// NotFor is the failure of a page that was asked for with a session of other hosts.
func (v *Visit) NotFor(u *url.URL) error {
	return invalid("session: this one is for %s, and not for %s", strings.Join(v.hosts, ", "), Host(u))
}

// LedAway is the failure of a page that led to a host the session is not for.
func (v *Visit) LedAway(from, to *url.URL) *failure.Error {
	return failure.New(failure.Session, "%s led to %s, which the session is not for: it has run out, or has to name that host too", from.Hostname(), failure.Said(Host(to)))
}

var (
	login  = regexp.MustCompile(`(?i)/(log|sign)[-_]?(in|on)(\.[a-z]+)?(/|$)`)
	logout = regexp.MustCompile(`(?i)(log|sign)out|[^a-z](log|sign)([-_]out|[-_]?off)([^a-z]|$)`)
)

// LogsIn reports whether an address says that one logs in there.
func LogsIn(route string) bool { return login.MatchString(route) }

// LogsOut reports whether an address says that opening it ends a login.
func LogsOut(u *url.URL) bool { return logout.MatchString(u.EscapedPath() + "?" + u.RawQuery) }
