package fetch

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/failure"
)

func TestPost(t *testing.T) {
	var got *http.Request
	var body []byte
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		got = r
		body, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusCreated)
		fmt.Fprint(w, "thanks")
	})
	c, _ := client()
	resp, err := c.Post(t.Context(), Post{URL: at(t, s.URL+"/hook?a=1#part"), Header: http.Header{"Content-Type": {"application/json"}}, Body: []byte(`{}`)})
	if err != nil || resp.Status != http.StatusCreated || string(resp.Body) != "thanks" || !resp.At.Equal(start) {
		t.Fatalf("%+v, %v", resp, err)
	}
	if got.Method != http.MethodPost || got.RequestURI != "/hook?a=1" || string(body) != "{}" || got.Header.Get("Content-Type") != "application/json" {
		t.Errorf("sent %s %s %q with %v", got.Method, got.RequestURI, body, got.Header)
	}
	if !strings.Contains(got.UserAgent(), "webb/1.0") {
		t.Errorf("sent as %q", got.UserAgent())
	}
}

// What a status means for what was sent is the caller's to say, so none is a failure.
func TestPostGivesTheAnswerAsItIs(t *testing.T) {
	var asked atomic.Int32
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		switch r.URL.Path {
		case "/moved":
			http.Redirect(w, r, "/elsewhere", http.StatusPermanentRedirect)
		case "/long":
			w.Write(make([]byte, 1<<20))
		case "/500":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			t.Errorf("%s was asked for", r.URL.Path)
		}
	})
	for path, want := range map[string]struct{ status, body int }{"/moved": {308, 0}, "/long": {200, maxAnswer}, "/500": {500, 0}} {
		c, _ := client()
		asked.Store(0)
		resp, err := c.Post(t.Context(), Post{URL: at(t, s.URL+path)})
		if err != nil || resp.Status != want.status || len(resp.Body) != want.body || asked.Load() != 1 {
			t.Errorf("%s: %+v, %v after %d requests", path, resp, err, asked.Load())
		}
	}
}

// What came of an answer that breaks off is there, and it is said that this is not all of it.
func TestPostWithAnAnswerCutShort(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "100")
		if r.URL.Path == "/busy" {
			w.Header().Set("Retry-After", "3600")
			w.WriteHeader(http.StatusTooManyRequests)
		}
		fmt.Fprint(w, "half")
	})
	c, _ := client()
	resp, err := c.Post(t.Context(), Post{URL: at(t, s.URL+"/broken")})
	if !failure.Is(err, failure.Network) || resp == nil || resp.Status != http.StatusOK || string(resp.Body) != "half" {
		t.Errorf("%+v, %v, want the half and a network failure", resp, err)
	}
	if resp, err := c.Post(t.Context(), Post{URL: at(t, s.URL+"/busy")}); !failure.Is(err, failure.RateLimited) || resp == nil {
		t.Errorf("a host that asks to be left alone: %+v, %v", resp, err)
	}
	if _, err := c.Post(t.Context(), Post{URL: at(t, s.URL+"/broken")}); !failure.Is(err, failure.RateLimited) {
		t.Errorf("it is asked again at once: %v", err)
	}
}

func TestPostWithAnotherMethod(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, r.Method, strings.Repeat("x", maxAnswer))
	})
	c, _ := client()
	resp, err := c.Post(t.Context(), Post{Method: http.MethodDelete, URL: at(t, s.URL), Most: 1 << 20})
	if err != nil || len(resp.Body) != len("DELETE")+maxAnswer || !strings.HasPrefix(string(resp.Body), "DELETE") {
		t.Errorf("%.10s, %v", resp.Body, err)
	}
}

func TestPostIsNotSentTwice(t *testing.T) {
	var asked atomic.Int32
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		panic(http.ErrAbortHandler)
	})
	c, _ := client()
	if _, err := c.Post(t.Context(), Post{URL: at(t, s.URL), Body: []byte("a")}); !failure.Is(err, failure.Network) || asked.Load() != 1 {
		t.Errorf("%v after %d requests, want a network failure after one", err, asked.Load())
	}
}

