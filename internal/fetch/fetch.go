// Package fetch makes every request webb sends (docs/design/reading.md, Requests). It
// spaces the requests to a host, keeps to what the host asks, refuses addresses that may
// not be reached, and tells a page from a refusal.
package fetch

import (
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"maps"
	"net"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
)

const (
	maxRedirects = 10
	// MaxBody is the largest body a request takes.
	MaxBody = 32 << 20
	// DefaultSpacing is the time between the starts of two requests to a host.
	DefaultSpacing = 250 * time.Millisecond
	// MaxTime is how long a request may take whose caller names no time, with its
	// redirects and the wait for its turn.
	MaxTime = time.Minute
)

// A Request asks for one page.
type Request struct {
	URL       *url.URL
	Method    string      // GET when empty, or POST
	Body      string      // sent with POST, to the URL's scheme and host only
	Header    http.Header // the user's own, sent there only too
	Languages []string    // for Accept-Language, the preferred first
	Insecure  bool        // take the certificate as it is
	Session   Session     // nil for none

	// Silent is called when a host was asked and has not begun to answer after Silence, for
	// each that a redirect leads to. nil when nobody wants to know.
	Silent  func()
	Silence time.Duration

	// Answers is called when a host begins to answer, for each that a redirect leads to. nil
	// when nobody wants to know.
	Answers func()

	// Arrives is told each part of the answer's body as it comes. nil when nobody wants to
	// know.
	Arrives func(r *Response, part []byte)
}

// A Session is a login that is sent to some hosts, and that these renew.
type Session interface {
	// For reports whether it is for an address.
	For(u *url.URL) bool
	// Cookie is the header a request to such an address carries, empty for none.
	Cookie(u *url.URL) string
	// Answered is told what such an address answered.
	Answered(u *url.URL, h http.Header)
}

// A Response is what a request returned.
type Response struct {
	URL    string // the final address, after redirects
	Status int
	Type   string // the Content-Type header
	Header http.Header
	Body   []byte
	At     time.Time // when the answer came
}

// Options are what a Client works with.
type Options struct {
	Version string
	Guard   *address.Guard
	Proxy   *url.URL      // the way out, nil for none
	Proxies Proxies       // others, which requests name (By)
	Lists   Lists         // of hosts that a page can be kept from (Out)
	Spacing time.Duration // DefaultSpacing when 0
	Clock   clock.Clock   // the system's when nil
}

// A Client makes requests. It is safe for concurrent use.
type Client struct {
	agent    string
	product  string
	guard    *address.Guard
	proxy    *url.URL
	many     *url.URL // the proxy's address when it leads out in many places, else nil
	way      string   // what the proxy is called
	proxies  Proxies
	ways     map[string]*Client // by the names of their proxies
	lists    Lists
	clock    clock.Clock
	turns    *turns
	most     time.Duration // for a request whose caller names no time
	strict   *http.Transport
	insecure *http.Transport
	line     line
	order    Order // of the ways out
}

// New returns a Client.
func New(o Options) *Client {
	if o.Clock == nil {
		o.Clock = clock.System{}
	}
	if o.Guard == nil {
		o.Guard = &address.Guard{}
	}
	if o.Spacing == 0 {
		o.Spacing = DefaultSpacing
	}
	c := &Client{
		product: "webb/" + o.Version,
		agent:   "Mozilla/5.0 (compatible; webb/" + o.Version + "; +https://github.com/gotry-io/webb)",
		guard:   o.Guard,
		way:     "the proxy",
		proxies: o.Proxies,
		ways:    map[string]*Client{},
		lists:   o.Lists,
		clock:   o.Clock,
		turns:   newTurns(o.Clock, o.Spacing),
		most:    MaxTime,
	}
	c.leaves(o.Proxy)
	for name, proxy := range o.Proxies {
		by := &Client{product: c.product, agent: c.agent, guard: c.guard, way: "the proxy " + name, proxies: c.proxies, ways: c.ways, lists: c.lists, clock: c.clock, turns: newTurns(o.Clock, o.Spacing), most: c.most}
		by.leaves(proxy)
		c.ways[name] = by
	}
	return c
}

