package browser

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/scrape"
)

// foreign starts a browser that is not webb's own, and returns where it answers.
func foreign(t *testing.T) string {
	t.Helper()
	profile := t.TempDir()
	args := []string{"--headless", "--remote-debugging-port=0", "--user-data-dir=" + profile, "--no-first-run", "--disable-gpu"}
	if os.Getenv("CI") != "" {
		args = append(args, "--no-sandbox")
	}
	browser := exec.Command(installed(t), args...)
	browser.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := browser.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// Its processes write into the profile, which is removed next, until each of them has ended.
		group := -browser.Process.Pid
		syscall.Kill(group, syscall.SIGKILL)
		browser.Wait()
		for began := time.Now(); syscall.Kill(group, 0) == nil && time.Since(began) < 5*time.Second; {
			time.Sleep(10 * time.Millisecond)
		}
	})
	for range 300 {
		said, _ := os.ReadFile(filepath.Join(profile, "DevToolsActivePort"))
		if port, path, ok := strings.Cut(string(said), "\n"); ok && path != "" {
			return "127.0.0.1:" + port + strings.TrimSpace(path)
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("the browser does not say where it answers")
	return ""
}

// mishears stands before a browser and has it hear something else than it is told, which is as
// long: another name of a parameter is one that it does not know.
func mishears(t *testing.T, browser, told, heard string) string {
	t.Helper()
	if len(told) != len(heard) {
		t.Fatalf("%q and %q are not as long as each other", told, heard)
	}
	host, path, _ := strings.Cut(browser, "/")
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	pass := func(webb, to net.Conn) {
		defer webb.Close()
		defer to.Close()
		go io.Copy(webb, to)
		in := bufio.NewReader(webb)
		opening, err := http.ReadRequest(in)
		if err != nil || opening.Write(to) != nil {
			return
		}
		// Each frame of a WebSocket (RFC 6455, 5.2) says how long it is, and how it is masked.
		for {
			head := make([]byte, 2, 14)
			if _, err := io.ReadFull(in, head); err != nil {
				return
			}
			more := map[byte]int{126: 2, 127: 8}[head[1]&0x7f]
			head = head[:2+more+4]
			if _, err := io.ReadFull(in, head[2:]); err != nil {
				return
			}
			size, mask := uint64(head[1]&0x7f), head[2+more:]
			switch more {
			case 2:
				size = uint64(binary.BigEndian.Uint16(head[2:]))
			case 8:
				size = binary.BigEndian.Uint64(head[2:])
			}
			said := make([]byte, size)
			if _, err := io.ReadFull(in, said); err != nil {
				return
			}
			turn := func() {
				for i := range said {
					said[i] ^= mask[i%4]
				}
			}
			turn()
			said = bytes.ReplaceAll(said, []byte(told), []byte(heard))
			turn()
			if _, err := to.Write(append(head, said...)); err != nil {
				return
			}
		}
	}
	go func() {
		for {
			webb, err := l.Accept()
			if err != nil {
				return
			}
			to, err := net.Dial("tcp", host)
			if err != nil {
				webb.Close()
				return
			}
			go pass(webb, to)
		}
	}()
	return l.Addr().String() + "/" + path
}

// A page is opened in a browser that somebody else started when what it asks for comes to
// webb, and in no other: that would reach what webb may not, and nobody would know.
func TestABrowserElsewhereGoesOutThroughWebb(t *testing.T) {
	t.Parallel()
	var asked atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		asked.Add(1)
		w.Header().Set("Content-Type", "text/html")
		io.WriteString(w, `<p id="out"></p><script>out.textContent = "by a script"</script>`)
	}))
	defer s.Close()
	at := foreign(t)
	for name, test := range map[string]struct {
		url  string
		wont string // why no page is opened, "" where one is
	}{
		"one that keeps to the page's proxy":         {at, ""},
		"one that knows of no proxy for a page":      {mishears(t, at, `"proxyServer"`, `"proxyNobody"`), "past webb"},
		"one that goes to its own machine by itself": {mishears(t, at, `"proxyBypassList"`, `"proxyBypassNone"`), "past webb"},
		"one that does not reach webb":               {mishears(t, at, `"proxyServer":"http://127.0.0.1:`, `"proxyServer":"http://[00:0::1]:`), "cannot reach webb"},
	} {
		t.Run(name, func(t *testing.T) {
			asked.Store(0)
			b := New(Options{URL: "ws://" + test.url, Client: fetch.New(fetch.Options{Version: "1.0", Guard: &address.Guard{Private: true}, Spacing: time.Millisecond})})
			defer b.Close()
			for range 2 { // it is no other one the next time
				got, err := b.Show(t.Context(), view(t, s.URL+"/", scrape.Defaults()))
				if test.wont == "" {
					if err != nil || !strings.Contains(string(got.Body), "by a script") {
						t.Fatalf("%v, %v; want the page", got, err)
					}
					continue
				}
				if !failure.Is(err, failure.Browser) || !strings.Contains(err.Error(), test.wont) || strings.Contains(err.Error(), test.url) {
					t.Errorf("%v; want it to say %q and not where the browser is", err, test.wont)
				}
			}
			if n := asked.Load(); test.wont != "" && n > 0 {
				t.Errorf("the site was asked %d times past webb", n)
			}
		})
	}
}
