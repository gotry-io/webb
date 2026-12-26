// Package mcp gives AI assistants webb as a tool, over the Model Context Protocol
// (docs/design/mcp.md). This file holds the protocol, and tools.go what webb does.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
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
	revision  = "2026-07-28"
	maxLine   = 4 << 20
	maxAtOnce = 100 // calls under way
)

// handshakes are the revisions that begin with one, the latest first.
var handshakes = []string{"2025-11-25", "2025-06-18", "2024-11-05"}

// The protocol's error codes: JSON-RPC's own, and that of an unknown version.
const (
	notJSON        = -32700
	notARequest    = -32600
	unknownMethod  = -32601
	invalidParams  = -32602
	unknownVersion = -32022
)

// A Server answers one assistant.
type Server struct {
	Crawler  site.Crawler
	Monitors *client.Client // the server whose monitors it has, nil for none
	Version  string         // webb's
	Log      *slog.Logger

	patience time.Duration // how long a crawl's call waits for its part, waitForPart when 0

	ctx       context.Context // ends with Serve
	busy      sync.WaitGroup  // the calls and crawls under way
	held      shelf
	handshake bool // the client began with one

	told  <-chan struct{} // closed when webb is told to stop
	lines chan []byte     // to the client

	mu       sync.Mutex
	underWay map[string]context.CancelFunc // by the request's id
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

// Serve answers the messages on in until it ends or ctx does. What is under way then is
// ended. A read of in may outlast it, for nothing can end one, and so may a write to a client
// that does not read, when ctx ends.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	s.told, s.lines, s.underWay = ctx.Done(), make(chan []byte), map[string]context.CancelFunc{}
	ctx, cancel := context.WithCancel(ctx)
	s.ctx = ctx
	written := make(chan struct{})
	go func() {
		defer close(written)
		for line := range s.lines {
			out.Write(line) // the client is gone when it fails, and so will be the input
		}
	}()
	defer func() {
		cancel()
		s.busy.Wait()
		close(s.lines)
		select {
		case <-written:
		case <-s.told:
		}
	}()

	lines, ended := make(chan []byte), make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(in)
		scanner.Buffer(nil, maxLine)
		for scanner.Scan() {
			select {
			case lines <- bytes.Clone(scanner.Bytes()):
			case <-ctx.Done():
				return
			}
		}
		ended <- scanner.Err()
	}()
	for {
		select {
		case line := <-lines:
			s.take(line)
		case err := <-ended:
			if errors.Is(err, bufio.ErrTooLong) {
				return fmt.Errorf("the client sent a message of more than %d MB", maxLine>>20)
			}
			return err
		case <-ctx.Done():
			return nil
		}
	}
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

// take takes one line, and begins to answer it.
func (s *Server) take(line []byte) {
	if len(bytes.TrimSpace(line)) == 0 {
		return
	}
	if !jsontext.Value(line).IsValid() {
		s.send(reply{Error: &mistake{Code: notJSON, Message: "the message is not JSON"}})
		return
	}
	var m message
	var p params
	err := json.Unmarshal(line, &m)
	if err != nil || m.Version != "2.0" || (m.Method == "" && m.Result == nil && m.Error == nil) {
		s.send(reply{Error: &mistake{Code: notARequest, Message: "the message is not one of JSON-RPC 2.0"}})
		return
	}
	if m.Params != nil {
		err = json.Unmarshal(m.Params, &p)
	}
	switch {
	case m.Method == "": // an answer, and webb asks nothing
	case m.ID == nil:
		if m.Method == "notifications/cancelled" {
			s.cancel(string(p.Cancelled))
		}
	case err != nil:
		s.send(reply{ID: m.ID, Error: &mistake{Code: invalidParams, Message: "the params are not those of " + m.Method}})
	default:
		if wrong := s.answer(m, p); wrong != nil {
			s.send(reply{ID: m.ID, Error: wrong})
		}
	}
}