// leaves has the client's requests go out by a proxy, nil for none.
func (c *Client) leaves(proxy *url.URL) {
	c.proxy, c.many = proxy, many(proxy)
	if c.many != nil {
		c.proxy = inOne(c.many, "")
	}
	c.strict, c.insecure = c.transport(false), c.transport(true)
}

// Own returns a client that also asks the host of an address that the user of this machine
// named, wherever that host is. It takes turns with c. One in a private network is asked
// without the user's proxy, which is a way out of it.
func (c *Client) Own(u *url.URL) *Client {
	own := &Client{product: c.product, agent: c.agent, proxy: c.proxy, way: c.way, clock: c.clock, turns: c.turns, most: c.most}
	own.guard = &address.Guard{Private: c.guard.Private, Hosts: append([]string{u.Hostname()}, c.guard.Hosts...), Lookup: c.guard.Lookup}
	if (&address.Guard{}).Check(u) != nil {
		own.proxy = nil
	}
	own.strict, own.insecure = own.transport(false), own.transport(true)
	return own
}

// Product is webb's name and version, as a User-Agent holds it.
func (c *Client) Product() string { return c.product }

func (c *Client) transport(insecure bool) *http.Transport {
	t := &http.Transport{
		DialContext:           c.guard.Dial,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   4,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   15 * time.Second,
		ExpectContinueTimeout: time.Second,
		TLSClientConfig:       &tls.Config{InsecureSkipVerify: insecure},
	}
	switch {
	case c.proxy == nil:
	case strings.HasPrefix(c.proxy.Scheme, "socks5"):
		t.DialContext = c.connect
	default:
		// The proxy is the user's own, wherever it is; where it leads is checked first.
		t.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
			conn, err := direct.DialContext(ctx, network, addr)
			if err != nil {
				return nil, c.notBy(ctx, addr, err)
			}
			return conn, nil
		}
		t.Proxy = func(r *http.Request) (*url.URL, error) {
			return c.proxy, c.guard.Resolves(r.Context(), r.URL.Hostname())
		}
		t.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, asked *http.Request, resp *http.Response) error {
			return c.connected(asked.URL.Opaque, resp.StatusCode)
		}
	}
	return t
}

// Allowed refuses, before anything is sent, an address the client may not ask.
func (c *Client) Allowed(u *url.URL) error { return c.guard.Check(u) }

// Clock is the clock the client waits by.
func (c *Client) Clock() clock.Clock { return c.clock }

// Close ends the connections no request uses.
func (c *Client) Close() {
	for _, by := range c.ways {
		by.strict.CloseIdleConnections()
		by.insecure.CloseIdleConnections()
	}
	c.strict.CloseIdleConnections()
	c.insecure.CloseIdleConnections()
}

// Get reads a page. A page that refuses, does not exist or is not what was asked for
// comes back with its failure (Check), so that a caller can look at what was served.
func (c *Client) Get(ctx context.Context, r Request) (*Response, error) {
	ctx, cancel := c.bounded(ctx)
	defer cancel()
	if waitedIn(ctx) == nil {
		ctx = NewWaited(c.clock).In(ctx) // one redirect after the other is one page
	}
	jar, err := cookiejar.New(&cookiejar.Options{PublicSuffixList: publicsuffix.List})
	if err != nil {
		return nil, err
	}
	to := *r.URL
	to.Fragment = ""
	at := &to
	for range maxRedirects + 1 {
		resp, err := c.once(ctx, at, r, jar)
		if err != nil {
			return nil, err
		}
		next, err := redirect(at, resp)
		if err != nil {
			return nil, err
		}
		if next == nil {
			return resp, c.Check(resp)
		}
		if r, err = r.on(at, next, resp.Status); err != nil {
			return nil, err
		}
		at = next
	}
	return nil, failure.New(failure.HTTPError, "%s redirects more than %d times", r.URL.Hostname(), maxRedirects)
}

