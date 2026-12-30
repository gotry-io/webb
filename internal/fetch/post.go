package fetch

import (
	"bytes"
	"cmp"
	"context"
	"io"
	"maps"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

// maxAnswer is how much is read of an answer to what was sent.
const maxAnswer = 64 << 10

// A Post is something to send to a host, rather than a page to read from it: a message, or
// a request to an API.
type Post struct {
	Method  string // POST when empty
	URL     *url.URL
	Header  http.Header
	Body    []byte
	Timeout time.Duration // for the answer, from when the request is sent; 0 for ctx's own, or a minute
	Most    int64         // how much of the answer is read, 64 KB when 0
}

// Post sends something, once, and gives the answer with whatever status and as much as is
// needed of its body. What the status means is the caller's to say. A host that asks to be
// left alone is a failure, beside the answer, and so is an answer that breaks off, of which
// the status and the beginning are there. A redirect is an answer too: what was meant for one
// host does not go to another. A failure names the host and nothing else of the address, which
// can hold a secret.
func (c *Client) Post(ctx context.Context, p Post) (*Response, error) {
	to := *p.URL
	to.Fragment, to.RawFragment = "", ""
	host := to.Hostname()
	if err := c.guard.Check(&to); err != nil {
		return nil, err
	}
	if err := c.Wait(ctx, host); err != nil {
		return nil, err
	}
	if p.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.Timeout)
		defer cancel()
	}
	ctx, cancel := c.bounded(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, cmp.Or(p.Method, http.MethodPost), to.String(), bytes.NewReader(p.Body))
	if err != nil {
		return nil, failure.New(failure.InvalidRequest, "the address at %s is not one a request can be sent to", host)
	}
	maps.Copy(req.Header, p.Header)
	req.Header.Set("User-Agent", c.agent)
	resp, err := c.strict.RoundTrip(req)
	if err != nil {
		return nil, Broken(ctx, host, err)
	}
	defer resp.Body.Close()
	out := &Response{URL: to.String(), Status: resp.StatusCode, Type: resp.Header.Get("Content-Type"), Header: resp.Header, At: c.clock.Now()}
	out.Body, err = io.ReadAll(io.LimitReader(resp.Body, cmp.Or(p.Most, maxAnswer)))
	if hold := c.turns.hold(host, out); hold != nil {
		return out, hold
	}
	if err != nil {
		return out, cutShort(ctx, host, out.Status, err)
	}
	return out, nil
}

// Dial opens a connection to a host for a protocol other than HTTP, at addr, its name and
// port, under the rules of every request: where it may lead, the host's turn, and the
// user's proxy.
func (c *Client) Dial(ctx context.Context, addr string) (net.Conn, error) {
	ctx, cancel := c.bounded(ctx)
	defer cancel()
	to := &url.URL{Host: addr}
	if err := c.guard.Check(to); err != nil {
		return nil, err
	}
	if err := c.Wait(ctx, to.Hostname()); err != nil {
		return nil, err
	}
	conn, err := c.connect(ctx, "tcp", addr)
	if err != nil {
		return nil, Broken(ctx, to.Hostname(), err)
	}
	return conn, nil
}

// connect opens a connection to addr, itself or through the user's proxy, wherever a
// request may go.
func (c *Client) connect(ctx context.Context, network, addr string) (net.Conn, error) {
	if c.proxy == nil {
		return c.guard.Dial(ctx, network, addr)
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if err := c.guard.Resolves(ctx, host); err != nil {
		return nil, err
	}
	return c.throughProxy(ctx, addr)
}
