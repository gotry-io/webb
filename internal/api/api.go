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
	"maps"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/crawls"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/meant"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/monitors"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/store"
	"github.com/gotry-io/webb/internal/wire"
)

const (
	maxBody   = 4 << 20
	maxAnswer = 10 << 20    // of a crawl's pages in one answer
	maxCrawls = 100         // in one answer
	maxAtOnce = 100         // pages and maps being read for requests, and calls of assistants
	maxWait   = time.Minute // for something new
)

// again is after how many seconds a busy server may be asked once more.
const again = "10"

// The codes of what is wrong with a request beside a page's failures.
const (
	unauthorized       failure.Code = "unauthorized"
	forbidden          failure.Code = "forbidden"
	unknownRoute       failure.Code = "unknown_route"
	unknownCrawl       failure.Code = "unknown_crawl"
	unknownMonitor     failure.Code = "unknown_monitor"
	unknownChange      failure.Code = "unknown_change"
	unknownSession     failure.Code = "unknown_session"
	unknownDestination failure.Code = "unknown_destination"
	unknownCursor      failure.Code = "unknown_cursor"
	ended              failure.Code = "ended"
	paused             failure.Code = "paused"
)

// A Server answers the API.
type Server struct {
	Crawler  site.Crawler
	Crawls   *crawls.Runner
	Monitors *monitors.Runner
	Store    *store.Store
	Token    string // empty when the server is reached from this machine only
	Readers  string // the token that opens the feed to its readers, empty for none
	Log      *slog.Logger
	// Assistants answers AI assistants at /mcp (docs/design/mcp.md), nil for nobody.
	Assistants http.Handler

	slots     chan struct{}
	receiving chan struct{}   // taken by the large requests that are being sent
	here      context.Context // ends when the server stops
	leave     context.CancelFunc
}

// Leave has the requests answered that wait for something to happen.
func (s *Server) Leave() { s.leave() }

// A route is one operation. An error it returns is answered.
type route struct {
	pattern string
	answer  func(w http.ResponseWriter, r *http.Request) error
	query   []string // the parameters it takes in its address
}

func (s *Server) routes() []route {
	return []route{
		{"POST /v1/scrape", s.scrape, nil},
		{"POST /v1/map", s.mapSite, nil},
		{"POST /v1/crawls", s.start, nil},
		{"GET /v1/crawls", s.list, []string{"cursor"}},
		{"GET /v1/crawls/{id}", s.crawl, []string{"wait"}},
		{"GET /v1/crawls/{id}/pages", s.pages, []string{"cursor", "wait"}},
		{"POST /v1/crawls/{id}/cancel", s.cancel, nil},
		{"GET /v1/monitors", s.listMonitors, []string{"cursor"}},
		{"PUT /v1/monitors/{name}", s.putMonitor, nil},
		{"GET /v1/monitors/{name}", s.monitor, nil},
		{"DELETE /v1/monitors/{name}", s.deleteMonitor, nil},
		{"GET /v1/monitors/{name}/pages", s.monitorPages, []string{"cursor"}},
		{"GET /v1/monitors/{name}/checks", s.monitorChecks, nil},
		{"POST /v1/monitors/{name}/try", s.tryMonitor, []string{"read"}},
		{"POST /v1/monitors/{name}/check", s.checkMonitor, nil},
		{"POST /v1/monitors/{name}/pause", s.pauseMonitor, nil},
		{"POST /v1/monitors/{name}/resume", s.resumeMonitor, nil},
		{"GET /v1/changes", s.changes, []string{"monitor", "url", "cursor", "last", "wait"}},
		{"GET " + feedPath, s.feed, []string{"monitor"}},
		{"GET /v1/changes/{id}", s.change, nil},
		{"GET /v1/changes/{id}/original", s.original, nil},
		{"GET /v1/changes/{id}/screenshots/{which}", s.screenshot, nil},
		{"GET /v1/sessions", s.listSessions, nil},
		{"PUT /v1/sessions/{name}", s.putSession, nil},
		{"GET /v1/sessions/{name}", s.session, nil},
		{"DELETE /v1/sessions/{name}", s.deleteSession, nil},
		{"GET /v1/destinations", s.listDestinations, nil},
		{"POST /v1/destinations/{name}/test", s.testDestination, nil},
		{"GET /v1/openapi.json", s.description, nil},
	}
}

