package browser

import (
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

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
