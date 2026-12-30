// Package address decides which addresses may be reached (docs/adr/0006). The decision
// is made on the address a connection is opened to, so neither a name, a redirect nor a
// page in the browser leads past it.
package address

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"

	"github.com/gotry-io/webb/internal/failure"
)

// never are the blocks no request goes to, wherever webb runs: link-local ones, where
// clouds serve a machine's credentials, multicast and reserved ones.
var never = prefixes("169.254.0.0/16", "192.0.0.0/24", "224.0.0.0/4", "240.0.0.0/4",
	"::/128", "fe80::/10", "ff00::/8")

// metadata are the addresses outside the link-local blocks at which clouds serve a machine
// its credentials or its setup. That of Azure is a public one, where only its machines find
// anything.
var metadata = addresses(
	"168.63.129.16",   // Azure's WireServer
	"100.100.100.200", // Alibaba Cloud
	"fd00:100::100:200",
	"fd00:ec2::254",      // AWS
	"fd00:ec2::23",       // EKS Pod Identity
	"fd20:ce::254",       // Google Cloud
	"fd00:c1::a9fe:a9fe", // Oracle Cloud
	"fd00:a9fe:a9fe::1",  // Akamai
	"fd00:42::42",        // Scaleway
)

// private are the blocks of private networks and of the machine itself. 0.0.0.0 leads to it
// as well, and in others of that block OrbStack has a container find it.
var private = prefixes("0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "198.18.0.0/15",
	"::1/128", "64:ff9b:1::/48", "fc00::/7", "fec0::/10")

// madeUp is the block from which a tunnel on this machine, as VPN clients run one, gives
// every name an address of its own.
var madeUp = netip.MustParsePrefix("198.18.0.0/15")

// carriers are the IPv6 blocks whose addresses stand for an IPv4 one, and where in them
// it is: NAT64, that of a private network too, 6to4 and IPv4-compatible.
var carriers = map[netip.Prefix]int{
	netip.MustParsePrefix("64:ff9b::/96"):   12,
	netip.MustParsePrefix("64:ff9b:1::/48"): 12,
	netip.MustParsePrefix("2002::/16"):      2,
	netip.MustParsePrefix("::/96"):          12,
}

// privateNames end the names only a private network resolves.
var privateNames = []string{".localhost", ".local", ".internal", ".home.arpa"}

// isPrivateName reports whether only a private network resolves a host's name.
func isPrivateName(host string) bool {
	return !strings.Contains(host, ".") || slices.ContainsFunc(privateNames, func(s string) bool { return strings.HasSuffix(host, s) })
}

func prefixes(texts ...string) []netip.Prefix {
	out := make([]netip.Prefix, len(texts))
	for i, t := range texts {
		out[i] = netip.MustParsePrefix(t)
	}
	return out
}

func addresses(texts ...string) []netip.Addr {
	out := make([]netip.Addr, len(texts))
	for i, t := range texts {
		out[i] = netip.MustParseAddr(t)
	}
	return out
}

// Site is what the hosts of one owner have in common: the domain that is registered, by the
// public suffix list, or a host that has none, as an address has.
func Site(host string) string {
	if _, err := netip.ParseAddr(host); err == nil {
		return host
	}
	if domain, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return domain
	}
	return host
}

// Public reports whether an address names a host of the public internet, as far as it says
// so itself: a name may still lead into a private network.
func Public(u *url.URL) bool { return (&Guard{}).Check(u) == nil }

// Overheard reports whether others can read what is sent to an address, so that no secret
// goes there: it leads through the internet, and is not https.
func Overheard(u *url.URL) bool { return u.Scheme != "https" && Public(u) }

// A Guard decides which addresses may be reached. The zero Guard allows the public
// internet only.
type Guard struct {
	Private bool     // private networks and this machine too
	Hosts   []string // hosts that may be reached wherever they are, except where nothing may
	// Lookup resolves a name; nil uses the system's resolver.
	Lookup func(ctx context.Context, host string) ([]netip.Addr, error)

	command bool     // it is that of a person's own command, by For
	inside  []string // names that led into a private network, and may lead nowhere else
}

// For is the Guard of a person's own command that is given these addresses. The person can
// reach this machine and its networks anyway, so when one of the addresses is there, so may
// all that is read be. An address on the internet is somebody else's page, and leads to none
// there. Made-up addresses may be reached, since a tunnel gives them to every name.
func For(ctx context.Context, named []*url.URL) *Guard {
	return (&Guard{command: true}).open(ctx, named)
}

