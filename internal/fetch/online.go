package fetch

import (
	"context"
	"net"
	"net/url"
	"slices"
	"sync"
	"time"

	"golang.org/x/net/publicsuffix"
)

const (
	witnesses = 3                // sites that are asked whether this machine is online
	fresh     = time.Minute      // how long it is taken for what it was found to be
	knock     = 10 * time.Second // how long a site has to answer
	outage    = 24 * time.Hour   // the longest that is believed to be this machine's
)

// A line is what the client knows of this machine's own way to the internet.
type line struct {
	asking sync.Mutex // held by who finds out

	mu       sync.Mutex
	answered []place   // the sites that answered last, the newest first
	heard    time.Time // when one of them last did
	silent   time.Time // when they were last asked, and none answered
}

// A place is where a site answers. Its site is what its owner has registered, so that
// another of the owner's names is no other site.
type place struct{ site, addr string }

func placeOf(u *url.URL) place {
	host, port := u.Hostname(), u.Port()
	if port == "" {
		port = map[string]string{"http": "80", "https": "443"}[u.Scheme]
	}
	p := place{addr: net.JoinHostPort(host, port)}
	p.site = p.addr
	if net.ParseIP(host) == nil {
		if name, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
			p.site = name
		}
	}
	return p
}

// answers takes note that a site answered.
func (l *line) answers(u *url.URL, now time.Time) {
	p := placeOf(u)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.heard = now
	l.answered = slices.DeleteFunc(l.answered, func(o place) bool { return o.site == p.site })
	l.answered = slices.Insert(l.answered, 0, p)
	l.answered = l.answered[:min(len(l.answered), witnesses+1)]
}

// known is whether the machine is online, if that is known, and else whom to ask.
func (l *line) known(u *url.URL, now time.Time) (online, known bool, others []place) {
	l.mu.Lock()
	defer l.mu.Unlock()
	since := now.Sub(l.heard)
	if since < fresh || since > outage {
		return true, true, nil
	}
	if now.Sub(l.silent) < fresh {
		return false, true, nil
	}
	not := placeOf(u).site
	others = slices.DeleteFunc(slices.Clone(l.answered), func(o place) bool { return o.site == not })
	return true, len(others) == 0, others[:min(len(others), witnesses)]
}

// Online reports whether it is the site at an address that does not answer, and not this
// machine that is offline. Unless a site just answered, the last others that did are
// connected to, and the machine is offline when none lets it in. A client that knows no
// other site, or has heard of none for a day, blames the one that does not answer.
func (c *Client) Online(ctx context.Context, u *url.URL) bool {
	c.line.asking.Lock()
	defer c.line.asking.Unlock()
	online, known, others := c.line.known(u, c.clock.Now())
	if known {
		return online
	}
	asked, cancel := context.WithTimeout(ctx, knock)
	defer cancel()
	in := make(chan bool, len(others))
	for _, o := range others {
		go func() {
			conn, err := c.Dial(asked, o.addr)
			if err == nil {
				conn.Close()
			}
			in <- err == nil
		}()
	}
	for range others {
		online = <-in
		if online {
			break
		}
	}
	if !online && ctx.Err() != nil {
		return true // nobody waited for their answers, which says nothing of the machine
	}
	c.line.mu.Lock()
	defer c.line.mu.Unlock()
	if online {
		c.line.heard = c.clock.Now()
	} else {
		c.line.silent = c.clock.Now()
	}
	return online
}