// answer answers a request, or returns why it does not.
func (s *Server) answer(m message, p params) *mistake {
	switch {
	case m.Method == "initialize":
		s.handshake = true
		agreed := p.Version
		if !slices.Contains(handshakes, agreed) {
			agreed = handshakes[0]
		}
		s.complete(m.ID, map[string]any{"protocolVersion": agreed, "capabilities": capabilities, "serverInfo": s.who(), "instructions": s.instructions()})
		return nil
	case m.Method == "ping" && p.Meta.Version == "":
		s.send(reply{ID: m.ID, Result: struct{}{}})
		return nil
	case p.Meta.Version == "" && s.handshake:
	case p.Meta.Version == "" || p.Meta.Capabilities == nil:
		return &mistake{Code: invalidParams, Message: "the request does not name its protocol version and the client's capabilities in _meta, and there was no initialize"}
	case p.Meta.Version != revision:
		return &mistake{Code: unknownVersion, Message: "webb does not have this version of the protocol", Data: map[string]any{"supported": []string{revision}, "requested": p.Meta.Version}}
	}
	// The tools and the instructions stay what they are while webb runs.
	const hour = 3_600_000
	tools := s.tools()
	switch m.Method {
	case "server/discover":
		s.complete(m.ID, map[string]any{"supportedVersions": []string{revision}, "capabilities": capabilities, "instructions": s.instructions(), "ttlMs": hour, "cacheScope": "public"})
	case "tools/list":
		s.complete(m.ID, map[string]any{"tools": tools, "ttlMs": hour, "cacheScope": "public"})
	case "tools/call":
		at := slices.IndexFunc(tools, func(t tool) bool { return t.Name == p.Name })
		if at < 0 {
			return &mistake{Code: invalidParams, Message: fmt.Sprintf("webb has no tool %q", p.Name)}
		}
		s.begin(m.ID, tools[at], p)
	default:
		return &mistake{Code: unknownMethod, Message: fmt.Sprintf("webb does not have the method %q", m.Method)}
	}
	return nil
}

var capabilities = map[string]any{"tools": struct{}{}}

func (s *Server) who() any { return map[string]string{"name": "webb", "version": s.Version} }

// complete answers a request with a result.
func (s *Server) complete(id jsontext.Value, result map[string]any) {
	result["resultType"] = "complete"
	result["_meta"] = map[string]any{"io.modelcontextprotocol/serverInfo": s.who()}
	s.send(reply{ID: id, Result: result})
}

// A block is a part of a tool's result: a text, or an image in base64.
type block struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitzero"`
	Data     string `json:"data,omitzero"`
	MIMEType string `json:"mimeType,omitzero"`
}

// begin runs a tool beside the calls under way.
func (s *Server) begin(id jsontext.Value, t tool, p params) {
	ctx, cancel := context.WithCancel(s.ctx)
	s.mu.Lock()
	full := len(s.underWay) >= maxAtOnce
	if !full {
		s.underWay[string(id)] = cancel
	}
	s.mu.Unlock()
	if full {
		cancel()
		s.complete(id, map[string]any{"isError": true, "content": []block{{Type: "text", Text: "busy: webb does as much at a time as it can. Call again when other calls have ended."}}})
		return
	}
	told := 0
	c := &call{Server: s, tool: t, arguments: p.Arguments, tell: func(message string) {
		if told++; p.Meta.Progress != nil && ctx.Err() == nil {
			s.send(reply{Method: "notifications/progress", Params: map[string]any{"progressToken": p.Meta.Progress, "progress": told, "message": message}})
		}
	}}
	s.busy.Go(func() {
		content, err := t.run(ctx, c)
		result := map[string]any{"content": content}
		if err != nil {
			if failure.Of(err) == nil && ctx.Err() == nil {
				s.Log.Error("a call failed", "tool", t.Name, "error", err)
			}
			result = map[string]any{"isError": true, "content": []block{{Type: "text", Text: t.sorry(c, err)}}}
		}
		s.mu.Lock()
		delete(s.underWay, string(id))
		cancelled := ctx.Err() != nil
		s.mu.Unlock()
		cancel()
		if !cancelled {
			s.complete(id, result)
		}
	})
}

// cancel ends a call that nobody waits for.
func (s *Server) cancel(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if end := s.underWay[id]; end != nil {
		end()
	}
}

// send has one message written, on a line of its own.
func (s *Server) send(r reply) {
	r.Version = "2.0"
	// What pages hold need not be sound text, and is made so.
	line, err := json.Marshal(r, jsontext.AllowInvalidUTF8(true), json.Deterministic(true))
	if err != nil {
		s.Log.Error("writing a message failed", "error", err)
		return
	}
	select {
	case s.lines <- append(line, '\n'):
	case <-s.told:
	}
}