// redirect is where a response sends the request, nil when it does not.
func redirect(from *url.URL, r *Response) (*url.URL, error) {
	switch r.Status {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
	default:
		return nil, nil
	}
	location := r.Header.Get("Location")
	if location == "" {
		return nil, nil
	}
	to, err := from.Parse(location)
	if err != nil {
		return nil, failure.New(failure.HTTPError, "%s redirects to %q, which is not an address", from.Hostname(), failure.Said(location)).WithStatus(r.Status)
	}
	to, err = address.Parse(to.String())
	if err != nil {
		return nil, failure.New(failure.HTTPError, "%s redirects to an address webb does not read: %w", from.Hostname(), err).WithStatus(r.Status)
	}
	to.Fragment = ""
	return to, nil
}

// on is the request that a redirect leads to: the same, or GET for the answer to a POST that
// stands under an address of its own (docs/design/reading.md, Forms and search APIs).
func (r Request) on(from, to *url.URL, status int) (Request, error) {
	switch {
	case r.Method != http.MethodPost:
	case !moved(from, to, status):
		r.Method, r.Body, r.Header = "", "", r.Header.Clone()
		r.Header.Del("Content-Type")
	case !r.own(to):
		return r, failure.New(failure.HTTPError, "%s has moved the page, and what is sent with POST goes to no other scheme or host than it was meant for; the new address is %s", from.Hostname(), failure.Said(to.String())).WithStatus(status)
	}
	return r, nil
}

// moved reports whether a redirect of a POST is to where the page itself is, and not to
// where its answer is. Browsers take a 301 for the latter, and show the form again.
func moved(from, to *url.URL, status int) bool {
	switch status {
	case http.StatusMovedPermanently, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	case http.StatusFound: // as from http to https
		return (to.Scheme != from.Scheme || to.Host != from.Host) && to.RequestURI() == from.RequestURI()
	}
	return false
}

// own reports whether an address is of the scheme and host that the user named, which alone
// are sent the headers and the body.
func (r Request) own(u *url.URL) bool { return u.Host == r.URL.Host && u.Scheme == r.URL.Scheme }

// once sends one request, and once more when the connection fails before an answer. A POST
// may have been acted on by then.
func (c *Client) once(ctx context.Context, u *url.URL, r Request, jar *cookiejar.Jar) (*Response, error) {
	if err := c.guard.Check(u); err != nil {
		return nil, err
	}
	resp, err := c.send(ctx, u, r, jar)
	if r.Method != http.MethodPost && failure.Is(err, failure.Network) && failure.Of(err).Status == 0 && ctx.Err() == nil {
		resp, err = c.send(ctx, u, r, jar)
	}
	if err == nil {
		c.line.answers(u, c.clock.Now())
	}
	return resp, err
}

func (c *Client) send(ctx context.Context, u *url.URL, r Request, jar *cookiejar.Jar) (*Response, error) {
	if err := c.Wait(ctx, u.Hostname()); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, cmp.Or(r.Method, http.MethodGet), u.String(), strings.NewReader(r.Body))
	if err != nil {
		return nil, failure.New(failure.InvalidRequest, "%q is not an address", u)
	}
	req.Header.Set("User-Agent", c.agent)
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("Accept-Language", AcceptLanguage(r.Languages))
	if r.own(u) {
		maps.Copy(req.Header, r.Header)
	}
	known := r.Session != nil && r.Session.For(u)
	if known {
		if cookie := r.Session.Cookie(u); cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
	} else {
		for _, cookie := range jar.Cookies(u) {
			req.AddCookie(cookie)
		}
	}
	transport := c.strict
	if r.Insecure {
		transport = c.insecure
	}
	begins := func() {}
	if r.Silent != nil {
		begins = c.clock.Later(r.Silence, r.Silent)
	}
	resp, err := transport.RoundTrip(req)
	begins()
	if err != nil {
		return nil, Broken(ctx, u.Hostname(), err)
	}
	defer resp.Body.Close()
	if c.proxy != nil && resp.StatusCode == http.StatusProxyAuthRequired {
		return nil, c.connected(u.Host, resp.StatusCode)
	}
	if r.Answers != nil {
		r.Answers()
	}
	if known {
		r.Session.Answered(u, resp.Header)
	} else {
		jar.SetCookies(u, resp.Cookies())
	}
	out := &Response{URL: u.String(), Status: resp.StatusCode, Type: resp.Header.Get("Content-Type"), Header: resp.Header, At: c.clock.Now()}
	body := io.LimitReader(resp.Body, MaxBody+1)
	if r.Arrives != nil {
		body = io.TeeReader(body, arrival{r, out})
	}
	out.Body, err = io.ReadAll(body)
	if err != nil {
		return nil, cutShort(ctx, u.Hostname(), out.Status, err)
	}
	if len(out.Body) > MaxBody {
		return nil, failure.New(failure.TooLarge, "%s sent more than %d MB", u.Hostname(), MaxBody>>20).WithStatus(out.Status)
	}
	return out, nil
}

