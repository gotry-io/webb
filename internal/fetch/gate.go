package fetch

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
)

// A Gate is a browser page's only way out: a proxy of webb's own, up for one page and
// answering its browser alone, that connects only where a request may go. Whatever the
// page runs, a worker or a WebSocket among it, has no other way to the network, and an
// address is checked as it is connected to.
type Gate struct {
	Address string // what the browser is given as its proxy

	client  *Client
	browser netip.Addr
	bars    func(host *url.URL) error
	plain   *httputil.ReverseProxy
	server  *http.Server
	ctx     context.Context
	cancel  context.CancelFunc

	mu      sync.Mutex
	refused map[string]error // the hosts it refused, and why
	barred  []string         // those among them that the page was not to ask, with their schemes
	bare    []stranger       // by the number in their made-up name
	denied  []string         // hosts asked without cookies that then answered 401 or 403
}

// A stranger is a host that is asked without cookies.
type stranger struct {
	scheme, host string
	matters      bool // whether it answers
}

// bareName ends the names under which the gate asks hosts without cookies. No site has it.
const bareName = ".webb.invalid"

// asBare marks a request that came under such a name, and whether its answer matters.
type asBare struct{}

// Gate opens a gate at an address of this machine that the browser, at its own, can
// reach. It is open until it is closed or ctx ends. bars says which hosts the page is not
// to ask, beside those that no request may go to, and why; it is nil when there are none.
func (c *Client) Gate(ctx context.Context, here, browser netip.Addr, bars func(host *url.URL) error) (*Gate, error) {
	l, err := net.Listen("tcp", netip.AddrPortFrom(here, 0).String())
	if err != nil {
		return nil, fmt.Errorf("opening the browser's way out: %w", err)
	}
	g := &Gate{Address: "http://" + l.Addr().String(), client: c, browser: browser.Unmap(), bars: bars, refused: map[string]error{}}
	g.ctx, g.cancel = context.WithCancel(ctx)
	g.plain = &httputil.ReverseProxy{
		Rewrite:   func(r *httputil.ProxyRequest) { r.Out.Host = r.In.Host },
		Transport: &http.Transport{DisableCompression: true, ForceAttemptHTTP2: true, IdleConnTimeout: 30 * time.Second, DialContext: c.connect},
		ModifyResponse: func(r *http.Response) error {
			if matters, bare := r.Request.Context().Value(asBare{}).(bool); bare {
				r.Header.Del("Set-Cookie")
				if matters && (r.StatusCode == http.StatusUnauthorized || r.StatusCode == http.StatusForbidden) {
					g.note(&g.denied, r.Request.URL)
				}
			}
			return nil
		},
		ErrorLog: log.New(io.Discard, "", 0), // the browser tells what comes to nothing
		// A host that cannot be reached answers nothing: an answer of the gate's own
		// would pass for the host's.
		ErrorHandler: func(_ http.ResponseWriter, r *http.Request, err error) {
			g.refuse(r.URL.Hostname(), err)
			panic(http.ErrAbortHandler)
		},
	}
	g.server = &http.Server{ReadHeaderTimeout: 30 * time.Second, Handler: g}
	go g.server.Serve(l)
	context.AfterFunc(g.ctx, func() {
		g.server.Close()
		g.plain.Transport.(*http.Transport).CloseIdleConnections()
	})
	return g, nil
}

// Close ends the gate and every connection through it.
func (g *Gate) Close() { g.cancel() }

// Refused is why the gate refused a host, nil when it did not. To the browser, a refusal
// and a host that cannot be reached are the same.
func (g *Gate) Refused(host string) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.refused[host]
}

func (g *Gate) refuse(host string, err error) {
	if f := failure.Of(err); f != nil && (f.Code == failure.AddressNotAllowed || f.Code == failure.Session) {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.refused[host] = f
	}
}

// Bare is the address at which the page is given what is at another one, asked for without
// the browser's cookies and leaving none with it. Chromium adds them after the last moment
// at which a request can be changed, unless it is for a host that it has none for. matters
// is whether the page lacks something when the host lets nobody in.
func (g *Gate) Bare(u *url.URL, matters bool) string {
	g.mu.Lock()
	defer g.mu.Unlock()
	to := stranger{u.Scheme, u.Host, matters}
	at := slices.Index(g.bare, to)
	if at < 0 {
		at = len(g.bare)
		g.bare = append(g.bare, to)
	}
	out := *u
	out.Scheme, out.Host = "http", strconv.Itoa(at)+bareName
	return out.String()
}

// real puts the host in a request that is asked for without cookies.
func (g *Gate) real(r *http.Request) (*http.Request, bool) {
	number, ok := strings.CutSuffix(r.URL.Host, bareName)
	at, err := strconv.Atoi(number)
	g.mu.Lock()
	defer g.mu.Unlock()
	if !ok || err != nil || at < 0 || at >= len(g.bare) {
		return r, false
	}
	to := g.bare[at]
	r = r.Clone(context.WithValue(r.Context(), asBare{}, to.matters))
	r.URL.Scheme, r.URL.Host, r.Host = to.scheme, to.host, to.host
	r.Header.Del("Cookie")
	return r, true
}

