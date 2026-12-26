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
	"strconv"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/job"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/store"
)

const (
	maxBody    = 1 << 20
	maxAnswer  = 10 << 20 // of a job's pages in one answer
	maxAtOnce  = 100      // pages and maps being read for requests
	defaultMap = time.Minute
	maxMap     = 5 * time.Minute
)

// A Server answers the API.
type Server struct {
	Crawler site.Crawler
	Jobs    *job.Runner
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
		{"POST /v2/scrape", s.scrape},
		{"POST /v2/map", s.mapSite},
		{"POST /v2/crawl", s.crawl},
		{"GET /v2/crawl/active", s.active},
		{"GET /v2/crawl/{id}", s.status(store.Crawl)},
		{"DELETE /v2/crawl/{id}", s.cancel(store.Crawl)},
		{"GET /v2/crawl/{id}/errors", s.unread(store.Crawl)},
		{"POST /v2/batch/scrape", s.batch},
		{"GET /v2/batch/scrape/{id}", s.status(store.Batch)},
		{"DELETE /v2/batch/scrape/{id}", s.cancel(store.Batch)},
		{"GET /v2/batch/scrape/{id}/errors", s.unread(store.Batch)},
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
		refuse(w, http.StatusNotFound, fmt.Sprintf("webb has no %s %s; it has %s", r.Method, r.URL.Path, strings.Join(has, ", ")))
	})
	foreign := http.NewCrossOriginProtection()
	foreign.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		refuse(w, http.StatusForbidden, "requests from other sites' pages are not answered")
	}))
	api := s.known(foreign.Handler(mux))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/health" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			answer(w, map[string]string{"status": "ok"})
			return
		}
		api.ServeHTTP(w, r)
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
				refuse(w, http.StatusForbidden, "without a token, the server answers to localhost only")
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		scheme, given, _ := strings.Cut(r.Header.Get("Authorization"), " ")
		sum := sha256.Sum256([]byte(strings.TrimSpace(given)))
		if !strings.EqualFold(scheme, "Bearer") || subtle.ConstantTimeCompare(sum[:], token[:]) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			refuse(w, http.StatusUnauthorized, "the token is missing or wrong; send it as Authorization: Bearer <token>")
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

func answer(w http.ResponseWriter, body any) { send(w, http.StatusOK, body) }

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
	Success    bool         `json:"success"`
	Code       failure.Code `json:"code,omitempty"`
	Error      string       `json:"error"`
	StatusCode int          `json:"statusCode,omitempty"` // the page's
}

func refuse(w http.ResponseWriter, status int, message string) {
	send(w, status, refusal{Error: message})
}

// fail answers a request with what went wrong.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	f := failure.Of(err)
	switch {
	case r.Context().Err() != nil:
		// Nobody waits for the answer.
	case errors.Is(err, store.ErrNotFound):
		refuse(w, http.StatusNotFound, "there is no such job; a job is kept for 24 hours after it ended")
	case errors.Is(err, job.ErrEnded):
		refuse(w, http.StatusConflict, err.Error())
	case errors.Is(err, job.ErrTooMany), errors.Is(err, errBusy):
		w.Header().Set("Retry-After", "10")
		refuse(w, http.StatusTooManyRequests, err.Error())
	case f == nil:
		s.Log.Error("answering a request failed", "route", r.Pattern, "error", err)
		send(w, http.StatusInternalServerError, refusal{Code: failure.Internal, Error: "webb failed; its log says why"})
	default:
		status := http.StatusUnprocessableEntity
		switch f.Code {
		case failure.InvalidRequest, failure.AddressNotAllowed:
			status = http.StatusBadRequest
		case failure.Timeout:
			status = http.StatusRequestTimeout
		case failure.Internal:
			s.Log.Error("reading a page failed", "route", r.Pattern, "error", f.Message)
			status = http.StatusInternalServerError
		}
		send(w, status, refusal{Code: f.Code, Error: f.Message, StatusCode: f.Status})
	}
}