// takes refuses a parameter the route does not know.
func (r route) takes(query url.Values) error {
	for _, name := range slices.Sorted(maps.Keys(query)) {
		if !slices.Contains(r.query, name) {
			return failure.New(failure.InvalidRequest, "webb has no parameter %q in this address", name)
		}
	}
	return nil
}

// Operations answers the API's requests for what runs in the server itself, once Handler
// was called. It asks nobody who they are.
func (s *Server) Operations() http.Handler {
	mux := http.NewServeMux()
	var paths []string
	for _, r := range s.routes() {
		_, path, _ := strings.Cut(r.pattern, " ")
		paths = append(paths, path)
		mux.HandleFunc(r.pattern, func(w http.ResponseWriter, req *http.Request) {
			err := r.takes(req.URL.Query())
			if err == nil {
				err = r.answer(w, req)
			}
			if err != nil {
				s.fail(w, req, err)
			}
		})
	}
	if s.Assistants != nil {
		mux.Handle(assistantsPath, s.Assistants)
	}
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		has := methods(mux, r.URL.Path)
		if has == nil {
			has = methods(mux, meant.Of(r.URL.Path, paths))
		}
		text := "GET /v1/openapi.json describes what it has"
		if has != nil {
			text = "it has " + strings.Join(has, " and ")
		}
		refuse(w, http.StatusNotFound, unknownRoute, fmt.Sprintf("webb has no %s %s; %s", r.Method, r.URL.Path, text))
	})
	return mux
}

// methods are the routes for a path, one for each method it takes.
func methods(mux *http.ServeMux, path string) (has []string) {
	for _, method := range []string{"GET", "POST", "PUT", "DELETE"} {
		if _, pattern := mux.Handler(&http.Request{Method: method, URL: &url.URL{Path: path}}); strings.HasPrefix(pattern, method+" ") {
			has = append(has, pattern)
		}
	}
	return has
}

// assistantsPath is where assistants ask. It is no operation of the API.
const assistantsPath = "/mcp"

// Handler returns what answers the server's requests.
func (s *Server) Handler() http.Handler {
	s.slots, s.receiving = make(chan struct{}, maxAtOnce), make(chan struct{}, maxLarge)
	s.here, s.leave = context.WithCancel(context.Background())
	known := s.known(ours(s.receive(s.Operations())))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			send(w, http.StatusOK, map[string]string{"status": "ok"})
			return
		}
		known.ServeHTTP(w, r)
	})
}

