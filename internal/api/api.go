// Package api answers webb's HTTP API (docs/design/api.md).
package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/crawls"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/store"
	"github.com/gotry-io/webb/internal/wire"
)

const (
	maxBody   = 4 << 20
	maxAnswer = 10 << 20 // of a crawl's pages in one answer
	maxCrawls = 100      // in one answer
	maxAtOnce = 100      // pages and maps being read for requests
)

// The codes of what is wrong with a request beside a page's failures.
const (
	unauthorized failure.Code = "unauthorized"
	forbidden    failure.Code = "forbidden"
	unknownRoute failure.Code = "unknown_route"
	unknownCrawl failure.Code = "unknown_crawl"
	ended        failure.Code = "ended"
	busy         failure.Code = "busy"
)

// A Server answers the API.
type Server struct {
	Crawler site.Crawler
	Crawls  *crawls.Runner
	Store   *store.Store
	Token   string // empty when the server is reached from this machine only
	Log     *slog.Logger

	slots chan struct{}
}

// A route is one operation. An error it returns is answered.
type route struct {
	pattern string
	answer  func(w http.ResponseWriter, r *http.Request) error
}

func (s *Server) routes() []route {
	return []route{
		{"POST /v1/scrape", s.scrape},
		{"POST /v1/map", s.mapSite},
		{"POST /v1/crawls", s.start},
		{"GET /v1/crawls", s.list},
		{"GET /v1/crawls/{id}", s.crawl},
		{"GET /v1/crawls/{id}/pages", s.pages},
		{"POST /v1/crawls/{id}/cancel", s.cancel},
	}
}

// Handler returns what answers the API's requests.
func (s *Server) Handler() http.Handler {
	s.slots = make(chan struct{}, maxAtOnce)
	mux := http.NewServeMux()
	var has []string
	for _, r := range s.routes() {
		has = append(has, r.pattern)
		mux.HandleFunc(r.pattern, func(w http.ResponseWriter, req *http.Request) {
			if err := r.answer(w, req); err != nil {
				s.fail(w, req, err)
			}
		})
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		refuse(w, http.StatusNotFound, unknownRoute, fmt.Sprintf("webb has no %s %s; it has %s", r.Method, r.URL.Path, strings.Join(has, ", ")))
	})
	foreign := http.NewCrossOriginProtection()
	foreign.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		refuse(w, http.StatusForbidden, forbidden, "requests from other sites' pages are not answered")
	}))
	known := s.known(foreign.Handler(mux))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			send(w, http.StatusOK, map[string]string{"status": "ok"})
			return
		}
		known.ServeHTTP(w, r)
	})
}