// request reads a request's body.
func request(w http.ResponseWriter, r *http.Request) (scrape.Fields, error) {
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
	if _, large := errors.AsType[*http.MaxBytesError](err); large {
		return nil, failure.New(failure.InvalidRequest, "the request is larger than %d MB", maxBody>>20)
	}
	if err != nil {
		return nil, failure.New(failure.InvalidRequest, "the request did not come whole")
	}
	return scrape.ParseFields(body)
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

// common are the fields SDKs add to any request.
var common = map[string]bool{"origin": true, "integration": true}

func (s *Server) scrape(w http.ResponseWriter, r *http.Request) error {
	f, err := request(w, r)
	if err != nil {
		return err
	}
	var at string
	if err := f.Take("url", &at); err != nil {
		return err
	}
	o, err := f.TakeOptions()
	if err != nil {
		return err
	}
	if err := f.Rest(common); err != nil {
		return err
	}
	if err := o.Compile(); err != nil {
		return err
	}
	u, err := address.Parse(at)
	if err != nil {
		return err
	}
	done, err := s.atOnce()
	if err != nil {
		return err
	}
	defer done()
	page, err := s.Crawler.Reader.Read(r.Context(), u, o)
	if err != nil {
		return err
	}
	answer(w, map[string]any{"success": true, "data": page.Document})
	return nil
}

func (s *Server) mapSite(w http.ResponseWriter, r *http.Request) error {
	f, err := request(w, r)
	if err != nil {
		return err
	}
	var at string
	o, timeout := site.MapDefaults(), defaultMap.Milliseconds()
	for name, into := range map[string]any{
		"url": &at, "search": &o.Search, "limit": &o.Limit, "sitemap": &o.Sitemap, "includeSubdomains": &o.Subdomains,
		"ignoreQueryParameters": &o.IgnoreQuery, "timeout": &timeout,
	} {
		if err := f.Take(name, into); err != nil {
			return err
		}
	}
	if err := f.Rest(map[string]bool{"origin": true, "integration": true, "ignoreCache": true}); err != nil {
		return err
	}
	if timeout < 1000 || timeout > maxMap.Milliseconds() {
		return failure.New(failure.InvalidRequest, "timeout: %d is not between 1000 and %d milliseconds", timeout, maxMap.Milliseconds())
	}
	if err := o.Check(); err != nil {
		return err
	}
	u, err := address.Parse(at)
	if err != nil {
		return err
	}
	done, err := s.atOnce()
	if err != nil {
		return err
	}
	defer done()
	ctx, cancel := context.WithTimeout(r.Context(), time.Duration(timeout)*time.Millisecond)
	defer cancel()
	links, err := s.Crawler.Map(ctx, u, o)
	if err != nil {
		return err
	}
	answer(w, map[string]any{"success": true, "links": links})
	return nil
}

func (s *Server) crawl(w http.ResponseWriter, r *http.Request) error {
	f, err := request(w, r)
	if err != nil {
		return err
	}
	j, err := s.Jobs.Crawl(r.Context(), f)
	if err != nil {
		return err
	}
	answer(w, map[string]any{"success": true, "id": j.ID, "url": self(r) + "/v2/crawl/" + j.ID})
	return nil
}

func (s *Server) batch(w http.ResponseWriter, r *http.Request) error {
	f, err := request(w, r)
	if err != nil {
		return err
	}
	j, invalid, err := s.Jobs.Batch(r.Context(), f)
	if err != nil {
		return err
	}
	if invalid == nil {
		invalid = []string{}
	}
	answer(w, map[string]any{"success": true, "id": j.ID, "url": self(r) + "/v2/batch/scrape/" + j.ID, "invalidURLs": invalid})
	return nil
}

// self is the server as the request reached it.
func self(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

// A standing is where a job stands, and some of its pages.
type standing struct {
	Success     bool              `json:"success"`
	Status      store.State       `json:"status"`
	Code        failure.Code      `json:"code,omitempty"`
	Error       string            `json:"error,omitempty"`
	Total       int               `json:"total"`
	Completed   int               `json:"completed"`
	CreditsUsed int               `json:"creditsUsed"`
	CreatedAt   time.Time         `json:"createdAt"`
	CompletedAt time.Time         `json:"completedAt,omitzero"`
	ExpiresAt   time.Time         `json:"expiresAt,omitzero"`
	Duration    float64           `json:"duration"`
	Next        string            `json:"next,omitempty"`
	Data        []json.RawMessage `json:"data"`
}

func (s *Server) status(kind store.Kind) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		skip := 0
		if text := r.URL.Query().Get("skip"); text != "" {
			var err error
			if skip, err = strconv.Atoi(text); err != nil || skip < 0 {
				return failure.New(failure.InvalidRequest, "skip: %q is not a number of pages", text)
			}
		}
		// The job is read before its pages: one that has ended has them all.
		j, err := s.Store.Job(r.Context(), kind, r.PathValue("id"))
		if err != nil {
			return err
		}
		documents, more, err := s.Store.Documents(r.Context(), j.ID, skip, maxAnswer)
		if err != nil {
			return err
		}
		out := standing{Success: true, Status: j.State, Total: j.Total(), Completed: j.Pages, CreatedAt: j.Created, Data: documents}
		if documents == nil {
			out.Data = []json.RawMessage{}
		}
		if j.Failure != nil {
			out.Code, out.Error = j.Failure.Code, j.Failure.Message
		}
		end := s.Crawler.Client.Clock().Now()
		if !j.Finished.IsZero() {
			end = j.Finished
			out.CompletedAt, out.ExpiresAt = end, end.Add(job.Kept)
		}
		out.Duration = end.Sub(j.Created).Seconds()
		if more || j.State == store.Scraping {
			out.Next = fmt.Sprintf("%s%s?skip=%d", self(r), r.URL.Path, skip+len(documents))
		}
		answer(w, out)
		return nil
	}
}

