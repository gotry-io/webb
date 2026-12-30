package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
)

// A caller is a client that asks a server by its address.
type caller struct {
	t  *testing.T
	at string
}

func byAddress(t *testing.T, s *Server) caller {
	t.Helper()
	h := httptest.NewServer(s.Handler())
	t.Cleanup(func() {
		h.CloseClientConnections()
		h.Close()
		s.Close()
	})
	return caller{t, h.URL}
}

// post sends a text with headers, and returns the status and what came back.
func (c caller) post(ctx context.Context, text string, headers ...string) (*http.Response, string, error) {
	c.t.Helper()
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.at, strings.NewReader(text))
	if err != nil {
		c.t.Fatal(err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	for i := 0; i < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	return resp, string(body), err
}

// ask sends a message that has to be answered with one, and returns that.
func (c caller) ask(text string, headers ...string) (int, object) {
	c.t.Helper()
	resp, body, err := c.post(c.t.Context(), text, headers...)
	if err != nil {
		c.t.Fatal(err)
	}
	var m object
	if err := json.Unmarshal([]byte(body), &m); err != nil || m["jsonrpc"] != "2.0" || resp.Header.Get("Content-Type") != "application/json" {
		c.t.Fatalf("%.200s is answered with no message: %d %s %.300s", text, resp.StatusCode, resp.Header, body)
	}
	return resp.StatusCode, m
}

const meta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`

// current is a request of the newest revision, with the headers that go with it.
func current(method, params string) (string, []string) {
	if params != "" {
		params += ","
	}
	return `{"jsonrpc":"2.0","id":"a","method":"` + method + `","params":{` + params + meta + `}}`, []string{"MCP-Protocol-Version", "2026-07-28", "Mcp-Method", method}
}

// call calls a tool in the newest revision.
func (c caller) call(tool string, arguments object) (string, bool) {
	c.t.Helper()
	given, _ := json.Marshal(arguments)
	text, headers := current("tools/call", `"name":"`+tool+`","arguments":`+string(given))
	status, m := c.ask(text, append(headers, "Mcp-Name", tool)...)
	if status != http.StatusOK || m["id"] != "a" {
		c.t.Fatalf("%d, %v", status, m)
	}
	return (&assistant{t: c.t}).text(m)
}

func TestTheNewestRevisionByAddress(t *testing.T) {
	w, c := newWebsite(t), byAddress(t, server(here(), nil))
	text, headers := current("server/discover", "")
	status, m := c.ask(text, headers...)
	if result, _ := m["result"].(object); status != http.StatusOK || fmt.Sprint(result["supportedVersions"]) != "[2026-07-28]" {
		t.Errorf("%d, %v", status, m)
	}
	text, headers = current("tools/list", "")
	if _, m := c.ask(text, headers...); len(m["result"].(object)["tools"].([]any)) != 3 {
		t.Errorf("%v", m)
	}
	if text, wrong := c.call("scrape", object{"url": w.URL + "/a"}); wrong || !strings.Contains(quoted(t, text)[0], "# A") {
		t.Errorf("%s", text)
	}
	if text, wrong := c.call("scrape", object{"url": w.URL + "/missing"}); !wrong || !strings.Contains(text, "not_found") {
		t.Errorf("a page that could not be read is an answer that says so: %s", text)
	}
	// A client may write the name of a tool in base64.
	text, headers = current("tools/call", `"name":"map","arguments":{"url":"`+w.URL+`"}`)
	if status, m := c.ask(text, append(headers, "Mcp-Name", "=?base64?bWFw?=")...); status != http.StatusOK || m["result"] == nil {
		t.Errorf("%d, %v", status, m)
	}
}

func TestAHandshakeByAddress(t *testing.T) {
	w, c := newWebsite(t), byAddress(t, server(here(), nil))
	status, m := c.ask(`{"jsonrpc":"2.0","id":0,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"c","version":"1"}}}`)
	if result, _ := m["result"].(object); status != http.StatusOK || result["protocolVersion"] != "2025-06-18" || result["instructions"] == "" {
		t.Errorf("%d, %v", status, m)
	}
	for _, quiet := range []string{`{"jsonrpc":"2.0","method":"notifications/initialized"}`, `{"jsonrpc":"2.0","id":5,"result":{}}`} {
		resp, body, err := c.post(t.Context(), quiet, "MCP-Protocol-Version", "2025-06-18")
		if err != nil || resp.StatusCode != http.StatusAccepted || body != "" || resp.Header.Get("Mcp-Session-Id") != "" {
			t.Errorf("%s: %v, %v %q", quiet, err, resp, body)
		}
	}
	// Nothing is held of a client, so none has to begin again when the server did.
	for _, headers := range [][]string{nil, {"MCP-Protocol-Version", "2025-06-18"}, {"MCP-Protocol-Version", "2025-11-25", "Mcp-Session-Id", "of another server"}} {
		status, m := c.ask(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"scrape","arguments":{"url":"`+w.URL+`/a"},"_meta":{"progressToken":1}}}`, headers...)
		if text, wrong := (&assistant{t: t}).text(m); status != http.StatusOK || wrong || !strings.Contains(text, "# A") {
			t.Errorf("%v: %d, %s", headers, status, text)
		}
		if status, m := c.ask(`{"jsonrpc":"2.0","id":3,"method":"ping"}`, headers...); status != http.StatusOK || len(m["result"].(object)) != 0 {
			t.Errorf("%v: %d, %v", headers, status, m)
		}
	}
}

