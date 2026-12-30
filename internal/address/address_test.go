package address

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/failure"
)

func TestParse(t *testing.T) {
	for raw, want := range map[string]string{
		"example.com":                                     "https://example.com",
		"  http://Example.COM./a?b#c ":                    "http://example.com/a?b#c",
		"https://example.com:443/a":                       "https://example.com/a",
		"http://example.com:8080":                         "http://example.com:8080",
		"https://bücher.example/":                         "https://xn--bcher-kva.example/",
		"https://example.com/ü\u009b?a=ü\u009b\u202e\xff": "https://example.com/%C3%BC%C2%9B?a=%C3%BC%C2%9B%E2%80%AE%FF",
		"https://example.com/?a=b c%20&d='<\"e\">'+/?:@":  "https://example.com/?a=b%20c%20&d=%27%3C%22e%22%3E%27+/?:@",
		"http://[2606:2800:220:1::1]:80/":                 "http://[2606:2800:220:1::1]/",
		"http://[2606:2800:220:1::1]:8080/":               "http://[2606:2800:220:1::1]:8080/",
		"example.com/?to=http://example.org":              "https://example.com/?to=http://example.org",
		"localhost:3000/a":                                "http://localhost:3000/a",
		"127.0.0.1:80":                                    "http://127.0.0.1",
		"[::1]:3000":                                      "http://[::1]:3000",
		"nas":                                             "http://nas",
		"NAS.local.:8080":                                 "http://nas.local:8080",
		"https://localhost:3000":                          "https://localhost:3000",
	} {
		u, err := Parse(raw)
		if err != nil {
			t.Errorf("Parse(%q): %v", raw, err)
		} else if u.String() != want {
			t.Errorf("Parse(%q) = %q, want %q", raw, u, want)
		}
	}
	for _, raw := range []string{"", "https://", "ftp://example.com/", "file:///etc/passwd", "javascript://example.com", "https://user:pass@example.com/", "http://exa mple.com"} {
		if u, err := Parse(raw); !failure.Is(err, failure.InvalidRequest) {
			t.Errorf("Parse(%q) = %v, %v; want invalid_request", raw, u, err)
		}
	}
}

func check(g *Guard, raw string) error {
	u, err := Parse(raw)
	if err != nil {
		return err
	}
	return g.Check(u)
}

func TestCheck(t *testing.T) {
	public := &Guard{}
	open := &Guard{Private: true}
	named := &Guard{Hosts: []string{"hooks.internal", "192.168.1.5"}}
	for _, raw := range []string{"https://example.com", "http://93.184.215.14", "http://[2606:2800:220:1::1]"} {
		for _, g := range []*Guard{public, open, named} {
			if err := check(g, raw); err != nil {
				t.Errorf("%s with %+v: %v", raw, g, err)
			}
		}
	}
	privates := []string{"http://localhost:9000", "http://intranet", "http://nas.local", "http://hooks.internal", "http://127.0.0.1", "http://0.0.0.0", "http://0.250.250.254",
		"http://10.1.2.3", "http://192.168.1.5", "http://172.20.0.1", "http://100.64.0.1", "http://[::1]", "http://[fd00::1]",
		"http://[::ffff:10.0.0.1]", "http://[64:ff9b::a00:1]", "http://[64:ff9b:1::a00:1]", "http://[2002:a00:1::1]"}
	for _, raw := range privates {
		if err := check(public, raw); !failure.Is(err, failure.AddressNotAllowed) || !strings.Contains(err.Error(), "unless it is started with --allow-host ") {
			t.Errorf("%s on a server: %v, want address_not_allowed and what would allow it", raw, err)
		}
		if err := check(open, raw); err != nil {
			t.Errorf("%s with private addresses allowed: %v", raw, err)
		}
	}
	if err := check(named, "http://hooks.internal"); err != nil {
		t.Errorf("a named host: %v", err)
	}
	if err := check(named, "http://192.168.1.5"); err != nil {
		t.Errorf("a named address: %v", err)
	}
	if err := check(public, "http://127.1"); err == nil {
		t.Error("127.1, which a resolver takes for loopback, is allowed")
	}
	for _, raw := range []string{"http://169.254.169.254/latest/meta-data", "http://[fe80::1]", "http://[::]", "http://[fd00:ec2::254]", "http://[fd00:ec2::23]", "http://[fd20:ce::254]",
		"http://[fd00:c1::a9fe:a9fe]", "http://100.100.100.200", "http://168.63.129.16:32526/vmSettings", "http://[64:ff9b::a83f:8110]", "http://[::ffff:169.254.169.254]",
		"http://[64:ff9b::a9fe:a9fe]", "http://[64:ff9b:1::a9fe:a9fe]", "http://[2002:a9fe:a9fe::]", "http://[::a9fe:a9fe]", "http://[64:ff9b::6464:64c8]"} {
		for _, g := range []*Guard{public, open} {
			if err := check(g, raw); !failure.Is(err, failure.AddressNotAllowed) || !strings.Contains(err.Error(), "no webb reaches it") {
				t.Errorf("%s with %+v: %v, want address_not_allowed for good", raw, g, err)
			}
		}
	}
}