// Barred are the hosts the page asked and was not to, in the order it did.
func (g *Gate) Barred() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.barred)
}

// Denied are the hosts that let nobody in who comes without cookies, where it matters.
func (g *Gate) Denied() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.denied)
}

// note keeps a host's name once.
func (g *Gate) note(in *[]string, u *url.URL) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if name := u.Scheme + "://" + u.Host; !slices.Contains(*in, name) {
		*in = append(*in, name)
	}
}

// check refuses a host before a connection to it is opened, unless it may be asked by one
// of the schemes it can be meant with, the likeliest first.
func (g *Gate) check(meant ...*url.URL) error {
	err := g.client.guard.Check(meant[0])
	if err != nil || g.bars == nil {
		return err
	}
	for _, to := range meant {
		if err = g.bars(to); err == nil {
			return nil
		}
	}
	g.note(&g.barred, meant[0])
	return err
}

func (g *Gate) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	from, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil || from.Addr().Unmap() != g.browser {
		panic(http.ErrAbortHandler)
	}
	if r.Method == http.MethodConnect {
		g.tunnel(w, r.Host)
		return
	}
	r, bare := g.real(r)
	to, err := address.Parse(r.URL.String())
	switch {
	case err != nil:
	case bare:
		err = g.client.guard.Check(to)
	default:
		err = g.check(to)
	}
	if err != nil {
		g.refuse(r.URL.Hostname(), err)
		panic(http.ErrAbortHandler)
	}
	g.plain.ServeHTTP(w, r)
}

// tunnel connects the browser to addr: every https request and every WebSocket.
func (g *Gate) tunnel(w http.ResponseWriter, addr string) {
	host, port, err := net.SplitHostPort(addr)
	if err == nil {
		// The page's WebSockets come this way too, those by http as well.
		schemes := []string{"https", "http"}
		if port == "80" {
			slices.Reverse(schemes)
		}
		var meant [2]*url.URL
		for i, scheme := range schemes {
			if meant[i], err = address.Parse(scheme + "://" + addr); err != nil {
				break
			}
		}
		if err == nil {
			err = g.check(meant[:]...)
		}
	}
	var out net.Conn
	if err == nil {
		out, err = g.client.connect(g.ctx, "tcp", addr)
	}
	if err != nil {
		g.refuse(host, err)
		http.Error(w, "", http.StatusBadGateway)
		return
	}
	defer out.Close()
	in, buffered, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	defer in.Close()
	in.SetDeadline(time.Time{}) // the server's, for reading the request
	stop := context.AfterFunc(g.ctx, func() { in.Close(); out.Close() })
	defer stop()
	if _, err := io.WriteString(in, "HTTP/1.1 200 Connection established\r\n\r\n"); err != nil {
		return
	}
	go func() {
		io.Copy(out, buffered)
		closeWrite(out)
	}()
	io.Copy(in, out)
}

// closeWrite ends one direction of a connection, leaving the other open.
func closeWrite(c net.Conn) {
	if half, ok := c.(interface{ CloseWrite() error }); ok {
		half.CloseWrite()
		return
	}
	c.Close()
}

// throughProxy opens a connection to addr that a proxy makes: an http or https proxy by
// CONNECT, or a SOCKS5 one.
func throughProxy(ctx context.Context, via *url.URL, addr string) (net.Conn, error) {
	d := &net.Dialer{Timeout: 15 * time.Second}
	if via.Scheme == "socks5" || via.Scheme == "socks5h" {
		dialer, err := proxy.FromURL(via, d)
		if err != nil {
			return nil, err
		}
		return dialer.(proxy.ContextDialer).DialContext(ctx, "tcp", addr)
	}
	to := via.Host
	if via.Port() == "" {
		to = net.JoinHostPort(via.Hostname(), map[string]string{"http": "80", "https": "443"}[via.Scheme])
	}
	var dial func(context.Context, string, string) (net.Conn, error) = d.DialContext
	if via.Scheme == "https" {
		dial = tlsDialer(d, via.Hostname())
	}
	conn, err := dial(ctx, "tcp", to)
	if err != nil {
		return nil, fmt.Errorf("the proxy: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: addr}, Host: addr, Header: http.Header{}}
	if via.User != nil {
		password, _ := via.User.Password()
		req.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(via.User.Username()+":"+password)))
	}
	if err := req.Write(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("the proxy: %w", err)
	}
	reader := bufio.NewReader(conn)
	resp, err := http.ReadResponse(reader, req)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("the proxy: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		conn.Close()
		return nil, errors.New("the proxy does not connect to " + addr + ": " + resp.Status)
	}
	if reader.Buffered() > 0 {
		return begun{conn, reader}, nil
	}
	return conn, nil
}

// A begun connection is one whose host spoke first, as a mail server does, and was heard
// along with the proxy's answer.
type begun struct {
	net.Conn
	reader *bufio.Reader
}

func (c begun) Read(b []byte) (int, error) { return c.reader.Read(b) }

func (c begun) CloseWrite() error {
	closeWrite(c.Conn)
	return nil
}
