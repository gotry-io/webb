package client

import (
	"bytes"
	"context"
	"net/http"

	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/fetch"
)

// Within returns a Client of the server it runs in, whose API a handler answers. It needs
// no connection and no token.
func Within(api http.Handler, now clock.Clock) *Client {
	c, _ := New(Options{Server: Default, Clock: now})
	c.within, c.post = true, func(ctx context.Context, p fetch.Post) (*fetch.Response, error) {
		ctx, cancel := context.WithTimeout(ctx, p.Timeout)
		defer cancel()
		r, err := http.NewRequestWithContext(ctx, p.Method, p.URL.String(), bytes.NewReader(p.Body))
		if err != nil {
			return nil, err
		}
		r.Header = p.Header
		w := &answer{header: http.Header{}}
		api.ServeHTTP(w, r)
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		w.WriteHeader(http.StatusOK) // when nothing was written
		return &fetch.Response{URL: p.URL.String(), Status: w.status, Type: w.header.Get("Content-Type"), Header: w.header, Body: w.body.Bytes(), At: now.Now()}, nil
	}
	return c
}

// An answer is what a handler writes.
type answer struct {
	header http.Header
	status int
	body   bytes.Buffer
}

func (a *answer) Header() http.Header { return a.header }

func (a *answer) WriteHeader(status int) {
	if a.status == 0 {
		a.status = status
	}
}

func (a *answer) Write(p []byte) (int, error) {
	a.WriteHeader(http.StatusOK)
	return a.body.Write(p)
}
