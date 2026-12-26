package fetch

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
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

	guard    *address.Guard
	upstream *url.URL // the user's proxy, nil for none
	browser  netip.Addr
	plain    *httputil.ReverseProxy
	server   *http.Server
	ctx      context.Context
	cancel   context.CancelFunc

	mu      sync.Mutex
	refused map[string]error // the hosts it refused, and why
}

// Gate opens a gate at an address of this machine that the browser, at its own, can
// reach. It is open until it is closed or ctx ends.
func (c *Client) Gate(ctx context.Context, here, browser netip.Addr) (*Gate, error) {
	l, err := net.Listen("tcp", netip.AddrPortFrom(here, 0).String())
	if err != nil {
		return nil, fmt.Errorf("opening the browser's way out: %w", err)
	}
	g := &Gate{Address: "http://" + l.Addr().String(), guard: c.guard, upstream: c.proxy, browser: browser.Unmap(), refused: map[string]error{}}
	g.ctx, g.cancel = context.WithCancel(ctx)
	g.plain = &httputil.ReverseProxy{
		Rewrite:   func(r *httputil.ProxyRequest) { r.Out.Host = r.In.Host },
		Transport: &http.Transport{DisableCompression: true, IdleConnTimeout: 30 * time.Second, DialContext: g.dial},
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
	if f := failure.Of(err); f != nil && f.Code == failure.AddressNotAllowed {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.refused[host] = f
	}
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
	to, err := address.Parse(r.URL.String())
	if err == nil {
		err = g.guard.Check(to)
	}
	if err != nil {
		g.refuse(r.URL.Hostname(), err)
		panic(http.ErrAbortHandler)
	}
	g.plain.ServeHTTP(w, r)
}

// dial connects to addr, itself or through the user's proxy.
func (g *Gate) dial(ctx context.Context, network, addr string) (net.Conn, error) {
	if g.upstream == nil {
		return g.guard.Dial(ctx, network, addr)
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	if err := g.guard.Resolves(ctx, host); err != nil {
		return nil, err
	}
	return throughProxy(ctx, g.upstream, addr)
}

// tunnel connects the browser to addr: every https request and every WebSocket.
func (g *Gate) tunnel(w http.ResponseWriter, addr string) {
	host, _, err := net.SplitHostPort(addr)
	if err == nil {
		err = g.guard.Check(&url.URL{Scheme: "https", Host: addr})
	}
	var out net.Conn
	if err == nil {
		out, err = g.dial(g.ctx, "tcp", addr)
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
	if resp.StatusCode != http.StatusOK || reader.Buffered() > 0 {
		conn.Close()
		return nil, errors.New("the proxy does not connect to " + addr + ": " + resp.Status)
	}
	return conn, nil
}