// An arrival passes on the body of an answer while it is read.
type arrival struct {
	of     Request
	answer *Response
}

func (a arrival) Write(part []byte) (int, error) {
	a.of.Arrives(a.answer, part)
	return len(part), nil
}

// Wait waits for a turn to ask a host. A wait that would outlast the request is a failure
// at once.
func (c *Client) Wait(ctx context.Context, host string) error {
	ctx, cancel := c.bounded(ctx)
	defer cancel()
	return c.turns.wait(ctx, host)
}

// bounded is ctx, or one that ends when that has no end of its own: whoever has something
// sent need not think of hosts that never come to one.
func (c *Client) bounded(ctx context.Context) (context.Context, context.CancelFunc) {
	if _, ends := ctx.Deadline(); ends {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, c.most)
}

func tlsDialer(d *net.Dialer, name string) func(context.Context, string, string) (net.Conn, error) {
	return (&tls.Dialer{NetDialer: d, Config: &tls.Config{ServerName: name}}).DialContext
}

// AcceptLanguage is the header for the languages, each after the first liked a little less.
func AcceptLanguage(languages []string) string {
	if len(languages) == 0 {
		return "en;q=0.9,*;q=0.8"
	}
	var parts []string
	for i, l := range languages {
		if q := 10 - i; i == 0 {
			parts = append(parts, l)
		} else if q > 0 {
			parts = append(parts, l+";q=0."+strconv.Itoa(q))
		}
	}
	return strings.Join(parts, ",")
}

// Broken is why a connection to a host brought no answer, in words that name the host and
// no address of this machine's own.
func Broken(ctx context.Context, host string, err error) error {
	if f := failure.Of(err); f != nil {
		return f
	}
	if f := ended(ctx, host); f != nil {
		return f
	}
	if dns, ok := errors.AsType[*net.DNSError](err); ok {
		if dns.IsNotFound {
			return failure.New(failure.Network, "no host is named %s", host)
		}
		return failure.New(failure.Network, "looking up %s failed: %s", host, dns.Err)
	}
	if _, ok := errors.AsType[tls.RecordHeaderError](err); ok {
		return failure.New(failure.Network, "%s answers without TLS, which an address with http:// asks for", host)
	}
	if cert, ok := errors.AsType[*tls.CertificateVerificationError](err); ok {
		if known, err := x509.SystemCertPool(); err == nil && known.Equal(x509.NewCertPool()) {
			return failure.New(failure.Network, "no certificate can be checked, since this machine has no list of who signs them; on most systems it is in the package ca-certificates")
		}
		return failure.New(failure.Network, "%s has a certificate that cannot be trusted: %w", host, cert.Err)
	}
	if timeout, ok := errors.AsType[net.Error](err); ok && timeout.Timeout() {
		return failure.New(failure.Network, "%s does not answer", host)
	}
	if op, ok := errors.AsType[*net.OpError](err); ok {
		return failure.New(failure.Network, "connecting to %s failed: %w", host, op.Err)
	}
	return failure.New(failure.Network, "%s gave no answer: %w", host, err)
}

// cutShort is why a body did not come whole.
func cutShort(ctx context.Context, host string, status int, err error) error {
	if f := ended(ctx, host); f != nil {
		return f
	}
	// Its status tells once that an answer came, which is not asked for again.
	return failure.New(failure.Network, "%s ended the page early: %w", host, err).WithStatus(status)
}

func ended(ctx context.Context, host string) error {
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return failure.New(failure.Timeout, "%s took longer than allowed", host)
	case ctx.Err() != nil:
		return ctx.Err()
	}
	return nil
}
