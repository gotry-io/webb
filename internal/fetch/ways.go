package fetch

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

// Several ways out (docs/design/refusals.md, Several ways out).

// Direct is the name of the way out without a proxy.
const Direct = "direct"

// ErrNoTime is what is returned for a way that there is no time left for.
var ErrNoTime = errors.New("no time is left for another way out")

// refused are the failures of one who is not let in, or does not get as far as the site. By
// another way out they may not be.
var refused = []failure.Code{failure.Refused, failure.Challenge, failure.RateLimited, failure.Network, failure.Timeout}

// Through has a host asked by each of the ways that are named in turn, until it lets one in.
// The one that it let in last goes first, for some days. ask does so by one of them, and is
// told how many are left after that. Of a list, it returns those that were tried and what came
// of each. The error is that of the last, and says what became of the others.
func (c *Client) Through(ctx context.Context, host string, names []string, ask func(name string, left int) error) (tried []failure.Way, err error) {
	if len(names) < 2 {
		return nil, ask(strings.Join(names, ""), 0)
	}
	if err := c.Knows(names); err != nil {
		return nil, err
	}
	of := host + " " + strings.Join(names, ",")
	order := c.order.First(of, names, c.clock.Now())
	for i, name := range order {
		asked := ask(name, len(order)-1-i)
		if errors.Is(asked, ErrNoTime) && i > 0 {
			failure.Of(err).Add("; no time was left for %s", strings.Join(order[i:], ", "))
			break
		}
		err = asked
		tried = append(tried, failure.Of(err).By(name))
		if ctx.Err() != nil || !failure.Is(err, refused...) {
			break
		}
	}
	last := tried[len(tried)-1]
	f := failure.Of(err)
	c.order.Let(of, last.Proxy, err == nil || f != nil && f.Status != 0 && !failure.Is(err, refused...), c.clock.Now())
	if f != nil {
		f.Ways = tried
	}
	if f != nil && len(tried) > 1 {
		var before []string
		for _, way := range tried[:len(tried)-1] {
			before = append(before, way.Proxy+" ("+string(way.Code)+")")
		}
		f.Add("; that was by %s, after %s", last.Proxy, strings.Join(before, ", "))
	}
	return tried, err
}

// Knows refuses names of which one stands for no way out.
func (c *Client) Knows(names []string) error {
	for _, name := range names {
		if _, err := c.By(name, ""); err != nil {
			return err
		}
	}
	return nil
}

const (
	// lasting is how long a way that a host let in goes before the others. Then they are tried
	// in the order of their user, who names the cheapest first.
	lasting = 7 * 24 * time.Hour
	mostLet = 10_000
)

// An Order is that in which several ways to ask a host are tried: the one that it let in last
// goes first.
type Order struct {
	mu  sync.Mutex
	way map[string]entrance
}

type entrance struct {
	name  string
	until time.Time
}

// First are the names of a list in the order they are tried.
func (l *Order) First(of string, names []string, now time.Time) []string {
	l.mu.Lock()
	defer l.mu.Unlock()
	known, ok := l.way[of]
	if !ok || !known.until.After(now) {
		return names
	}
	order := []string{known.name}
	for _, name := range names {
		if name != known.name {
			order = append(order, name)
		}
	}
	return order
}

// Let takes note of the way that was tried last, and whether the host let it in.
func (l *Order) Let(of, name string, in bool, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !in {
		delete(l.way, of)
		return
	}
	if known, ok := l.way[of]; ok && known.name == name && known.until.After(now) {
		return // the others get their turn when its time is over
	}
	if l.way == nil || len(l.way) >= mostLet {
		l.way = map[string]entrance{}
	}
	l.way[of] = entrance{name, now.Add(lasting)}
}

// By is the client whose requests go out by the way of a name, c itself when that is empty.
// Each way takes turns of its own: a site that is asked from several places hears from each no
// more often than from one. Where a proxy leads out in many places, the client keeps to one
// of them: always the same for the same text in keep, and another each time without one.
func (c *Client) By(name, keep string) (*Client, error) {
	by, ok := c.ways[name]
	switch {
	case ok:
	case name == "", name == Direct && c.proxy == nil:
		by = c
	case name == Direct:
		return nil, failure.New(failure.InvalidRequest, "proxy: everything goes out by a proxy here, and %s is to be had when the environment has %sDIRECT=%s", Direct, byName, Direct)
	default:
		_, err := c.proxies.Named(name)
		return nil, err
	}
	if by.many == nil {
		return by, nil
	}
	return by.with(inOne(by.many, keep)), nil
}

// Way is what the way out of the client's requests is called.
func (c *Client) Way() string { return c.way }

// with is a client like c with another proxy.
func (c *Client) with(proxy *url.URL) *Client {
	out := &Client{product: c.product, agent: c.agent, guard: c.guard, proxy: proxy, way: c.way, proxies: c.proxies, ways: c.ways, lists: c.lists, clock: c.clock, turns: c.turns, most: c.most}
	out.strict, out.insecure = out.transport(false), out.transport(true)
	for _, t := range []*http.Transport{out.strict, out.insecure} {
		t.IdleConnTimeout = 5 * time.Second // nobody uses the client after its page
	}
	return out
}

// oneOf stands in the login of a proxy that leads out in many places, and has the
// connections that say the same there leave by the same one.
const oneOf = "{session}"

// many is the address of a proxy that leads out in many places, nil for another.
func many(proxy *url.URL) *url.URL {
	if proxy == nil || proxy.User == nil {
		return nil
	}
	password, _ := proxy.User.Password()
	if !strings.Contains(proxy.User.Username()+password, oneOf) {
		return nil
	}
	return proxy
}

// inOne is the address of a proxy that leads out in many places, for one of them.
func inOne(many *url.URL, keep string) *url.URL {
	// Those who sell such proxies differ in what they take: eight letters and digits do for all.
	word := rand.Text()
	if keep != "" {
		sum := sha256.Sum256([]byte(keep))
		word = base32.StdEncoding.EncodeToString(sum[:])
	}
	place := strings.NewReplacer(oneOf, strings.ToLower(word[:8]))
	out := *many
	if password, has := many.User.Password(); has {
		out.User = url.UserPassword(place.Replace(many.User.Username()), place.Replace(password))
	} else {
		out.User = url.User(place.Replace(many.User.Username()))
	}
	return &out
}
