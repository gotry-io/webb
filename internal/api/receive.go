package api

import (
	"context"
	"io"
	"net/http"
)

const (
	// A request of more than this takes one of a few places while it is being sent, so that
	// many that are sent slowly do not fill the memory.
	largeBody = 64 << 10
	maxLarge  = 8
)

// receive has a request's body come in as there is room.
func (s *Server) receive(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := &incoming{ReadCloser: r.Body, ctx: r.Context(), places: s.receiving, small: largeBody}
		defer b.arrived()
		r.Body = b
		next.ServeHTTP(w, r)
	})
}

// An incoming body takes a place once it is large, until all of it is here. What keeps one
// for long is ended by the server's time for a request.
type incoming struct {
	io.ReadCloser
	ctx    context.Context
	places chan struct{}
	small  int // what may still come without a place
	taken  bool
}

func (b *incoming) Read(p []byte) (int, error) {
	if b.small == 0 && !b.taken {
		select {
		case b.places <- struct{}{}:
			b.taken = true
		case <-b.ctx.Done():
			return 0, b.ctx.Err()
		}
	}
	if !b.taken {
		p = p[:min(len(p), b.small)]
	}
	n, err := b.ReadCloser.Read(p)
	if !b.taken {
		b.small -= n
	}
	if err != nil {
		b.arrived()
	}
	return n, err
}

func (b *incoming) arrived() {
	if b.taken {
		<-b.places
		b.taken, b.small = false, largeBody
	}
}
