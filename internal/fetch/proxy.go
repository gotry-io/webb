package fetch

import (
	"bufio"
	"context"
	"encoding/base64"
	"errors"
	"maps"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/proxy"

	"github.com/gotry-io/webb/internal/failure"
)

// The proxies that requests go out through (docs/design/reading.md, Proxies).

// Proxies are those that the environment holds, by name. One that is nil is no proxy.
type Proxies map[string]*url.URL

const (
	byName  = "WEBB_PROXY_" // begins the names of the variables that hold them
	noProxy = "direct"      // stands in one in the place of an address
)

var (
	variableName = regexp.MustCompile(`^[A-Z0-9_]+$`)
	proxyName    = regexp.MustCompile(`^[a-z0-9_]{1,100}$`)
)

// ProxiesFrom reads the proxies of an environment, given as os.Environ gives it:
// WEBB_PROXY_BERLIN holds the address of the one named berlin, or that it is none.
func ProxiesFrom(environ []string) (Proxies, error) {
	all := Proxies{}
	for _, entry := range environ {
		variable, text, _ := strings.Cut(entry, "=")
		name, ok := strings.CutPrefix(variable, byName)
		if !ok {
			continue
		}
		if !variableName.MatchString(name) {
			return nil, failure.New(failure.InvalidRequest, "%s: a proxy's name has capital letters, digits and _ there, as in %sBERLIN", variable, byName)
		}
		if text == noProxy {
			all[strings.ToLower(name)] = nil
			continue
		}
		at, err := ParseProxy(text)
		if err != nil {
			return nil, failure.New(failure.InvalidRequest, "%s: %w, and %s is for no proxy", variable, err, noProxy)
		}
		all[strings.ToLower(name)] = at
	}
	return all, nil
}

// ParseProxy reads the address of a proxy. Its mistake shows nothing of it.
func ParseProxy(text string) (*url.URL, error) {
	u, err := url.Parse(text)
	if err != nil || u.Host == "" || !slices.Contains([]string{"http", "https", "socks5", "socks5h"}, u.Scheme) {
		return nil, errors.New("a proxy is given by its http, https or socks5 address")
	}
	return u, nil
}

// IsProxyName reports whether a text can be a proxy's name, and is no address.
func IsProxyName(text string) bool { return proxyName.MatchString(text) }

// Named is the proxy of a name, nil where that is for none.
func (p Proxies) Named(name string) (*url.URL, error) {
	if at, ok := p[name]; ok {
		return at, nil
	}
	known := "none"
	if len(p) > 0 {
		known = strings.Join(slices.Sorted(maps.Keys(p)), ", ")
	}
	// What was given may be an address, which can be a secret.
	return nil, failure.New(failure.InvalidRequest, "proxy: there is none of this name, which would stand as %s<NAME> in the environment; it has %s", byName, known)
}

// By is the client whose requests go out through the proxy of a name, c itself when that is
// empty. It takes turns with c: a host is asked no faster by two ways than by one.
func (c *Client) By(proxy string) (*Client, error) {
	if proxy == "" {
		return c, nil
	}
	if _, err := c.proxies.Named(proxy); err != nil {
		return nil, err
	}
	return c.ways[proxy], nil
}

// direct dials what is the user's own, wherever it is.
var direct = &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}

// throughProxy opens a connection to addr that the client's proxy makes: an http or https
// proxy by CONNECT, or a SOCKS5 one.
func (c *Client) throughProxy(ctx context.Context, addr string) (net.Conn, error) {
	via := c.proxy
	if strings.HasPrefix(via.Scheme, "socks5") {
		dialer, err := proxy.FromURL(via, direct)
		if err != nil {
			return nil, c.notBy(ctx, addr, err)
		}
		conn, err := dialer.(proxy.ContextDialer).DialContext(ctx, "tcp", addr)
		if err != nil {
			return nil, c.notBy(ctx, addr, err)
		}
		return conn, nil
	}
	to := via.Host
	if via.Port() == "" {
		to = net.JoinHostPort(via.Hostname(), map[string]string{"http": "80", "https": "443"}[via.Scheme])
	}
	dial := direct.DialContext
	if via.Scheme == "https" {
		dial = tlsDialer(direct, via.Hostname())
	}
	conn, err := dial(ctx, "tcp", to)
	if err != nil {
		return nil, c.notBy(ctx, addr, err)
	}
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	req := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: addr}, Host: addr, Header: http.Header{}}
	if via.User != nil {
		password, _ := via.User.Password()
		req.Header.Set("Proxy-Authorization", "Basic "+base64.StdEncoding.EncodeToString([]byte(via.User.Username()+":"+password)))
	}
	reader := bufio.NewReader(conn)
	var resp *http.Response
	if err = req.Write(conn); err == nil {
		resp, err = http.ReadResponse(reader, req)
	}
	if err != nil {
		conn.Close()
		return nil, c.notBy(ctx, addr, err)
	}
	if err := c.connected(addr, resp.StatusCode); err != nil {
		conn.Close()
		return nil, err
	}
	if reader.Buffered() > 0 {
		return begun{conn, reader}, nil
	}
	return conn, nil
}

// connected is what a proxy's answer to a CONNECT says, nil when it connected.
func (c *Client) connected(addr string, status int) error {
	switch status {
	case http.StatusOK:
		return nil
	case http.StatusProxyAuthRequired:
		return failure.New(failure.Network, "%s wants another login: status 407", c.way)
	}
	host, _, _ := net.SplitHostPort(addr)
	return failure.New(failure.Network, "%s does not connect to %s: status %d", c.way, host, status)
}

// notBy is why a proxy made no connection, in words that hold nothing of its address.
func (c *Client) notBy(ctx context.Context, addr string, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	dialed := false
	for op, ok := errors.AsType[*net.OpError](err); ok; op, ok = errors.AsType[*net.OpError](err) {
		dialed, err = dialed || op.Op == "dial", op.Err
	}
	if _, ok := errors.AsType[*net.DNSError](err); ok {
		return failure.New(failure.Network, "%s cannot be found", c.way)
	}
	if timeout, ok := errors.AsType[net.Error](err); ok && timeout.Timeout() || dialed {
		return failure.New(failure.Network, "%s does not answer", c.way)
	}
	host, _, _ := net.SplitHostPort(addr)
	return failure.New(failure.Network, "%s does not connect to %s: %w", c.way, host, err)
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