func TestMistakesByAddress(t *testing.T) {
	c := byAddress(t, server(here(), nil))
	list := `{"jsonrpc":"2.0","id":"a","method":"tools/list","params":{` + meta + `}}`
	call := `{"jsonrpc":"2.0","id":"a","method":"tools/call","params":{"name":"scrape",` + meta + `}}`
	older := func(method, params string) string {
		return `{"jsonrpc":"2.0","id":"a","method":"` + method + `","params":` + params + `}`
	}
	version := []string{"MCP-Protocol-Version", "2026-07-28"}
	for name, test := range map[string]struct {
		text    string
		headers []string
		status  int
		code    float64
	}{
		"no JSON":                      {"no JSON", nil, 400, notJSON},
		"nothing":                      {"", nil, 400, notJSON},
		"several messages":             {`[{"jsonrpc":"2.0","id":1,"method":"ping"}]`, nil, 400, notARequest},
		"another protocol":             {`{"id":1,"method":"ping"}`, nil, 400, notARequest},
		"too large":                    {strings.Repeat(" ", maxMessage+1), nil, 413, notARequest},
		"no header":                    {list, nil, 400, headerMismatch},
		"another version in it":        {list, []string{"MCP-Protocol-Version", "2025-11-25", "Mcp-Method", "tools/list"}, 400, headerMismatch},
		"no method in a header":        {list, version, 400, headerMismatch},
		"another method in it":         {list, append(version[:2:2], "Mcp-Method", "tools/call"), 400, headerMismatch},
		"no tool in a header":          {call, append(version[:2:2], "Mcp-Method", "tools/call"), 400, headerMismatch},
		"another tool in it":           {call, append(version[:2:2], "Mcp-Method", "tools/call", "Mcp-Name", "map"), 400, headerMismatch},
		"no version in the message":    {older("tools/list", "{}"), append(version[:2:2], "Mcp-Method", "tools/list"), 400, invalidParams},
		"a version to come":            {strings.ReplaceAll(list, "2026-07-28", "2030-01-01"), []string{"MCP-Protocol-Version", "2030-01-01", "Mcp-Method", "tools/list"}, 400, unknownVersion},
		"an old version there was not": {older("tools/list", "{}"), []string{"MCP-Protocol-Version", "1900-01-01"}, 400, unknownVersion},
		"no such method":               {strings.ReplaceAll(list, "tools/list", "resources/list"), append(version[:2:2], "Mcp-Method", "resources/list"), 404, unknownMethod},
		"no such method, before":       {older("resources/list", "{}"), nil, 200, unknownMethod},
		"no such tool":                 {strings.ReplaceAll(call, "scrape", "none"), append(version[:2:2], "Mcp-Method", "tools/call", "Mcp-Name", "none"), 400, invalidParams},
		"no such tool, before":         {older("tools/call", `{"name":"none"}`), nil, 200, invalidParams},
		"params that are none":         {older("tools/call", `[1]`), append(version[:2:2], "Mcp-Method", "tools/call"), 400, invalidParams},
		"params that are none, before": {older("tools/call", `[1]`), []string{"MCP-Protocol-Version", "2025-11-25"}, 200, invalidParams},
	} {
		status, m := c.ask(test.text, test.headers...)
		if id := m["id"]; status != test.status || code(m) != test.code || (id == "a") != strings.Contains(test.text, `"a"`) {
			t.Errorf("%s: %d, %v; want %d and %v", name, status, m, test.status, test.code)
		}
	}
	for _, method := range []string{http.MethodGet, http.MethodDelete, http.MethodPut, http.MethodOptions} {
		r, _ := http.NewRequestWithContext(t.Context(), method, c.at, nil)
		resp, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed || resp.Header.Get("Allow") != "POST" {
			t.Errorf("%s: %d, %v", method, resp.StatusCode, resp.Header)
		}
	}
}

