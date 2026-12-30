// Package mcp gives AI assistants webb as a tool, over the Model Context Protocol
// (docs/design/mcp.md). This file holds the protocol, stdio.go and http.go the two ways it
// is spoken, and tools.go what webb does.
package mcp

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/gotry-io/webb/internal/client"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/site"
)

const (
	// revision is the one whose requests each name their version.
	revision   = "2026-07-28"
	maxMessage = 4 << 20
	maxAtOnce  = 100 // calls under way
)

// handshakes are the revisions that begin with one, the latest first.
var handshakes = []string{"2025-11-25", "2025-06-18", "2024-11-05"}

// The protocol's error codes: JSON-RPC's own, and those of an unknown version and of a
// header that says something else than its message.
const (
	notJSON        = -32700
	notARequest    = -32600
	unknownMethod  = -32601
	invalidParams  = -32602
	headerMismatch = -32020
	unknownVersion = -32022
)

// A Server answers one assistant over standard input and output (Serve), or any number of
// them at an address (Handler).
type Server struct {
	Crawler  site.Crawler   // reads the pages and maps that a call waits for
	Crawls   site.Crawler   // reads for crawls
	Monitors *client.Client // the server whose monitors it has, nil for none
	Version  string         // webb's
	Log      *slog.Logger
	// Place takes one of the places for calls under way, and returns what gives it back.
	// When nil, there are maxAtOnce.
	Place func() (done func(), err error)

	// Tests have them lower.
	atOnce   int           // calls under way, maxAtOnce when 0
	patience time.Duration // how long a crawl's call waits for its part, waitForPart when 0
	taking   time.Duration // how long a client may take to read an answer, waitForClient when 0

	ctx  context.Context // ends with the server
	end  func()
	mu   sync.Mutex     // held while ctx ends, and while a message is counted in busy
	busy sync.WaitGroup // the calls and crawls under way
	held shelf
}

// begin has the server hold readings, until end.
func (s *Server) begin(ctx context.Context) (end func()) {
	if s.Place == nil {
		places := make(chan struct{}, cmp.Or(s.atOnce, maxAtOnce))
		s.Place = func() (func(), error) {
			select {
			case places <- struct{}{}:
				return func() { <-places }, nil
			default:
				return nil, errBusy
			}
		}
	}
	ctx, stop := context.WithCancel(ctx)
	s.ctx = ctx
	clock := s.Crawler.Client.Clock()
	s.busy.Go(func() {
		for clock.Sleep(ctx, keptFor/10) == nil {
			s.held.tidy(clock.Now())
		}
	})
	return func() {
		s.mu.Lock()
		stop()
		s.mu.Unlock()
		s.busy.Wait()
	}
}

// A message is what a client sends. An id is a string or a number, kept as it came.
type message struct {
	Version string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id"`
	Method  string         `json:"method"`
	Params  jsontext.Value `json:"params"`
	Result  jsontext.Value `json:"result"`
	Error   jsontext.Value `json:"error"`
}

// params are those of every method webb has.
type params struct {
	Meta struct {
		Progress     jsontext.Value `json:"progressToken"`
		Version      string         `json:"io.modelcontextprotocol/protocolVersion"`
		Capabilities jsontext.Value `json:"io.modelcontextprotocol/clientCapabilities"`
	} `json:"_meta"`
	Version   string         `json:"protocolVersion"` // of initialize
	Name      string         `json:"name"`            // of tools/call
	Arguments jsontext.Value `json:"arguments"`
	Cancelled jsontext.Value `json:"requestId"` // of notifications/cancelled
}

// A mistake is a request that is answered with an error of the protocol.
type mistake struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitzero"`
}

// A reply is a request's answer, or a notification.
type reply struct {
	Version string         `json:"jsonrpc"`
	ID      jsontext.Value `json:"id,omitzero"`
	Method  string         `json:"method,omitzero"`
	Params  any            `json:"params,omitzero"`
	Result  any            `json:"result,omitzero"`
	Error   *mistake       `json:"error,omitzero"`
}

// text is a reply as it is sent. What pages hold need not be sound text, and is made so.
func (r reply) text() ([]byte, error) {
	r.Version = "2.0"
	return json.Marshal(r, jsontext.AllowInvalidUTF8(true), json.Deterministic(true))
}

// read reads a message, or says why it is none.
func read(text []byte) (message, *mistake) {
	if !jsontext.Value(text).IsValid() {
		return message{}, &mistake{Code: notJSON, Message: "the message is not JSON"}
	}
	var m message
	if err := json.Unmarshal(text, &m); err != nil || m.Version != "2.0" || (m.Method == "" && m.Result == nil && m.Error == nil) {
		return message{}, &mistake{Code: notARequest, Message: "the message is not one of JSON-RPC 2.0"}
	}
	return m, nil
}

// asks reports whether a message is a request. Others are not answered: notifications, and
// answers, for webb asks nothing.
func (m message) asks() bool { return m.Method != "" && m.ID != nil }

