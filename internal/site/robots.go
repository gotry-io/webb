package site

import (
	"bufio"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

// maxRobots is how much of a robots.txt is read, the least RFC 9309 asks for.
const maxRobots = 500 << 10

// maxCrawlDelay is the longest Crawl-delay that is kept.
const maxCrawlDelay = 30 * time.Second

// Robots are the rules of a site's robots.txt for webb (RFC 9309).
type Robots struct {
	rules    []rule
	delay    time.Duration
	unknown  error // why there are none, nil when they were read
	Sitemaps []string
}

type rule struct {
	pattern string
	allow   bool
}

// ParseRobots reads a robots.txt. The rules are those of the groups that name the
// agent, or else of those for every agent.
func ParseRobots(text, agent string) *Robots {
	text = text[:min(len(text), maxRobots)]
	var own, every Robots
	r := &Robots{}
	named := false
	var groups []*Robots // those the lines being read belong to, each once however often it is named
	among := func(g *Robots) {
		if !slices.Contains(groups, g) {
			groups = append(groups, g)
		}
	}
	agents := false // the last line named an agent
	lines := bufio.NewScanner(strings.NewReader(text))
	lines.Buffer(nil, maxRobots+1)
	for lines.Scan() {
		line, _, _ := strings.Cut(strings.TrimPrefix(lines.Text(), "\ufeff"), "#")
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "user-agent":
			if !agents {
				groups = nil
			}
			agents = true
			switch {
			case value == "*":
				among(&every)
			case strings.EqualFold(product(value), agent):
				named = true
				among(&own)
			}
			continue
		case "sitemap":
			r.Sitemaps = append(r.Sitemaps, value)
			continue
		case "allow", "disallow":
			if value != "" {
				for _, g := range groups {
					g.rules = append(g.rules, rule{pattern: patternOf(value), allow: strings.EqualFold(strings.TrimSpace(key), "allow")})
				}
			}
		case "crawl-delay":
			if seconds, err := strconv.ParseFloat(value, 64); err == nil && seconds > 0 {
				for _, g := range groups {
					g.delay = min(time.Duration(min(seconds, maxCrawlDelay.Seconds())*float64(time.Second)), maxCrawlDelay)
				}
			}
		}
		agents = false
	}
	use := every
	if named {
		use = own
	}
	r.rules, r.delay = use.rules, use.delay
	return r
}

// product is the name in a user-agent line, without a version.
func product(value string) string {
	end := strings.IndexFunc(value, func(r rune) bool {
		return r != '-' && r != '_' && (r < 'a' || r > 'z') && (r < 'A' || r > 'Z')
	})
	if end < 0 {
		return value
	}
	return value[:end]
}

// decoded is a path with its escapes read, so that two spellings of a character match. Only
// the characters that mean something in a rule stay escaped (RFC 9309, section 2.2.3).
func decoded(path string) string {
	if out, err := url.PathUnescape(path); err == nil {
		path = out
	}
	return special.Replace(path)
}

var special = strings.NewReplacer("*", "%2A", "$", "%24")

// patternOf is the path of a rule, decoded but for each * and a $ at its end.
func patternOf(path string) string {
	path, whole := strings.CutSuffix(path, "$")
	parts := strings.Split(path, "*")
	for i, part := range parts {
		parts[i] = decoded(part)
	}
	if path = strings.Join(parts, "*"); whole {
		path += "$"
	}
	return path
}

// Allows reports whether the rules let an address be read: the longest rule that matches
// it decides, an allowing one before a forbidding one of the same length.
func (r *Robots) Allows(u *url.URL) bool {
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	if u.RawQuery != "" {
		path += "?" + u.RawQuery
	}
	if path == "/robots.txt" {
		return true
	}
	path = decoded(path)
	best, allowed := -1, true
	for _, rule := range r.rules {
		if n := len(rule.pattern); (n > best || n == best && rule.allow) && matches(rule.pattern, path) {
			best, allowed = n, rule.allow
		}
	}
	return allowed
}

// refuses returns the failure of an address the rules ask not to read. Without rules there
// is none.
func (r *Robots) refuses(u *url.URL) error {
	switch {
	case r == nil:
		return nil
	case r.unknown != nil:
		return r.unknown
	case !r.Allows(u):
		return failure.New(failure.Robots, "the robots.txt of %s asks not to read this page", u.Host)
	}
	return nil
}

// matches reports whether a pattern begins a path: * stands for any characters, and $ at
// its end for the path's end.
func matches(pattern, path string) bool {
	pattern, whole := strings.CutSuffix(pattern, "$")
	first, more, starred := strings.Cut(pattern, "*")
	rest, begins := strings.CutPrefix(path, first)
	if !begins || !starred { // as nearly all are, of which a site may have thousands
		return begins && (!whole || rest == "")
	}
	parts := strings.Split(more, "*")
	for i, part := range parts {
		if whole && i == len(parts)-1 {
			return strings.HasSuffix(rest, part)
		}
		at := strings.Index(rest, part)
		if at < 0 {
			return false
		}
		rest = rest[at+len(part):]
	}
	return !whole || rest == ""
}