// A message that was cut short is none, even when what came of it could be one.
func TestAMessageCutShort(t *testing.T) {
	c := byAddress(t, server(here(), nil))
	conn, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", strings.TrimPrefix(c.at, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	fmt.Fprintf(conn, "POST / HTTP/1.1\r\nHost: webb\r\nContent-Length: 100\r\n\r\n%s", `{"jsonrpc":"2.0","id":1,"method":"ping"}`)
	conn.(*net.TCPConn).CloseWrite()
	answer, err := io.ReadAll(conn)
	if err != nil || !strings.HasPrefix(string(answer), "HTTP/1.1 400 ") || !strings.Contains(string(answer), "-32700") {
		t.Errorf("%v, %s", err, answer)
	}
}

// Two assistants that ask for the same have a reading each, whoever is served in between.
func TestPartsOfSeveralAssistants(t *testing.T) {
	w := newWebsite(t)
	c := byAddress(t, server(here(), nil))
	first, _ := c.call("scrape", object{"url": w.URL + "/long"})
	second, _ := c.call("scrape", object{"url": w.URL + "/long"})
	for says, text := range map[string]string{"Reading 1\n": first, "Reading 2\n": second} {
		whole := quoted(t, text)
		for part := next(text); part != ""; part = next(text) {
			var wrong bool
			if text, wrong = c.call("scrape", object{"url": w.URL + "/long", "part": part}); wrong {
				t.Fatal(text)
			}
			whole = append(whole, quoted(t, text)...)
		}
		if got := strings.Join(whole, "\n\n"); got != says+"\n"+long {
			t.Errorf("the parts together are not one reading: %.40q, %d bytes of %d", got, len(got), len(long))
		}
	}
	// A server that was started again says that it holds nothing.
	again := byAddress(t, server(here(), nil))
	if text, wrong := again.call("scrape", object{"url": w.URL + "/long", "part": next(first)}); !wrong || !strings.Contains(text, "scrape without part reads anew") {
		t.Errorf("%s", text)
	}
}

func TestAClientThatLeaves(t *testing.T) {
	w := newWebsite(t)
	c := byAddress(t, server(here(), nil))
	for _, tool := range []string{"scrape", "crawl"} {
		ctx, leave := context.WithCancel(t.Context())
		gone := make(chan error, 1)
		go func() {
			text, headers := current("tools/call", `"name":"`+tool+`","arguments":{"url":"`+w.URL+`/slow"}`)
			_, _, err := c.post(ctx, text, append(headers, "Mcp-Name", tool)...)
			gone <- err
		}()
		<-w.waiting
		leave()
		if err := <-gone; !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		select {
		case <-w.left:
		case <-time.After(10 * time.Second):
			t.Fatalf("%s goes on for a client that has left", tool)
		}
	}
}

func TestPlacesByAddress(t *testing.T) {
	w := newWebsite(t)
	s := server(here(), nil)
	taken, full := 0, false
	var mu sync.Mutex
	s.Place = func() (func(), error) {
		mu.Lock()
		defer mu.Unlock()
		if full {
			return nil, errors.New("as many as it can")
		}
		taken++
		return func() {
			mu.Lock()
			defer mu.Unlock()
			taken--
		}, nil
	}
	c := byAddress(t, s)
	c.call("scrape", object{"url": w.URL + "/a"})
	mu.Lock()
	full = true
	mu.Unlock()
	if text, wrong := c.call("scrape", object{"url": w.URL + "/a"}); !wrong || !strings.HasPrefix(text, "busy: ") {
		t.Errorf("a call more than there is room for: %s", text)
	}
	// What reads nothing is answered all the same, or a client could not connect.
	text, headers := current("tools/list", "")
	if status, _ := c.ask(text, headers...); status != http.StatusOK {
		t.Errorf("the list of tools: %d", status)
	}
	s.Close() // waits for the calls
	if mu.Lock(); taken != 0 {
		t.Errorf("%d places were not given back", taken)
	}
	mu.Unlock()
}

