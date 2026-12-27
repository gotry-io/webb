package mcp

import (
	"cmp"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

// waitForClient is how long a client may take to read an answer.
const waitForClient = time.Minute

// Handler returns what answers assistants at an address, until Close: each message is a
// POST, and its answer one JSON object (docs/design/mcp.md, Its form). Who may ask, and
// how much, is for whoever serves it to decide.
func (s *Server) Handler() http.Handler {
	s.end = s.begin(context.Background())
	return http.HandlerFunc(s.post)
}

// Close ends the calls and the crawls under way.
func (s *Server) Close() { s.end() }

func (s *Server) post(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "webb answers an assistant's messages here, each a POST", http.StatusMethodNotAllowed)
		return
	}
	if !s.enter() {
		http.Error(w, "webb stops", http.StatusServiceUnavailable)
		return
	}
	defer s.busy.Done()
	text, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxMessage))
	if _, large := errors.AsType[*http.MaxBytesError](err); large {
		s.write(w, http.StatusRequestEntityTooLarge, reply{Error: &mistake{Code: notARequest, Message: fmt.Sprintf("the message is larger than %d MB", maxMessage>>20)}})
		return
	}
	m, wrong := read(text)
	if err != nil {
		wrong = &mistake{Code: notJSON, Message: "the message did not come whole"}
	}
	if wrong != nil {
		s.write(w, http.StatusBadRequest, reply{Error: wrong})
		return
	}
	if !m.asks() {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	p, wrong := m.params()
	if wrong == nil {
		wrong = speaks(r.Header, m, p)
	}
	var result map[string]any
	var t tool
	switch {
	case wrong != nil:
	case m.Method != "tools/call":
		result, wrong = s.answer(m, p)
	default:
		if t, wrong = s.tool(p); wrong != nil {
			break
		}
		done, err := s.Place()
		if err != nil {
			result = s.complete(refused(busy))
			break
		}
		defer done() // once the answer is written, for until then it takes room
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		defer context.AfterFunc(s.ctx, cancel)()
		result = s.run(ctx, t, p, func(string) {})
	}
	if r.Context().Err() != nil {
		return // nobody waits for the answer
	}
	status := http.StatusOK
	if wrong != nil {
		status = statusOf(wrong, r.Header.Get(versionHeader) == revision || p.Meta.Version != "")
	}
	s.write(w, status, reply{ID: m.ID, Result: result, Error: wrong})
}

// enter counts a message among what Close waits for, unless the server has ended.
func (s *Server) enter() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil {
		return false
	}
	s.busy.Add(1)
	return true
}

// The headers that repeat what a request says.
const (
	versionHeader = "MCP-Protocol-Version"
	methodHeader  = "Mcp-Method"
	nameHeader    = "Mcp-Name"
)

// speaks returns what is wrong with the revision a request is in, and with its headers. A
// request in none is of a revision with a handshake: whether that came is not known here,
// since nothing is held of a client.
func speaks(h http.Header, m message, p params) *mistake {
	header := h.Get(versionHeader)
	if p.Meta.Version == "" && header != revision {
		if header == "" || slices.Contains(handshakes, header) {
			return nil
		}
		return unknown(header)
	}
	if p.Meta.Version != "" && header != p.Meta.Version {
		return &mistake{Code: headerMismatch, Message: "the header " + versionHeader + " does not say the version that the message does"}
	}
	if wrong := p.current(); wrong != nil {
		return wrong
	}
	name, named := h.Get(nameHeader), m.Method == "tools/call"
	if coded, ok := strings.CutPrefix(name, "=?base64?"); ok {
		text, _ := base64.StdEncoding.DecodeString(strings.TrimSuffix(coded, "?="))
		name = string(text)
	}
	switch {
	case h.Get(methodHeader) != m.Method:
		return &mistake{Code: headerMismatch, Message: "the header " + methodHeader + " does not say the method that the message does"}
	case named && name != p.Name:
		return &mistake{Code: headerMismatch, Message: "the header " + nameHeader + " does not say the tool that the message does"}
	}
	return nil
}

// statusOf is the status an error of the protocol is answered with. Clients of the
// revisions with a handshake take any but 200 for a connection that failed.
func statusOf(wrong *mistake, current bool) int {
	switch {
	case wrong.Code == unknownVersion:
		return http.StatusBadRequest
	case !current:
		return http.StatusOK
	case wrong.Code == unknownMethod:
		return http.StatusNotFound
	}
	return http.StatusBadRequest
}

func (s *Server) write(w http.ResponseWriter, status int, r reply) {
	text, err := r.text()
	if err != nil {
		s.Log.Error("writing a message failed", "error", err)
		http.Error(w, "webb failed; its log says why", http.StatusInternalServerError)
		return
	}
	http.NewResponseController(w).SetWriteDeadline(s.Crawler.Client.Clock().Now().Add(cmp.Or(s.taking, waitForClient)))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	w.Write(text) // the client is gone when it fails
}
