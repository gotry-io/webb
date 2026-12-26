package browser

import (
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/chromedp"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/scrape"
)

// What a page can send by other means than a request must not pass by the gate either.
func TestAPageHasNoOtherWayOut(t *testing.T) {
	t.Parallel()
	var packets, connections atomic.Int32
	udp, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer udp.Close()
	go func() {
		for buffer := make([]byte, 2048); ; packets.Add(1) {
			if _, _, err := udp.ReadFrom(buffer); err != nil {
				return
			}
		}
	}()
	tcp, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer tcp.Close()
	go func() {
		for {
			conn, err := tcp.Accept()
			if err != nil {
				return
			}
			connections.Add(1)
			conn.Close()
		}
	}()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		fmt.Fprintf(w, `<p id="out">at work</p><script>
			const peer = new RTCPeerConnection({iceServers: [
				{urls: ["stun:%[1]s", "stun:%[2]s"]},
				{urls: ["turn:%[1]s?transport=udp", "turn:%[2]s?transport=tcp"], username: "a", credential: "b"},
			]});
			peer.createDataChannel("a");
			peer.createOffer().then(o => peer.setLocalDescription(o));
			try { new WebTransport("https://%[1]s/").ready.catch(() => {}) } catch {}
			peer.onicegatheringstatechange = () => { if (peer.iceGatheringState == "complete") out.textContent = "done" };
			setTimeout(() => out.textContent = "done", 5000);
		</script>`, udp.LocalAddr(), tcp.Addr())
	}))
	defer s.Close()
	// Only the page's own host may be reached, and that by its name.
	b := local(t, &address.Guard{Hosts: []string{"localhost"}})
	o := scrape.Defaults()
	o.WaitFor = "#out:not(:empty)"
	o.Wait = 3 * time.Second
	got, err := b.Show(t.Context(), view(t, strings.Replace(s.URL, "127.0.0.1", "localhost", 1), o))
	if err != nil || !strings.Contains(string(got.Body), "done") {
		t.Fatalf("%v, %v", got, err)
	}
	if packets.Load() > 0 || connections.Load() > 0 {
		t.Errorf("a page sent %d packets and made %d connections past the gate", packets.Load(), connections.Load())
	}
}

// Whoever starts a browser for webb is told of the same features.
func TestTheFeaturesAreDocumented(t *testing.T) {
	text, err := os.ReadFile("../../docs/install.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "--disable-features="+strings.Join(unwanted, ",")+"\n") {
		t.Errorf("docs/install.md does not name %s", strings.Join(unwanted, ","))
	}
}

// Chrome has much to ask its maker: for updates, for who is signed in, for what a page's
// forms are. None of it leaves the machine, and neither does anything a page has the browser
// look up in other ways than a request. This is the browser's own account of its network.
func TestTheBrowserSendsNothingOfItsOwn(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	wrapper, file := filepath.Join(dir, "browser"), filepath.Join(dir, "net.json")
	script := fmt.Sprintf("#!/bin/sh\nexec '%s' '--log-net-log=%s' \"$@\"\n", installed(t), file)
	if err := os.WriteFile(wrapper, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	b, asked := proxied(t, wrapper, `<form><input name="email" autocomplete="email"><input name="street"><input name="city"><input type="password"></form><script>
		const away = new RTCPeerConnection({iceServers: [{urls: "stun:stun.example.net"}, {urls: "turn:turn.example.net?transport=tcp", username: "a", credential: "b"}]});
		away.createDataChannel("a");
		away.createOffer().then(o => away.setLocalDescription(o));
		const near = new RTCPeerConnection(), other = new RTCPeerConnection();
		near.createDataChannel("a");
		near.createOffer().then(async o => {
			await near.setLocalDescription(o); await other.setRemoteDescription(o);
			await other.setLocalDescription(await other.createAnswer()); await near.setRemoteDescription(other.localDescription);
			near.addIceCandidate({candidate: "candidate:1 1 udp 2113937151 somebody.local 54321 typ host", sdpMid: "0"});
		});</script>`, public)
	o := scrape.Defaults()
	o.Wait = 3 * time.Second
	if _, err := b.Show(t.Context(), view(t, "http://example.net/", o)); err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	err := chromedp.Cancel(b.ctx) // it ends by itself, and its account is complete
	b.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	var account struct {
		Constants struct{ LogEventTypes map[string]int }
		Events    []struct {
			Type   int
			Params struct{ Address string }
		}
		PolledData []struct {
			HostResolverInfo struct {
				Cache struct {
					Entries []struct {
						Hostname  string
						Endpoints []any `json:"ip_endpoints"`
					}
				}
			}
		}
	}
	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(text, &account); err != nil {
		t.Fatal(err)
	}

	for _, what := range asked() {
		if what != "CONNECT example.net:80" && what != "CONNECT turn.example.net:3478" {
			t.Errorf("the page's gate was asked for what the page did not: %s", what)
		}
	}
	reached := map[string]int{}
	for _, e := range account.Events {
		switch e.Type {
		case account.Constants.LogEventTypes["TCP_CONNECT_ATTEMPT"]:
			if at := e.Params.Address; at != "" && at != strings.TrimPrefix(nowhere, "http://") {
				reached[at]++
			}
		case account.Constants.LogEventTypes["UDP_BYTES_SENT"]:
			t.Errorf("a UDP packet was sent to %q", e.Params.Address)
		}
	}
	if len(reached) != 1 || !strings.HasPrefix(slices.Collect(maps.Keys(reached))[0], "127.0.0.1:") {
		t.Errorf("connected to %v, want the page's gate and nothing else", reached)
	}
	if len(account.PolledData) == 0 {
		t.Error("the account says nothing of the names that were looked up")
	}
	for _, network := range account.PolledData { // one for each context
		for _, e := range network.HostResolverInfo.Cache.Entries {
			if len(e.Endpoints) > 0 {
				t.Errorf("the browser looked up %s itself", e.Hostname)
			}
		}
	}
}