// A client that never reads its answers is left, so that they do not stay in the way.
func TestAnswersNobodyTakes(t *testing.T) {
	s := server(here(), nil)
	s.taking = 100 * time.Millisecond
	h := httptest.NewUnstartedServer(s.Handler())
	h.Config.ErrorLog = log.New(io.Discard, "", 0)
	left := make(chan struct{})
	h.Config.ConnState = func(c net.Conn, now http.ConnState) {
		switch now {
		case http.StateNew:
			c.(*net.TCPConn).SetWriteBuffer(4 << 10)
		case http.StateClosed:
			close(left)
		}
	}
	h.Start()
	defer s.Close()
	defer h.Close()
	c, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", h.Listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.(*net.TCPConn).SetReadBuffer(4 << 10)
	text, _ := current("tools/list", "")
	// More than any system holds for a connection with buffers this small, about 1 MB.
	go func() {
		for range 200 {
			fmt.Fprintf(c, "POST / HTTP/1.1\r\nHost: webb\r\nMCP-Protocol-Version: 2026-07-28\r\nMcp-Method: tools/list\r\nContent-Length: %d\r\n\r\n%s", len(text), text)
		}
	}()
	select {
	case <-left:
	case <-time.After(20 * time.Second):
		t.Error("the server waits for a client that does not read")
	}
}

// A slip is a mistake in webb that the first page meets.
type slip struct {
	site.Reader
	made atomic.Bool
}

func (r *slip) Read(ctx context.Context, at string, o scrape.Options) (*scrape.Page, error) {
	if r.made.CompareAndSwap(false, true) {
		panic("a mistake")
	}
	return r.Reader.Read(ctx, at, o)
}

// A mistake ends the call that meets it, and neither webb nor another call.
func TestAMistakeEndsWithItsCall(t *testing.T) {
	w := newWebsite(t)
	for _, tool := range []string{"scrape", "crawl"} {
		for way, ask := range map[string]func(*Server) func(string, object) (string, bool){
			"over HTTP":           func(s *Server) func(string, object) (string, bool) { return byAddress(t, s).call },
			"over standard input": func(s *Server) func(string, object) (string, bool) { return serve(t, s).call },
		} {
			s := server(here(), nil)
			s.atOnce, s.Crawler.Reader, s.Crawls.Reader = 1, &slip{Reader: s.Crawler.Reader}, &slip{Reader: s.Crawls.Reader}
			call := ask(s)
			if text, _ := call(tool, object{"url": w.URL + "/a"}); !strings.Contains(text, "internal: webb failed") || !strings.Contains(text, "a mistake") {
				t.Errorf("%s %s: %s", tool, way, text)
			}
			if text, wrong := call(tool, object{"url": w.URL + "/a"}); wrong || !strings.Contains(text, "title: Page A") {
				t.Errorf("%s %s after it: %s", tool, way, text)
			}
		}
	}
}

func TestTheEndByAddress(t *testing.T) {
	w := newWebsite(t)
	s := server(here(), nil)
	s.patience = 50 * time.Millisecond
	c := byAddress(t, s)
	arguments := object{"url": w.URL + "/slow"}
	for len(w.waiting) == 0 {
		text, _ := c.call("crawl", arguments)
		arguments["part"] = next(text)
	}
	s.Close()
	if len(w.left) == 0 {
		select {
		case <-w.left:
		case <-time.After(10 * time.Second):
			t.Error("a crawl goes on after its server ended")
		}
	}
	text, headers := current("tools/list", "")
	if resp, _, err := c.post(t.Context(), text, headers...); err != nil || resp.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("a server that has ended: %v, %v", resp, err)
	}
}

func TestManyAssistantsAtOnce(t *testing.T) {
	w := newWebsite(t)
	c := byAddress(t, server(here(), nil))
	var all sync.WaitGroup
	for i := range 8 {
		all.Go(func() {
			text, wrong := c.call("scrape", object{"url": w.URL + "/long"})
			for part := next(text); part != "" && !wrong; part = next(text) {
				text, wrong = c.call("scrape", object{"url": w.URL + "/long", "part": part})
			}
			if wrong {
				t.Errorf("a long page: %s", text)
			}
			arguments := object{"url": w.URL + "/big/", "limit": 20 + i}
			text, wrong = c.call("crawl", arguments)
			for part := next(text); part != "" && !wrong; part = next(text) {
				arguments["part"] = part
				text, wrong = c.call("crawl", arguments)
			}
			if wrong || !strings.Contains(text, fmt.Sprintf("%d pages were read", 20+i)) {
				t.Errorf("a crawl: %.400s", text)
			}
		})
	}
	all.Wait()
}