func (s *Server) cancel(kind store.Kind) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		if err := s.Jobs.Cancel(r.Context(), kind, r.PathValue("id")); err != nil {
			return err
		}
		answer(w, map[string]any{"success": true, "status": store.Cancelled})
		return nil
	}
}

// An unread is a page of a job that could not be read.
type unread struct {
	ID         string       `json:"id"`
	Timestamp  time.Time    `json:"timestamp"`
	URL        string       `json:"url"`
	Code       failure.Code `json:"code"`
	Error      string       `json:"error"`
	StatusCode int          `json:"statusCode,omitempty"`
}

func (s *Server) unread(kind store.Kind) func(http.ResponseWriter, *http.Request) error {
	return func(w http.ResponseWriter, r *http.Request) error {
		j, err := s.Store.Job(r.Context(), kind, r.PathValue("id"))
		if err != nil {
			return err
		}
		pages, blocked, err := s.Store.Unread(r.Context(), j.ID)
		if err != nil {
			return err
		}
		out := []unread{}
		for i, p := range pages {
			out = append(out, unread{ID: fmt.Sprintf("%s-%d", j.ID, i+1), Timestamp: p.At, URL: p.URL, Code: p.Why.Code, Error: p.Why.Message, StatusCode: p.Why.Status})
		}
		if blocked == nil {
			blocked = []string{}
		}
		answer(w, map[string]any{"success": true, "errors": out, "robotsBlocked": blocked})
		return nil
	}
}

func (s *Server) active(w http.ResponseWriter, r *http.Request) error {
	jobs, err := s.Store.Unfinished(r.Context(), job.MaxUnfinished)
	if err != nil {
		return err
	}
	out := []map[string]any{}
	for _, j := range jobs {
		if j.Kind != store.Crawl {
			continue
		}
		options, err := shown(j.Request)
		if err != nil {
			return err
		}
		out = append(out, map[string]any{"id": j.ID, "teamId": "", "url": j.URL, "createdAt": j.Created, "options": options})
	}
	answer(w, map[string]any{"success": true, "crawls": out})
	return nil
}

// shown is a crawl's request without the values of its headers, which may be secret.
func shown(request json.RawMessage) (map[string]any, error) {
	var options map[string]any
	if err := json.Unmarshal(request, &options); err != nil {
		return nil, err
	}
	if page, ok := options["scrapeOptions"].(map[string]any); ok {
		if headers, ok := page["headers"].(map[string]any); ok {
			for name := range headers {
				headers[name] = "(hidden)"
			}
		}
	}
	return options, nil
}