// open lets a command's Guard reach private networks when one of the addresses is there.
func (g *Guard) open(ctx context.Context, named []*url.URL) *Guard {
	var mu sync.Mutex
	var lookups sync.WaitGroup
	turns := make(chan struct{}, 20)
	asked := map[string]bool{}
	for _, u := range named {
		host := u.Hostname()
		if asked[host] {
			continue
		}
		asked[host] = true
		if a, err := netip.ParseAddr(host); err == nil {
			g.Private = g.Private || isInside(a)
			continue
		}
		if !Public(u) {
			g.Private = true
			continue
		}
		turns <- struct{}{}
		lookups.Go(func() {
			defer func() { <-turns }()
			limited, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			found, err := g.lookup(limited, host)
			if err == nil && len(found) > 0 && !slices.ContainsFunc(found, func(a netip.Addr) bool { return !isInside(a) }) {
				mu.Lock()
				defer mu.Unlock()
				g.inside = append(g.inside, host)
			}
		})
	}
	lookups.Wait()
	g.Private = g.Private || len(g.inside) > 0
	return g
}

// isInside reports whether an address is this machine's or a private network's, and is one
// that webb may reach. A made-up one does not say.
func isInside(a netip.Addr) bool {
	return !madeUp.Contains(a.Unmap()) && !(&Guard{}).reaches("", a) && (&Guard{Private: true}).reaches("", a)
}

// schemed is an address that names its scheme.
var schemed = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*://`)

// Parse reads an address as a person or a program writes it. Without a scheme it is taken
// for one as browsers take it: https, and http where hardly anybody has a certificate. It
// comes back in the one form that requests name it by.
func Parse(raw string) (*url.URL, error) {
	text := strings.TrimSpace(raw)
	bare := !schemed.MatchString(text)
	if bare {
		text = "https://" + text
	}
	u, err := url.Parse(text)
	if err != nil || u.Hostname() == "" {
		return nil, failure.New(failure.InvalidRequest, "%q is not an address", failure.Said(raw))
	}
	if u.Scheme = strings.ToLower(u.Scheme); u.Scheme != "http" && u.Scheme != "https" {
		return nil, failure.New(failure.InvalidRequest, "%q is not an http or https address", failure.Said(u.Redacted()))
	}
	if u.User != nil {
		return nil, failure.New(failure.InvalidRequest, "the address of %s holds a user name; send an Authorization header instead", failure.Said(u.Hostname()))
	}
	host, err := ascii(u.Hostname())
	if err != nil {
		return nil, failure.New(failure.InvalidRequest, "%q is not a host's name", failure.Said(u.Hostname()))
	}
	if _, err := netip.ParseAddr(host); bare && (err == nil || isPrivateName(host)) {
		u.Scheme = "http"
	}
	setHost(u, host)
	u.RawQuery = query(u.RawQuery)
	return u, nil
}

// query is an address's query as browsers write it, each byte with its percent code that
// has no place in one (https://url.spec.whatwg.org/#special-query-percent-encode-set).
// net/url writes every other part of an address so, and a query as it came.
func query(raw string) string {
	var b strings.Builder
	for _, c := range []byte(raw) {
		if c <= ' ' || c >= 0x7f || strings.IndexByte("\"'<>", c) >= 0 {
			fmt.Fprintf(&b, "%%%02X", c)
		} else {
			b.WriteByte(c)
		}
	}
	return b.String()
}

// ascii is a host in lower case, without the root's dot, an international name encoded.
func ascii(host string) (string, error) {
	if strings.IndexFunc(host, func(r rune) bool { return r >= 0x80 }) >= 0 {
		encoded, err := idna.Lookup.ToASCII(host)
		if err != nil {
			return "", err
		}
		host = encoded
	}
	return strings.ToLower(strings.TrimSuffix(host, ".")), nil
}

// setHost names a URL's host, keeping its port unless it is the scheme's own.
func setHost(u *url.URL, host string) {
	port := u.Port()
	if (u.Scheme == "http" && port == "80") || (u.Scheme == "https" && port == "443") {
		port = ""
	}
	switch {
	case port != "":
		u.Host = net.JoinHostPort(host, port)
	case strings.Contains(host, ":"):
		u.Host = "[" + host + "]"
	default:
		u.Host = host
	}
}