func TestPostKeepsTheRules(t *testing.T) {
	s := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			<-r.Context().Done()
			return
		}
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusTooManyRequests)
	})
	// A private address.
	if _, err := New(Options{}).Post(t.Context(), Post{URL: at(t, s.URL)}); !failure.Is(err, failure.AddressNotAllowed) {
		t.Errorf("a private address: %v", err)
	}
	// Retry-After, which every later request keeps.
	c, now := client()
	resp, err := c.Post(t.Context(), Post{URL: at(t, s.URL)})
	if f := failure.Of(err); resp == nil || resp.Status != 429 || f == nil || f.Code != failure.RateLimited || !f.RetryAt.Equal(start.Add(30*time.Second)) {
		t.Errorf("asked too often: %+v, %v", resp, err)
	}
	c.Post(t.Context(), Post{URL: at(t, s.URL)})
	if now.Now().Before(start.Add(30 * time.Second)) {
		t.Errorf("the host was asked again at %v", now.Now())
	}
	// The time an answer may take, which begins with the request and not with the wait.
	c = New(Options{Guard: &address.Guard{Private: true}, Spacing: 100 * time.Millisecond})
	for range 2 {
		before := time.Now()
		_, err = c.Post(t.Context(), Post{URL: at(t, s.URL+"/slow"), Timeout: 50 * time.Millisecond})
		if !failure.Is(err, failure.Timeout) || !strings.Contains(err.Error(), "longer than allowed") || time.Since(before) > 10*time.Second {
			t.Errorf("an answer that takes too long: %v", err)
		}
	}
}

func TestDial(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			fmt.Fprint(conn, "220 hello\r\n")
			conn.Close()
		}
	}()
	addr := l.Addr().String()
	greeting := func(conn net.Conn, err error) string {
		if err != nil {
			return err.Error()
		}
		defer conn.Close()
		line, _ := bufio.NewReader(conn).ReadString('\n')
		return line
	}
	c, now := client()
	for range 2 {
		if got := greeting(c.Dial(t.Context(), addr)); got != "220 hello\r\n" {
			t.Errorf("a connection said %q", got)
		}
	}
	if now.Now().Sub(start) != DefaultSpacing {
		t.Errorf("two connections took %v, want %v", now.Now().Sub(start), DefaultSpacing)
	}
	if _, err := New(Options{}).Dial(t.Context(), addr); !failure.Is(err, failure.AddressNotAllowed) {
		t.Errorf("a private address: %v", err)
	}
	if _, err := New(Options{}).Dial(t.Context(), "localhost:25"); !failure.Is(err, failure.AddressNotAllowed) {
		t.Errorf("a private name: %v", err)
	}
	l.Close()
	if _, err := c.Dial(t.Context(), addr); !failure.Is(err, failure.Network) || strings.Contains(err.Error(), "dial") {
		t.Errorf("a server that is down: %v", err)
	}
}

func TestDialGoesThroughTheProxy(t *testing.T) {
	var asked atomic.Value
	proxy := serve(t, func(w http.ResponseWriter, r *http.Request) {
		asked.Store(r.Method + " " + r.Host)
		if strings.HasPrefix(r.Host, "refused.") {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close()
		// What a server says first can come with the proxy's own answer.
		fmt.Fprint(conn, "HTTP/1.1 200 OK\r\n\r\n220 by proxy\r\n")
	})
	p, _ := url.Parse(proxy.URL)
	c := New(Options{Guard: &address.Guard{Lookup: nobody}, Proxy: p, Clock: clock.NewFake(start)})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	conn, err := c.Dial(ctx, "unknown.example:587")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if line, _ := bufio.NewReader(conn).ReadString('\n'); line != "220 by proxy\r\n" || asked.Load() != "CONNECT unknown.example:587" {
		t.Errorf("%q; the proxy was asked for %v", line, asked.Load())
	}
	if _, err := c.Dial(ctx, "refused.example:25"); !failure.Is(err, failure.Network) || !strings.Contains(err.Error(), "403") {
		t.Errorf("a proxy that refuses: %v", err)
	}
	// The name need not resolve here for the proxy to know it.
	asked.Store("")
	for _, host := range []string{"127.0.0.1", "mail.internal"} {
		if _, err := c.Dial(ctx, host+":25"); !failure.Is(err, failure.AddressNotAllowed) || asked.Load() != "" {
			t.Errorf("%s through the proxy: %v", host, err)
		}
		if _, err := c.Post(ctx, Post{URL: at(t, "http://"+host+"/")}); !failure.Is(err, failure.AddressNotAllowed) || asked.Load() != "" {
			t.Errorf("%s through the proxy: %v", host, err)
		}
	}
}
