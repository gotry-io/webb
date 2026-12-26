package api

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"time"
)

// feedPath is the one route that a feed reader logs in to, by the way readers know.
const feedPath = "/v1/changes.atom"

// feed sends what people are told of as an Atom feed.
func (s *Server) feed(w http.ResponseWriter, r *http.Request) error {
	monitor, err := s.whose(r)
	if err != nil {
		return err
	}
	text, err := s.Monitors.Feed(r.Context(), monitor)
	if err != nil {
		return err
	}
	h := w.Header()
	h.Set("Content-Type", "application/atom+xml; charset=utf-8")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Cache-Control", "private, no-cache")
	h.Set("ETag", fmt.Sprintf(`"%x"`, sha256.Sum256(text)))
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(text))
	return nil
}