// known lets a request through that has the token, or that asks for this machine by its
// own name when there is no token: a page in this machine's browser may have led it here
// by a name of its own.
func (s *Server) known(next http.Handler) http.Handler {
	token := sha256.Sum256([]byte(s.Token))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Token == "" {
			if !Loopback(r.Host) {
				refuse(w, http.StatusForbidden, forbidden, "without a token, the server answers to localhost only")
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		scheme, given, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		sum := sha256.Sum256([]byte(strings.TrimSpace(given)))
		if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(sum[:], token[:]) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			refuse(w, http.StatusUnauthorized, unauthorized, "the token is missing or wrong; send it as Authorization: Bearer <token>")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Loopback reports whether a host, with or without a port, is this machine by its own
// name.
func Loopback(host string) bool {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(host, "[]"), "."))
	if a, err := netip.ParseAddr(host); err == nil {
		return a.Unmap().IsLoopback()
	}
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

func send(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	e.Encode(body) // the client is gone when it fails
}

// A refusal is the answer to a request that failed.
type refusal struct {
	Error *failure.Error `json:"error"`
}

func refuse(w http.ResponseWriter, status int, code failure.Code, message string) {
	send(w, status, refusal{&failure.Error{Code: code, Message: message}})
}

// fail answers a request with what went wrong.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	f := failure.Of(err)
	switch {
	case r.Context().Err() != nil:
		// Nobody waits for the answer.
	case errors.Is(err, store.ErrNotFound):
		refuse(w, http.StatusNotFound, unknownCrawl, "there is no such crawl; one is kept for 24 hours after it ended")
	case errors.Is(err, crawls.ErrEnded):
		refuse(w, http.StatusConflict, ended, err.Error())
	case errors.Is(err, crawls.ErrTooMany), errors.Is(err, errBusy):
		w.Header().Set("Retry-After", "10")
		refuse(w, http.StatusTooManyRequests, busy, err.Error())
	case f == nil:
		s.Log.Error("answering a request failed", "route", r.Pattern, "error", err)
		refuse(w, http.StatusInternalServerError, failure.Internal, "webb failed; its log says why")
	default:
		status := http.StatusUnprocessableEntity
		switch f.Code {
		case failure.InvalidRequest, failure.AddressNotAllowed:
			status = http.StatusBadRequest
		case failure.Internal:
			s.Log.Error("reading a page failed", "route", r.Pattern, "error", f.Message)
			status = http.StatusInternalServerError
		}
		send(w, status, refusal{f})
	}
}

// body is a request's.
func body(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	text, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if _, large := errors.AsType[*http.MaxBytesError](err); large {
		return nil, failure.New(failure.InvalidRequest, "the request is larger than %d MB", maxBody>>20)
	}
	if err != nil {
		return nil, failure.New(failure.InvalidRequest, "the request did not come whole")
	}
	return text, nil
}

var errBusy = errors.New("the server is reading as many pages as it can")

// atOnce takes one of the places for pages being read, and returns what gives it back.
func (s *Server) atOnce() (func(), error) {
	select {
	case s.slots <- struct{}{}:
		return func() { <-s.slots }, nil
	default:
		return nil, errBusy
	}
}

// parse reads the address a request is about.
func parse(at string) (*url.URL, error) {
	if at == "" {
		return nil, failure.New(failure.InvalidRequest, "url: the request names no address")
	}
	return address.Parse(at)
}

func (s *Server) scrape(w http.ResponseWriter, r *http.Request) error {
	text, err := body(w, r)
	if err != nil {
		return err
	}
	q := struct {
		URL string `json:"url"`
		scrape.Options
	}{Options: scrape.Defaults()}
	if err := wire.Read(text, &q); err != nil {
		return err
	}
	if err := q.Options.Compile(); err != nil {
		return err
	}
	if _, err := parse(q.URL); err != nil {
		return err
	}
	done, err := s.atOnce()
	if err != nil {
		return err
	}
	defer done()
	page, err := s.Crawler.Reader.Read(r.Context(), q.URL, q.Options)
	if err != nil {
		return err
	}
	send(w, http.StatusOK, page.Document)
	return nil
}

func (s *Server) mapSite(w http.ResponseWriter, r *http.Request) error {
	text, err := body(w, r)
	if err != nil {
		return err
	}
	q := struct {
		URL string `json:"url"`
		site.MapOptions
	}{MapOptions: site.MapDefaults()}
	if err := wire.Read(text, &q); err != nil {
		return err
	}
	if err := q.MapOptions.Compile(); err != nil {
		return err
	}
	start, err := parse(q.URL)
	if err != nil {
		return err
	}
	done, err := s.atOnce()
	if err != nil {
		return err
	}
	defer done()
	found, err := s.Crawler.Map(r.Context(), start, q.MapOptions)
	if err != nil {
		return err
	}
	send(w, http.StatusOK, found)
	return nil
}

// A standing is where a crawl stands.
type standing struct {
	ID         string         `json:"id"`
	URL        string         `json:"url,omitempty"`
	State      store.State    `json:"state"`
	Read       int            `json:"read"`
	Failed     int            `json:"failed"`
	Disallowed int            `json:"disallowed"`
	Left       int            `json:"left"`
	CreatedAt  time.Time      `json:"created_at"`
	EndedAt    time.Time      `json:"ended_at,omitzero"`
	ExpiresAt  time.Time      `json:"expires_at,omitzero"`
	Error      *failure.Error `json:"error,omitempty"`
}

func standingOf(c *store.Crawl) standing {
	out := standing{ID: c.ID, URL: c.URL, State: c.State, Read: c.Read, Failed: c.Failed, Disallowed: c.Disallowed, Left: c.Left, CreatedAt: c.Created, Error: c.Failure}
	if !c.Ended.IsZero() {
		out.EndedAt, out.ExpiresAt = c.Ended, c.Ended.Add(crawls.Kept)
	}
	return out
}

func (s *Server) start(w http.ResponseWriter, r *http.Request) error {
	text, err := body(w, r)
	if err != nil {
		return err
	}
	c, err := s.asked(r.Context(), text)
	if err != nil {
		return err
	}
	w.Header().Set("Location", "/v1/crawls/"+c.ID)
	send(w, http.StatusCreated, standingOf(c))
	return nil
}

// asked adds the crawl a request asks for: of a site, or of the pages it lists.
func (s *Server) asked(ctx context.Context, text []byte) (*store.Crawl, error) {
	var kind struct {
		URLs json.RawMessage `json:"urls"`
	}
	if json.Unmarshal(text, &kind); kind.URLs != nil {
		q := struct {
			URLs []string `json:"urls"`
			site.Reading
		}{Reading: site.ListDefaults()}
		if err := wire.Read(text, &q); err != nil {
			return nil, failure.New(failure.InvalidRequest, "for a crawl of listed urls, %s", failure.Of(err).Message)
		}
		if err := q.Reading.Compile(); err != nil {
			return nil, err
		}
		return s.Crawls.List(ctx, q.URLs, q.Reading)
	}
	q := struct {
		URL string `json:"url"`
		site.Options
	}{Options: site.Defaults()}
	if err := wire.Read(text, &q); err != nil {
		return nil, err
	}
	if err := q.Options.Compile(); err != nil {
		return nil, err
	}
	start, err := parse(q.URL)
	if err != nil {
		return nil, err
	}
	return s.Crawls.Site(ctx, start, q.Options)
}

func (s *Server) crawl(w http.ResponseWriter, r *http.Request) error {
	c, err := s.Store.Crawl(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	send(w, http.StatusOK, standingOf(c))
	return nil
}

// cursor is the place in a list a request goes on from, 0 for its beginning.
func cursor(r *http.Request) (int64, error) {
	text := r.URL.Query().Get("cursor")
	if text == "" {
		return 0, nil
	}
	at, err := strconv.ParseInt(text, 10, 64)
	if err != nil || at < 0 {
		return 0, failure.New(failure.InvalidRequest, "cursor: %q is not one that webb gave", text)
	}
	return at, nil
}

func (s *Server) list(w http.ResponseWriter, r *http.Request) error {
	before, err := cursor(r)
	if err != nil {
		return err
	}
	held, next, err := s.Store.Crawls(r.Context(), before, maxCrawls)
	if err != nil {
		return err
	}
	out := struct {
		Crawls []standing `json:"crawls"`
		Next   string     `json:"next_cursor,omitempty"`
	}{Crawls: []standing{}}
	for _, c := range held {
		out.Crawls = append(out.Crawls, standingOf(c))
	}
	if next != 0 {
		out.Next = strconv.FormatInt(next, 10)
	}
	send(w, http.StatusOK, out)
	return nil
}

// A lost is a page of a crawl that could not be read.
type lost struct {
	URL    string         `json:"url"`
	ReadAt time.Time      `json:"read_at"`
	Error  *failure.Error `json:"error"`
}

func (s *Server) pages(w http.ResponseWriter, r *http.Request) error {
	after, err := cursor(r)
	if err != nil {
		return err
	}
	// The crawl is read before its pages: one that has ended has them all.
	c, err := s.Store.Crawl(r.Context(), r.PathValue("id"))
	if err != nil {
		return err
	}
	read, next, more, err := s.Store.Pages(r.Context(), c.ID, after, maxAnswer)
	if err != nil {
		return err
	}
	out := struct {
		Pages []any  `json:"pages"`
		Next  string `json:"next_cursor,omitempty"`
	}{Pages: []any{}}
	for _, p := range read {
		if p.Failure != nil {
			out.Pages = append(out.Pages, lost{p.URL, p.At, p.Failure})
		} else {
			out.Pages = append(out.Pages, p.Document)
		}
	}
	if more || c.State == store.Running {
		out.Next = strconv.FormatInt(next, 10)
	}
	send(w, http.StatusOK, out)
	return nil
}

func (s *Server) cancel(w http.ResponseWriter, r *http.Request) error {
	if err := s.Crawls.Cancel(r.Context(), r.PathValue("id")); err != nil {
		return err
	}
	return s.crawl(w, r)
}