// ours refuses what a browser asks for another site's page: anything that could change
// something, and a GET too, from whose failing the page could tell what the server has. A link
// that somebody follows here is their own request.
func ours(next http.Handler) http.Handler {
	no := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		refuse(w, http.StatusForbidden, forbidden, "requests from other sites' pages are not answered")
	})
	changes := http.NewCrossOriginProtection()
	changes.SetDenyHandler(no)
	next = changes.Handler(next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if by := r.Header.Get("Sec-Fetch-Site"); (by == "cross-site" || by == "same-site") && r.Header.Get("Sec-Fetch-Dest") != "document" {
			no.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// known lets a request through that has the token, or that asks for this machine by its
// own name when there is no token: a page in this machine's browser may have led it here
// by a name of its own. A feed reader gets in with its own token, to the feed alone.
func (s *Server) known(next http.Handler) http.Handler {
	same := func(given, token string) bool {
		a, b := sha256.Sum256([]byte(given)), sha256.Sum256([]byte(token))
		return subtle.ConstantTimeCompare(a[:], b[:]) == 1
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Token == "" {
			if !Loopback(r.Host) {
				refuse(w, http.StatusForbidden, forbidden, "without a token, the server answers to localhost only; it takes one from WEBB_TOKEN")
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		scheme, given, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		_, password, basic := r.BasicAuth()
		switch {
		case strings.EqualFold(scheme, "Bearer") && same(strings.TrimSpace(given), s.Token),
			basic && r.URL.Path == feedPath && s.Readers != "" && same(password, s.Readers):
			next.ServeHTTP(w, r)
		case r.URL.Path == feedPath:
			w.Header().Set("WWW-Authenticate", `Basic realm="webb", charset="UTF-8"`)
			refuse(w, http.StatusUnauthorized, unauthorized, "a feed reader logs in with any user name, and as the password the token that the server has in WEBB_FEED_TOKEN")
		default:
			w.Header().Set("WWW-Authenticate", "Bearer")
			refuse(w, http.StatusUnauthorized, unauthorized, "the token is missing or wrong; send it as Authorization: Bearer <token>")
		}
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

// A missing is something a request names that is not there.
type missing struct {
	code failure.Code
	what string
}

func (m missing) Error() string { return m.what }

// fail answers a request with what went wrong.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	f := failure.Of(err)
	gone, absent := errors.AsType[missing](err)
	switch {
	case r.Context().Err() != nil:
		// Nobody waits for the answer.
	case absent:
		refuse(w, http.StatusNotFound, gone.code, gone.what)
	case errors.Is(err, crawls.ErrEnded):
		refuse(w, http.StatusConflict, ended, err.Error())
	case errors.Is(err, monitors.ErrPaused):
		refuse(w, http.StatusConflict, paused, err.Error())
	case errors.Is(err, crawls.ErrTooMany), errors.Is(err, errBusy):
		w.Header().Set("Retry-After", again)
		refuse(w, http.StatusTooManyRequests, failure.Busy, err.Error())
	case f == nil:
		s.Log.Error("answering a request failed", "route", r.Pattern, "error", err)
		refuse(w, http.StatusInternalServerError, failure.Internal, "webb failed; its log says why")
	default:
		status := http.StatusUnprocessableEntity
		switch f.Code {
		case failure.InvalidRequest, failure.AddressNotAllowed:
			status = http.StatusBadRequest
		case failure.Busy:
			w.Header().Set("Retry-After", again)
			status = http.StatusTooManyRequests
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

// Place takes one of the places for pages being read, and for an assistant's call. It
// returns what gives the place back.
func (s *Server) Place() (func(), error) {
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
	done, err := s.Place()
	if err != nil {
		return err
	}
	defer done()
	// Whoever asks waits for the answer, and waiting for a turn is part of it.
	within := q.Timeout
	if q.Asks() {
		within += model.AnswerTime
	}
	ctx, cancel := context.WithTimeout(r.Context(), within)
	defer cancel()
	page, err := s.Crawler.Read(ctx, q.URL, q.Options)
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
	done, err := s.Place()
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

// A crawlRequest asks for a crawl.
type crawlRequest struct {
	site.Request
	Notify []string `json:"notify,omitempty"`
}

func (s *Server) start(w http.ResponseWriter, r *http.Request) error {
	text, err := body(w, r)
	if err != nil {
		return err
	}
	q := crawlRequest{Request: site.NewRequest()}
	if err := wire.Read(text, &q); err != nil {
		return err
	}
	if err := q.Compile(); err != nil {
		return err
	}
	c, err := s.Crawls.Add(r.Context(), &q.Request, q.Notify)
	if err != nil {
		return err
	}
	w.Header().Set("Location", "/v1/crawls/"+c.ID)
	return s.sendCrawl(w, r, http.StatusCreated, c)
}

func (s *Server) sendCrawl(w http.ResponseWriter, r *http.Request, status int, c *store.Crawl) error {
	out, err := s.Crawls.Standing(r.Context(), c)
	if err != nil {
		return err
	}
	send(w, status, out)
	return nil
}

func noCrawl(err error) error {
	return none(err, unknownCrawl, "there is no such crawl; one is kept for 24 hours after it ended")
}

// crawl says where a crawl stands, once it has ended or its asker has waited long.
func (s *Server) crawl(w http.ResponseWriter, r *http.Request) error {
	wait, err := waits(r)
	if err != nil {
		return err
	}
	var c *store.Crawl
	err = s.await(r.Context(), wait, s.Crawls.News(), func() (ended bool, err error) {
		c, err = s.Store.Crawl(r.Context(), r.PathValue("id"))
		return err == nil && c.State != store.Running, err
	})
	if err != nil {
		return noCrawl(err)
	}
	return s.sendCrawl(w, r, http.StatusOK, c)
}

// waits is how long a request has the server wait for something to happen.
func waits(r *http.Request) (time.Duration, error) {
	text := r.URL.Query().Get("wait")
	if text == "" {
		return 0, nil
	}
	wait, err := time.ParseDuration(text)
	if err != nil || wait < 0 || wait > maxWait {
		return 0, failure.New(failure.InvalidRequest, "wait: this is a duration up to %s", wire.Duration(maxWait))
	}
	return wait, nil
}

// await looks for something at once and each time a bell rings, until it is there, the
// wait is over or the server stops.
func (s *Server) await(ctx context.Context, wait time.Duration, news *clock.Bell, there func() (bool, error)) error {
	now := s.Crawler.Client.Clock()
	until := now.Now().Add(wait)
	waiting, end := context.WithCancel(ctx)
	defer end()
	defer context.AfterFunc(s.here, end)()
	for {
		next := news.Next()
		done, err := there()
		left := until.Sub(now.Now())
		if err != nil || done || left <= 0 || waiting.Err() != nil {
			return err
		}
		clock.Await(waiting, now, next, left)
	}
}

// cursor is the place in a list a request goes on from, 0 for its beginning.
func cursor(r *http.Request) (int64, error) {
	text := r.URL.Query().Get("cursor")
	if text == "" {
		return 0, nil
	}
	at, err := strconv.ParseInt(text, 10, 64)
	if err != nil || at < 0 {
		return 0, missing{unknownCursor, fmt.Sprintf("cursor: %q is not one that webb gave; begin again without it", text)}
	}
	return at, nil
}

type crawlList struct {
	Crawls []*crawls.Standing `json:"crawls"`
	Next   string             `json:"next_cursor,omitempty"`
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
	out := crawlList{Crawls: []*crawls.Standing{}}
	for _, c := range held {
		one, err := s.Crawls.Standing(r.Context(), c)
		if err != nil {
			return err
		}
		out.Crawls = append(out.Crawls, one)
	}
	if next != 0 {
		out.Next = strconv.FormatInt(next, 10)
	}
	send(w, http.StatusOK, out)
	return nil
}

type crawlPages struct {
	Pages []any  `json:"pages"` // each a scrape.Document or a scrape.Unread
	Next  string `json:"next_cursor,omitempty"`
}

func (s *Server) pages(w http.ResponseWriter, r *http.Request) error {
	after, err := cursor(r)
	if err != nil {
		return err
	}
	wait, err := waits(r)
	if err != nil {
		return err
	}
	var (
		c    *store.Crawl
		read []store.Page
		next int64
		more bool
	)
	err = s.await(r.Context(), wait, s.Crawls.News(), func() (there bool, err error) {
		// The crawl is read before its pages: one that has ended has them all.
		if c, err = s.Store.Crawl(r.Context(), r.PathValue("id")); err != nil {
			return false, noCrawl(err)
		}
		read, next, more, err = s.Store.Pages(r.Context(), c.ID, after, maxAnswer)
		return len(read) > 0 || c.State != store.Running, err
	})
	if err != nil {
		return err
	}
	out := crawlPages{Pages: []any{}}
	for _, p := range read {
		if p.Failure != nil {
			out.Pages = append(out.Pages, scrape.Unread{URL: p.URL, ReadAt: p.At, Error: p.Failure})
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
		return noCrawl(err)
	}
	return s.crawl(w, r)
}
