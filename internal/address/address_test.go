package address

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"testing"

	"github.com/gotry-io/webb/internal/failure"
)

func TestParse(t *testing.T) {
	for raw, want := range map[string]string{
		"example.com":                       "https://example.com",
		"  http://Example.COM./a?b#c ":      "http://example.com/a?b#c",
		"https://example.com:443/a":         "https://example.com/a",
		"http://example.com:8080":           "http://example.com:8080",
		"https://bücher.example/":           "https://xn--bcher-kva.example/",
		"http://[2606:2800:220:1::1]:80/":   "http://[2606:2800:220:1::1]/",
		"http://[2606:2800:220:1::1]:8080/": "http://[2606:2800:220:1::1]:8080/",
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
	privates := []string{"http://localhost:9000", "http://intranet", "http://nas.local", "http://hooks.internal", "http://127.0.0.1",
		"http://10.1.2.3", "http://192.168.1.5", "http://172.20.0.1", "http://100.64.0.1", "http://[::1]", "http://[fd00::1]",
		"http://[::ffff:10.0.0.1]", "http://[64:ff9b::a00:1]", "http://[64:ff9b:1::a00:1]", "http://[2002:a00:1::1]"}
	for _, raw := range privates {
		if err := check(public, raw); !failure.Is(err, failure.AddressNotAllowed) {
			t.Errorf("%s on a server: %v, want address_not_allowed", raw, err)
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
	for _, raw := range []string{"http://169.254.169.254/latest/meta-data", "http://[fe80::1]", "http://0.0.0.0", "http://[fd00:ec2::254]", "http://100.100.100.200", "http://[::ffff:169.254.169.254]",
		"http://[64:ff9b::a9fe:a9fe]", "http://[64:ff9b:1::a9fe:a9fe]", "http://[2002:a9fe:a9fe::]", "http://[::a9fe:a9fe]", "http://[64:ff9b::6464:64c8]"} {
		for _, g := range []*Guard{public, open} {
			if err := check(g, raw); !failure.Is(err, failure.AddressNotAllowed) {
				t.Errorf("%s with %+v: %v, want address_not_allowed", raw, g, err)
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
	g := &Guard{Lookup: lookup(map[string]string{"public.example": "93.184.215.14", "inside.example": "10.0.0.8", "fake.example": "198.18.0.7"})}
	if err := g.Resolves(t.Context(), "public.example"); err != nil {
		t.Errorf("a public name: %v", err)
	}
	if err := g.Resolves(t.Context(), "unknown.example"); err != nil {
		t.Errorf("a name only the proxy resolves: %v", err)
	}
	if err := g.Resolves(t.Context(), "inside.example"); !failure.Is(err, failure.AddressNotAllowed) {
		t.Errorf("a public name of a private address: %v", err)
	}
	if err := g.Resolves(t.Context(), "fake.example"); !failure.Is(err, failure.AddressNotAllowed) {
		t.Errorf("an address of the tunnel's block without a tunnel: %v", err)
	}
	g.Lookup = lookup(map[string]string{"example.com": "198.18.0.3", "fake.example": "198.18.0.7"})
	if err := g.Resolves(t.Context(), "fake.example"); err != nil {
		t.Errorf("a public name behind a tunnel: %v", err)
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
