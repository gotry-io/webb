package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"errors"
	"fmt"
	"io"
	"sync"
)

// A conversation is one with an assistant's program over standard input and output, each
// message on a line of its own.
type conversation struct {
	*Server
	told      <-chan struct{} // closed when webb is told to stop
	lines     chan []byte     // to the client
	handshake bool            // the client began with one

	mu       sync.Mutex
	underWay map[string]context.CancelFunc // by the request's id
}

// Serve answers the messages on in until it ends or ctx does. What is under way then is
// ended. A read of in may outlast it, for nothing can end one, and so may a write to a client
// that does not read, when ctx ends.
func (s *Server) Serve(ctx context.Context, in io.Reader, out io.Writer) error {
	c := &conversation{Server: s, told: ctx.Done(), lines: make(chan []byte), underWay: map[string]context.CancelFunc{}}
	end := s.begin(ctx)
	written := make(chan struct{})
	go func() {
		defer close(written)
		for line := range c.lines {
			out.Write(line) // the client is gone when it fails, and so will be the input
		}
	}()
	defer func() {
		end()
		close(c.lines)
		select {
		case <-written:
		case <-c.told:
		}
	}()

	lines, ended := make(chan []byte), make(chan error, 1)
	go func() {
		scanner := bufio.NewScanner(in)
		scanner.Buffer(nil, maxMessage)
		for scanner.Scan() {
			select {
			case lines <- bytes.Clone(scanner.Bytes()):
			case <-s.ctx.Done():
				return
			}
		}
		ended <- scanner.Err()
	}()
	for {
		select {
		case line := <-lines:
			c.take(line)
		case err := <-ended:
			if errors.Is(err, bufio.ErrTooLong) {
				return fmt.Errorf("the client sent a message of more than %d MB", maxMessage>>20)
			}
			return err
		case <-ctx.Done():
			return nil
		}
	}
}

// take takes one line, and begins to answer it.
func (c *conversation) take(line []byte) {
	if len(bytes.TrimSpace(line)) == 0 {
		return
	}
	m, wrong := read(line)
	if wrong != nil {
		c.send(reply{Error: wrong})
		return
	}
	p, wrong := m.params()
	if !m.asks() {
		if m.Method == "notifications/cancelled" {
			c.cancel(string(p.Cancelled))
		}
		return
	}
	if wrong == nil {
		wrong = c.speaks(m, p)
	}
	var result map[string]any
	switch {
	case wrong != nil:
	case m.Method == "tools/call":
		if wrong = c.start(m.ID, p); wrong == nil {
			return
		}
	default:
		result, wrong = c.answer(m, p)
	}
	c.send(reply{ID: m.ID, Result: result, Error: wrong})
}

// speaks returns what is wrong with the revision a request is in: it names the one webb
// has, or a handshake came before it.
func (c *conversation) speaks(m message, p params) *mistake {
	c.handshake = c.handshake || m.Method == "initialize"
	if p.Meta.Version == "" && (c.handshake || m.Method == "ping") {
		return nil
	}
	return p.current()
}

// start runs a tool beside the calls under way.
func (c *conversation) start(id jsontext.Value, p params) *mistake {
	t, wrong := c.tool(p)
	if wrong != nil {
		return wrong
	}
	done, err := c.Place()
	if err != nil {
		c.send(reply{ID: id, Result: c.complete(refused(busy))})
		return nil
	}
	ctx, cancel := context.WithCancel(c.ctx)
	c.mu.Lock()
	c.underWay[string(id)] = cancel
	c.mu.Unlock()
	told := 0
	c.busy.Go(func() {
		defer done()
		result := c.run(ctx, t, p, func(message string) {
			if told++; p.Meta.Progress != nil && ctx.Err() == nil {
				c.send(reply{Method: "notifications/progress", Params: map[string]any{"progressToken": p.Meta.Progress, "progress": told, "message": message}})
			}
		})
		c.mu.Lock()
		delete(c.underWay, string(id))
		cancelled := ctx.Err() != nil
		c.mu.Unlock()
		cancel()
		if !cancelled {
			c.send(reply{ID: id, Result: result})
		}
	})
	return nil
}

// cancel ends a call that nobody waits for.
func (c *conversation) cancel(id string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if end := c.underWay[id]; end != nil {
		end()
	}
}

// send has one message written, on a line of its own.
func (c *conversation) send(r reply) {
	line, err := r.text()
	if err != nil {
		c.Log.Error("writing a message failed", "error", err)
		return
	}
	select {
	case c.lines <- append(line, '\n'):
	case <-c.told:
	}
}