// Check refuses, before anything is sent, an address that names no host that may be
// reached. A name that passes is checked again as it is connected to.
func (g *Guard) Check(u *url.URL) error {
	host := u.Hostname()
	if a, err := netip.ParseAddr(host); err == nil {
		if !g.reaches(host, a) {
			return g.refuse(host, "is not a public address", a)
		}
		return nil
	}
	if g.Private || g.named(host) {
		return nil
	}
	if isPrivateName(host) {
		return g.refuse(host, "is a private network's name")
	}
	// A resolver may take a name that ends in a number, such as 127.1 or 0x7f000001, for
	// an address.
	if last := host[strings.LastIndexByte(host, '.')+1:]; last == "" || (last[0] >= '0' && last[0] <= '9') {
		return g.refuse(host, "is not a public host's name")
	}
	return nil
}

// refuse says why a host is not reached, and what allows it. at is the address that is its
// or that it led to, when that is known.
func (g *Guard) refuse(host, why string, at ...netip.Addr) error {
	named := &Guard{Hosts: []string{host}}
	if slices.ContainsFunc(at, func(a netip.Addr) bool { return !named.reaches(host, a) }) {
		return failure.New(failure.AddressNotAllowed, "%s %s, and no webb reaches it", host, why)
	}
	if g.command {
		return failure.New(failure.AddressNotAllowed, "%s %s, and an address on the internet leads webb to none; give webb the one that is meant itself", host, why)
	}
	return failure.New(failure.AddressNotAllowed, "%s %s, and this webb reaches the public internet only, unless it is started with --allow-host %[1]s", host, why)
}

// named reports whether a host is one of those that may be reached wherever they are, which
// are written as their user wrote them.
func (g *Guard) named(host string) bool {
	return slices.ContainsFunc(g.Hosts, func(allowed string) bool {
		name, err := ascii(strings.Trim(allowed, "[]"))
		return err == nil && name == host
	})
}

// reaches reports whether an address may be reached for a host.
func (g *Guard) reaches(host string, a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	in := func(p netip.Prefix) bool { return p.Contains(a) }
	switch {
	case slices.ContainsFunc(never, in) || slices.Contains(metadata, a):
		return false
	case g.command && madeUp.Contains(a):
		return true
	case slices.Contains(g.inside, host) && !isInside(a):
		return false
	case slices.ContainsFunc(private, in) && !g.Private && !g.named(host):
		return false
	case a.IsLoopback():
		return true // ::1 is written as an IPv4-compatible one is
	}
	for p, at := range carriers {
		if p.Contains(a) {
			b := a.As16()
			return g.reaches(host, netip.AddrFrom4([4]byte(b[at:at+4])))
		}
	}
	return true
}

func (g *Guard) lookup(ctx context.Context, host string) ([]netip.Addr, error) {
	if g.Lookup != nil {
		return g.Lookup(ctx, host)
	}
	return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
}

// leads refuses an address that a host's name led to, unless it may be reached. A made-up
// one says nothing of where the name leads, so it is refused as a private one is.
func (g *Guard) leads(host string, a netip.Addr) error {
	switch {
	case g.reaches(host, a):
		return nil
	case slices.Contains(g.inside, host):
		return failure.New(failure.AddressNotAllowed, "%s led into a private network when webb began, and now leads elsewhere", host)
	case madeUp.Contains(a.Unmap()):
		return failure.New(failure.AddressNotAllowed, "names lead to made-up addresses on this machine, as with a tunnel such as Surge or Clash, so webb cannot tell whether %s is public; --allow-private has it read them all, if it may also reach this machine and its network", host)
	}
	if g.Private || g.command {
		return g.refuse(host, "leads to "+a.Unmap().String(), a) // whoever asks may know that network
	}
	return g.refuse(host, "leads to an address that is not public", a)
}

// Resolves refuses a host whose name leads to an address that may not be reached, as
// this machine resolves it: for a connection a proxy makes. A name that does not resolve
// here is left to the proxy.
func (g *Guard) Resolves(ctx context.Context, host string) error {
	if a, err := netip.ParseAddr(host); err == nil {
		if !g.reaches(host, a) {
			return g.refuse(host, "is not a public address", a)
		}
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	addrs, err := g.lookup(ctx, host)
	if err != nil {
		return nil
	}
	for _, a := range addrs {
		if err := g.leads(host, a); err != nil {
			return err
		}
	}
	return nil
}

// Dial opens a connection to addr, only to an address that may be reached.
func (g *Guard) Dial(ctx context.Context, network, addr string) (net.Conn, error) {
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return nil, err
	}
	d := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	d.Control = func(_, to string, _ syscall.RawConn) error {
		at, err := netip.ParseAddrPort(to)
		if err != nil {
			return err
		}
		return g.leads(host, at.Addr())
	}
	conn, err := d.DialContext(ctx, network, addr)
	if f, ok := errors.AsType[*failure.Error](err); ok {
		return nil, f
	}
	return conn, err
}