func lookup(names map[string]string) func(context.Context, string) ([]netip.Addr, error) {
	return func(_ context.Context, host string) ([]netip.Addr, error) {
		if a, ok := names[host]; ok {
			return []netip.Addr{netip.MustParseAddr(a)}, nil
		}
		return nil, errors.New("no such host")
	}
}

func TestResolves(t *testing.T) {
	g := &Guard{Lookup: lookup(map[string]string{"public.example": "93.184.215.14", "inside.example": "10.0.0.8", "clouds.example": "169.254.169.254"})}
	if err := g.Resolves(t.Context(), "public.example"); err != nil {
		t.Errorf("a public name: %v", err)
	}
	if err := g.Resolves(t.Context(), "unknown.example"); err != nil {
		t.Errorf("a name only the proxy resolves: %v", err)
	}
	for name, want := range map[string]string{
		"inside.example": "inside.example leads to an address that is not public, and this webb reaches the public internet only, unless it is started with --allow-host inside.example",
		"clouds.example": "clouds.example leads to an address that is not public, and no webb reaches it",
	} {
		if err := g.Resolves(t.Context(), name); !failure.Is(err, failure.AddressNotAllowed) || failure.Of(err).Message != want {
			t.Errorf("a public name of a private address: %v, want %s", err, want)
		}
	}
	g.Private = true
	if err, want := g.Resolves(t.Context(), "clouds.example"), "clouds.example leads to 169.254.169.254, and no webb reaches it"; err == nil || failure.Of(err).Message != want {
		t.Errorf("where private networks may be known: %v, want %s", err, want)
	}
}