func (m message) params() (params, *mistake) {
	var p params
	if m.Params != nil && json.Unmarshal(m.Params, &p) != nil {
		return p, &mistake{Code: invalidParams, Message: "the params are not those of " + m.Method}
	}
	return p, nil
}

// current returns what is wrong with a request that has to name the revision it is in.
func (p params) current() *mistake {
	switch {
	case p.Meta.Version == "" || p.Meta.Capabilities == nil:
		return &mistake{Code: invalidParams, Message: "the request does not name its protocol version and the client's capabilities in _meta, and there was no initialize"}
	case p.Meta.Version != revision:
		return unknown(p.Meta.Version)
	}
	return nil
}

// unknown is what is wrong with a revision webb does not have.
func unknown(version string) *mistake {
	return &mistake{Code: unknownVersion, Message: "webb does not have this version of the protocol", Data: map[string]any{"supported": []string{revision}, "requested": version}}
}

// tools are those an assistant has: for monitors only with a server.
func (s *Server) tools() []tool {
	if s.Monitors == nil {
		return pageTools
	}
	return slices.Concat(pageTools, monitorTools)
}

func (s *Server) instructions() string {
	if s.Monitors == nil {
		return instructions + unwatched
	}
	return instructions + watching
}

// answer answers a request that is not a call of a tool.
func (s *Server) answer(m message, p params) (map[string]any, *mistake) {
	// The tools and the instructions stay what they are while webb runs.
	const hour = 3_600_000
	switch {
	case m.Method == "initialize":
		agreed := p.Version
		if !slices.Contains(handshakes, agreed) {
			agreed = handshakes[0]
		}
		return s.complete(map[string]any{"protocolVersion": agreed, "capabilities": capabilities, "serverInfo": s.who(), "instructions": s.instructions()}), nil
	case m.Method == "ping" && p.Meta.Version == "":
		return map[string]any{}, nil
	case m.Method == "server/discover":
		return s.complete(map[string]any{"supportedVersions": []string{revision}, "capabilities": capabilities, "instructions": s.instructions(), "ttlMs": hour, "cacheScope": "public"}), nil
	case m.Method == "tools/list":
		return s.complete(map[string]any{"tools": s.tools(), "ttlMs": hour, "cacheScope": "public"}), nil
	}
	return nil, &mistake{Code: unknownMethod, Message: fmt.Sprintf("webb does not have the method %q", m.Method)}
}

// tool is the one a call is for.
func (s *Server) tool(p params) (tool, *mistake) {
	tools := s.tools()
	at := slices.IndexFunc(tools, func(t tool) bool { return t.Name == p.Name })
	if at < 0 {
		return tool{}, &mistake{Code: invalidParams, Message: fmt.Sprintf("webb has no tool %q", p.Name)}
	}
	return tools[at], nil
}

var capabilities = map[string]any{"tools": struct{}{}}

func (s *Server) who() any { return map[string]string{"name": "webb", "version": s.Version} }

// complete is a result with what the protocol wants beside it.
func (s *Server) complete(result map[string]any) map[string]any {
	result["resultType"] = "complete"
	result["_meta"] = map[string]any{"io.modelcontextprotocol/serverInfo": s.who()}
	return result
}

// A block is a part of a tool's result: a text, or an image in base64.
type block struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitzero"`
	Data     string `json:"data,omitzero"`
	MIMEType string `json:"mimeType,omitzero"`
}

// errBusy is why something is not begun: webb has as much under way as it takes.
var errBusy = errors.New("busy")

const busy = "busy: webb does as much at a time as it can. Call again when other calls have ended."

// refused is the result of a call that brought nothing, and says why.
func refused(why string) map[string]any {
	return map[string]any{"isError": true, "content": []block{{Type: "text", Text: why}}}
}

// made is what the tool gives. A mistake in webb ends with the call that meets it.
func (c *call) made(ctx context.Context) (content []block, err error) {
	defer broken(&err)
	return c.tool.run(ctx, c)
}

// broken is deferred where a mistake is to be a failure.
func broken(err *error) {
	if p := recover(); p != nil {
		*err = failure.New(failure.Internal, "webb failed on this call: %s", failure.Said(fmt.Sprint(p)))
	}
}

// run runs a tool and returns its result. tell is told how far it is.
func (s *Server) run(ctx context.Context, t tool, p params, tell func(string)) map[string]any {
	c := &call{Server: s, tool: t, arguments: p.Arguments, tell: tell}
	content, err := c.made(ctx)
	switch {
	case err == nil:
		return s.complete(map[string]any{"content": content})
	case errors.Is(err, errBusy):
		return s.complete(refused(busy))
	case failure.Of(err) == nil && ctx.Err() == nil:
		s.Log.Error("a call failed", "tool", t.Name, "error", err)
	}
	return s.complete(refused(t.sorry(c, err)))
}
