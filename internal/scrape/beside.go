package scrape

import (
	"context"
	"errors"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
)

// A showing is Chromium's reading of a page beside the plain request for it
// (docs/design/reading.md, Side by side). A tab can be open while the request is under way, and
// asks the site only once the page is known to need it, or when nothing comes of the request.
type showing struct {
	r     *Reader
	u     *url.URL
	o     Options // with the session it is to use, which can change until it is asked for
	began time.Time

	once  sync.Once
	asked chan struct{} // closed when the page is to be shown
	since time.Time     // when that was
	alone bool          // because nothing came of the request
	first func()        // ends the request when the page is there before anything came of that

	turn  sync.Once
	loads chan struct{} // closed when the page is to be shown and has its place

	end  context.CancelFunc
	done chan struct{} // closed when the following is there
	page *Page
	held held
	err  error
}

var errGivenBack = errors.New("its place was given back")

// beside begins a showing, which goes on until end. early is whether it opens its tab at once,
// when a place is free.
func (r *Reader) beside(ctx context.Context, u *url.URL, o Options, began time.Time, early bool, first func()) *showing {
	s := &showing{r: r, u: u, o: o, began: began, first: first, asked: make(chan struct{}), loads: make(chan struct{}), done: make(chan struct{})}
	ctx, s.end = context.WithCancel(ctx)
	r.showings.Go(func() {
		defer close(s.done)
		defer broken(&s.page, &s.err)
		s.err = errGivenBack
		if early {
			s.page, s.held, s.err = s.early(ctx)
		}
		if errors.Is(s.err, errGivenBack) {
			select {
			case <-s.asked:
				s.page, s.held, s.err = r.look(ctx, u, s.o, s.left)
			case <-ctx.Done():
				s.err = ctx.Err()
			}
		}
		if s.err == nil && s.alone {
			first()
		}
	})
	return s
}

// early opens a tab before the page is asked for, which it gives back when another page is to
// have its place.
func (s *showing) early(ctx context.Context) (*Page, held, error) {
	done, others := s.r.browser.Spare()
	if done == nil {
		return nil, held{}, errGivenBack
	}
	defer done()
	return s.r.open(ctx, s.u, s.o, s.left(), func(ctx context.Context) error {
		select {
		case <-s.asked:
			s.turn.Do(func() { close(s.loads) })
			return nil
		case <-others:
			return errGivenBack
		case <-ctx.Done():
			return ctx.Err()
		}
	})
}

// ask has the page shown. alone is whether nothing came of the request yet: then the first of
// the two that has the page gives the answer.
func (s *showing) ask(alone bool) {
	s.once.Do(func() {
		s.alone, s.since = alone, s.r.client.Clock().Now()
		close(s.asked)
	})
}

// isAsked reports whether the page is to be shown.
func (s *showing) isAsked() bool {
	select {
	case <-s.asked:
		return true
	default:
		return false
	}
}

// arrives looks at a plain answer while it comes, and asks at its first script.
func (s *showing) arrives(scout *content.Scout) func(*fetch.Response, []byte) {
	return func(r *fetch.Response, part []byte) {
		if r.Status/100 == 2 && strings.Contains(strings.ToLower(r.Type), "html") && !s.isAsked() && scout.Sees(part) {
			s.ask(false)
		}
	}
}

// left is what the page has of its time once it has its place. The wait for that, after it was
// asked for, does not count.
func (s *showing) left() time.Duration {
	until := s.r.client.Clock().Now()
	if s.isAsked() {
		until = s.since
		s.turn.Do(func() { close(s.loads) })
	}
	return s.o.Timeout - until.Sub(s.began)
}

// within waits for something, for a time at most.
func (s *showing) within(ctx context.Context, d time.Duration, something <-chan struct{}) {
	late := make(chan struct{})
	defer s.r.client.Clock().Later(d, func() { close(late) })()
	select {
	case <-something:
	case <-late:
	case <-ctx.Done():
	}
}

// wait is what Chromium shows. When brief, it has patience to do so.
func (s *showing) wait(ctx context.Context, brief bool) (*Page, held, error) {
	if brief {
		select {
		case <-s.loads:
			s.within(ctx, patience, s.done)
		case <-s.done:
		}
		select {
		case <-s.done:
		default:
			if ctx.Err() == nil {
				return nil, held{}, failure.New(failure.Timeout, "%s took longer than allowed in the browser", s.u.Hostname())
			}
		}
	}
	<-s.done
	return s.page, s.held, s.err
}

// pages end the names of files that are pages.
var pages = []string{"html", "htm", "xhtml", "shtml", "php", "asp", "aspx", "jsp", "jspx", "cfm", "cgi", "do"}

var ending = regexp.MustCompile(`^\.[a-z][a-z0-9]{0,4}$`)

// filed reports whether an address ends as the name of a file does that is no page.
func filed(u *url.URL) bool {
	end := strings.ToLower(path.Ext(u.Path))
	return ending.MatchString(end) && !slices.Contains(pages, end[1:])
}

// plains are the hosts whose last page needed no Chromium: no tab is opened ahead for their
// next one. What that page gives does not depend on it.
type plains struct {
	mu    sync.Mutex
	hosts map[string]bool
}

const mostPlains = 10_000

func (p *plains) has(host string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.hosts[host]
}

func (p *plains) set(host string, plain bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !plain {
		delete(p.hosts, host)
		return
	}
	if p.hosts == nil || len(p.hosts) >= mostPlains {
		p.hosts = map[string]bool{}
	}
	p.hosts[host] = true
}