// A person's own command may be led into the networks where one of its addresses is.
func TestACommand(t *testing.T) {
	names := func(_ context.Context, host string) (out []netip.Addr, err error) {
		for _, a := range strings.Fields(map[string]string{
			"example.com": "93.184.215.14", "wiki.example.com": "10.0.0.8 fd00::8", "home.example": "192.168.1.2 93.184.215.14",
			"tunnel.example": "198.18.0.3", "clouds.example": "169.254.169.254",
		}[host]) {
			out = append(out, netip.MustParseAddr(a))
		}
		if out == nil {
			err = errors.New("no such host")
		}
		return out, err
	}
	given := func(addresses ...string) *Guard {
		var named []*url.URL
		for _, at := range addresses {
			u, err := Parse(at)
			if err != nil {
				t.Fatal(err)
			}
			named = append(named, u)
		}
		return (&Guard{command: true, Lookup: names}).open(t.Context(), named)
	}
	for at, private := range map[string]bool{
		"https://example.com": false, "https://93.184.215.14": false, "https://unknown.example": false, "https://home.example": false,
		"https://tunnel.example": false, "https://clouds.example": false, "http://169.254.169.254": false, "http://198.18.0.3": false,
		"http://localhost:3000": true, "http://127.0.0.1:3000": true, "http://127.1": true, "http://nas": true, "http://nas.local": true,
		"http://192.168.1.2": true, "http://[::1]:3000": true, "http://[fd00::8]": true, "https://wiki.example.com": true,
	} {
		g := given(at)
		for _, inside := range []string{"http://10.0.0.1", "http://localhost", "http://[::ffff:127.0.0.1]"} {
			err := check(g, inside)
			if (err == nil) != private || err != nil && (!failure.Is(err, failure.AddressNotAllowed) || strings.Contains(err.Error(), "--allow")) {
				t.Errorf("from %s to %s: %v", at, inside, err)
			}
		}
		if err := g.Resolves(t.Context(), "tunnel.example"); err != nil {
			t.Errorf("from %s to a made-up address: %v", at, err)
		}
		if check(g, "http://169.254.169.254") == nil || g.Resolves(t.Context(), "clouds.example") == nil {
			t.Errorf("from %s it is led to a cloud's metadata", at)
		}
	}
	if check(given("https://example.com", "http://localhost"), "http://10.0.0.1") != nil {
		t.Error("one of two addresses is on this machine, and the command cannot reach its networks")
	}
	// Whose name it is may have it lead elsewhere, there and back.
	for name, to := range map[string]string{"example.com": "127.0.0.1", "wiki.example.com": "93.184.215.14"} {
		if err := given("https://"+name).leads(name, netip.MustParseAddr(to)); !failure.Is(err, failure.AddressNotAllowed) {
			t.Errorf("%s now leads to %s: %v", name, to, err)
		}
	}
}

// A tunnel gives every name an address of its own, a public one and one of this machine
// alike, so nothing of it is reached unless its user allows more.
func TestNamesWithMadeUpAddresses(t *testing.T) {
	names := lookup(map[string]string{"example.com": "198.18.0.3", "localhost.example": "198.18.0.7"})
	for _, name := range []string{"example.com", "localhost.example"} {
		err := (&Guard{Lookup: names}).Resolves(t.Context(), name)
		if !failure.Is(err, failure.AddressNotAllowed) {
			t.Errorf("%s: %v, want address_not_allowed", name, err)
			continue
		}
		for _, says := range []string{name, "made-up", "Surge", "--allow-private"} {
			if !strings.Contains(err.Error(), says) {
				t.Errorf("%q does not say %q", err, says)
			}
		}
		for _, g := range []*Guard{{Private: true, Lookup: names}, {Hosts: []string{name}, Lookup: names}} {
			if err := g.Resolves(t.Context(), name); err != nil {
				t.Errorf("%s with %+v: %v", name, g, err)
			}
		}
	}
	// This is refused before anything is sent.
	if _, err := (&Guard{Lookup: names}).Dial(t.Context(), "tcp", "198.18.0.7:80"); !failure.Is(err, failure.AddressNotAllowed) {
		t.Errorf("a connection to a made-up address: %v, want address_not_allowed", err)
	}
}

func TestDialChecksTheAddressConnectedTo(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if _, err := (&Guard{}).Dial(t.Context(), "tcp", l.Addr().String()); !failure.Is(err, failure.AddressNotAllowed) {
		t.Errorf("a server dials loopback: %v, want address_not_allowed", err)
	}
	conn, err := (&Guard{Private: true}).Dial(t.Context(), "tcp", l.Addr().String())
	if err != nil {
		t.Fatalf("private addresses allowed: %v", err)
	}
	conn.Close()
}

// A host that is allowed may be written as a person writes it.
func TestHowAnAllowedHostIsWritten(t *testing.T) {
	g := &Guard{Hosts: []string{"Nas.Local.", "bücher.internal", "[::1]"}}
	for _, raw := range []string{"http://nas.local/", "http://NAS.local./a", "http://bücher.internal/", "http://xn--bcher-kva.internal/", "http://[::1]:8080/"} {
		if err := check(g, raw); err != nil {
			t.Errorf("%s: %v", raw, err)
		}
	}
	if err := check(g, "http://other.local/"); !failure.Is(err, failure.AddressNotAllowed) {
		t.Errorf("another host: %v, want address_not_allowed", err)
	}
}
