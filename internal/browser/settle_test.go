package browser

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	devpage "github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"

	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/scrape"
)

// aPage is the page that these tests are about.
var aPage = &url.URL{Scheme: "https", Host: "example.com", Path: "/"}

// What a page still asks for when its document is complete holds it up when it can add to
// what is read of it.
func TestWhatHoldsAPageUp(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		kind  network.ResourceType
		frame cdp.FrameID
		text  time.Duration // how long a page read as text is waited for, when it never ends
		image time.Duration // and one that a picture is taken of
	}{
		{"data", network.ResourceTypeFetch, "main", stuck, stuck},
		{"data in the old way", network.ResourceTypeXHR, "main", stuck, stuck},
		{"a script", network.ResourceTypeScript, "main", stuck, stuck},
		{"a style", network.ResourceTypeStylesheet, "main", stuck, stuck},
		{"data that a worker asks for", network.ResourceTypeFetch, "", stuck, stuck},
		{"an image", network.ResourceTypeImage, "main", quiet, stuck},
		{"the page of a frame of its own", network.ResourceTypeDocument, "own", stuck, stuck},
		{"what that asks for", network.ResourceTypeFetch, "own", stuck, stuck},
		{"what a frame of its own asked for that is gone", network.ResourceTypeFetch, "gone", quiet, stuck},
		{"what another site's frame asks for", network.ResourceTypeFetch, "other", quiet, stuck},
		{"the site's icon, or a page to come", network.ResourceTypeOther, "main", quiet, quiet},
		{"word to who counts visitors", network.ResourceTypePing, "main", quiet, quiet},
		{"news", network.ResourceTypeEventSource, "main", quiet, quiet},
	} {
		for _, image := range []bool{false, true} {
			at := clock.NewFake(time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC))
			p := &page{
				View: scrape.View{URL: aPage, Image: image}, ctx: t.Context(), heard: &atomic.Uint64{}, clock: at,
				known: map[cdp.LoaderID]*document{}, shown: &document{}, underWay: map[network.RequestID]request{},
				frames: map[cdp.FrameID]bool{}, others: map[cdp.FrameID]bool{}, asking: map[network.RequestID]cdp.FrameID{}, sites: map[string]bool{},
				idle: func(time.Duration) (rest, bare bool) { return true, false },
			}
			p.listen(&network.EventRequestWillBeSent{RequestID: "1", LoaderID: "1", FrameID: "main", Type: network.ResourceTypeDocument, Request: &network.Request{URL: "https://example.com/"}})
			p.listen(&devpage.EventFrameNavigated{Frame: &cdp.Frame{ID: "main", LoaderID: "1"}})
			p.listen(&network.EventLoadingFinished{RequestID: "1"})
			for id, address := range map[cdp.FrameID]string{"own": "https://example.com/own", "gone": "https://example.com/gone", "other": "https://other.example/"} {
				if id == c.frame {
					p.listen(&network.EventRequestWillBeSent{RequestID: "within", LoaderID: "within", FrameID: id, Type: network.ResourceTypeDocument, Request: &network.Request{URL: address}})
					p.listen(&network.EventLoadingFinished{RequestID: "within"})
				}
			}
			p.listen(&network.EventRequestWillBeSent{RequestID: "2", LoaderID: "1", FrameID: c.frame, Type: c.kind, Request: &network.Request{URL: "https://example.com/2"}})
			p.listen(&devpage.EventFrameDetached{FrameID: "gone"})
			p.listen(&devpage.EventDomContentEventFired{})
			began := at.Now()
			if err := p.settle(quiet); err != nil {
				t.Fatal(err)
			}
			want := c.text
			if image {
				want = c.image
			}
			if took := at.Now().Sub(began); took != want {
				t.Errorf("%s, picture %v: ready after %v, not %v", c.name, image, took, want)
			}
		}
	}
}

// Of what a page asks for once it is there, only what is its own matter holds it up, unless it
// shows next to nothing by then.
func TestWhoseRequestsHoldAPageUp(t *testing.T) {
	t.Parallel()
	const (
		app     = "https://example.com/app.js"
		library = "https://cdn.example.net/library.js" // the HTML names it
		counter = "https://count.example.org/count.js" // another script brought it

		high, low, lowest = network.ResourcePriorityHigh, network.ResourcePriorityLow, network.ResourcePriorityVeryLow
	)
	for _, c := range []struct {
		name   string
		kind   network.ResourceType
		at     string
		by     []string // the scripts that were at work, the last one first
		level  network.ResourcePriority
		waited bool // for as long as anything that never ends
	}{
		{"data of its own", network.ResourceTypeFetch, "https://api.example.com/prices", []string{app}, high, true},
		{"data of another's for its own script", network.ResourceTypeFetch, "https://search.example.org/", []string{app}, high, true},
		{"for a library that the HTML names", network.ResourceTypeXHR, "https://search.example.org/", []string{library}, high, true},
		{"for a counter that calls the page's script", network.ResourceTypeXHR, "https://search.example.org/", []string{counter, app}, high, true},
		{"for a counter", network.ResourceTypeXHR, "https://count.example.org/visit", []string{counter}, high, false},
		{"for a counter, from the page's own host", network.ResourceTypeXHR, "https://example.com/prices", []string{counter}, high, true},
		{"a script for a counter", network.ResourceTypeScript, "https://more.example.org/", []string{"", counter}, high, false},
		{"for a script that nobody can name", network.ResourceTypeFetch, "https://count.example.org/visit", []string{"webpack:///x.js"}, high, true},
		{"for a script that the page made up", network.ResourceTypeFetch, "https://count.example.org/visit", []string{"blob:https://example.com/1"}, high, true},
		{"for no script", network.ResourceTypeFetch, "https://count.example.org/visit", nil, high, true},
		{"a page that its links lead to", network.ResourceTypeFetch, "https://example.com/next", []string{app}, low, false},
		{"a script that may come late", network.ResourceTypeScript, "https://example.com/part.js", []string{app}, low, true},
		{"a worker", network.ResourceTypeScript, "blob:https://example.com/2", nil, lowest, false},
	} {
		for _, bare := range []bool{false, true} {
			at := clock.NewFake(time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC))
			p := &page{
				View: scrape.View{URL: aPage}, ctx: t.Context(), heard: &atomic.Uint64{}, clock: at,
				known: map[cdp.LoaderID]*document{}, shown: &document{}, underWay: map[network.RequestID]request{},
				frames: map[cdp.FrameID]bool{}, others: map[cdp.FrameID]bool{}, asking: map[network.RequestID]cdp.FrameID{}, sites: map[string]bool{},
				idle: func(time.Duration) (bool, bool) { return true, bare },
			}
			ask := func(id network.RequestID, kind network.ResourceType, at string, i network.Initiator, priority network.ResourcePriority) {
				p.listen(&network.EventRequestWillBeSent{RequestID: id, LoaderID: "1", FrameID: "main", Type: kind, Initiator: &i, Request: &network.Request{URL: at, InitialPriority: priority}})
			}
			ask("1", network.ResourceTypeDocument, "https://www.example.com/", network.Initiator{Type: network.InitiatorTypeOther}, network.ResourcePriorityVeryHigh)
			p.listen(&devpage.EventFrameNavigated{Frame: &cdp.Frame{ID: "main", LoaderID: "1"}})
			p.listen(&network.EventLoadingFinished{RequestID: "1"})
			ask("2", network.ResourceTypeScript, library, network.Initiator{Type: network.InitiatorTypeParser, URL: "https://www.example.com/"}, network.ResourcePriorityLow)
			p.listen(&network.EventLoadingFinished{RequestID: "2"})
			by := network.Initiator{Type: network.InitiatorTypeScript}
			if c.by != nil {
				by.Stack = &runtime.StackTrace{}
				for _, script := range c.by {
					by.Stack.CallFrames = append(by.Stack.CallFrames, &runtime.CallFrame{URL: script})
				}
			}
			ask("3", c.kind, c.at, by, c.level)
			p.listen(&devpage.EventDomContentEventFired{})
			began := at.Now()
			if err := p.settle(quiet); err != nil {
				t.Fatal(err)
			}
			want := quiet
			if c.waited || bare {
				want = stuck
			}
			if took := at.Now().Sub(began); took != want {
				t.Errorf("%s, bare %v: ready after %v, not %v", c.name, bare, took, want)
			}
		}
	}
}

// An answer that says no is an end, whether a script reads the rest of it or not.
func TestADeniedRequestHoldsNoPageUp(t *testing.T) {
	t.Parallel()
	at := clock.NewFake(time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC))
	p := &page{
		ctx: t.Context(), heard: &atomic.Uint64{}, clock: at, shown: &document{complete: at.Now()},
		underWay: map[network.RequestID]request{"1": {heard: at.Now()}},
		idle:     func(time.Duration) (rest, bare bool) { return true, false },
	}
	at.Advance(time.Second)
	p.listen(&network.EventResponseReceived{RequestID: "1", Type: network.ResourceTypeFetch, Response: &network.Response{Status: 401}})
	began := at.Now()
	if err := p.settle(quiet); err != nil {
		t.Fatal(err)
	}
	if took := at.Now().Sub(began); took != quiet {
		t.Errorf("ready after %v, not %v", took, quiet)
	}
}

// Scripts that are at work without a request hold a page up too.
func TestScriptsHoldAPageUp(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name  string
		work  []time.Duration // of the scripts, each time that they are asked about
		asks  bool            // whether they ask for something then, that never comes
		ready time.Duration
	}{
		{name: "none", ready: quiet},
		{name: "some that end at once", work: []time.Duration{poll / 2}, ready: quiet + poll/2},
		{name: "some that build the page", work: []time.Duration{2 * time.Second}, ready: quiet + 2*time.Second + quiet},
		{name: "some that build it in two steps", work: []time.Duration{time.Second, time.Second}, ready: 2*(quiet+time.Second) + quiet},
		{name: "some that ask for something", work: []time.Duration{time.Millisecond}, asks: true, ready: quiet + stuck},
		{name: "some that never end", work: []time.Duration{time.Hour}, ready: settling},
	} {
		at := clock.NewFake(time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC))
		p := &page{ctx: t.Context(), heard: &atomic.Uint64{}, clock: at, shown: &document{complete: at.Now()}, quietAt: at.Now(), underWay: map[network.RequestID]request{}}
		p.idle = func(within time.Duration) (rest, bare bool) {
			if len(c.work) == 0 {
				return true, false
			}
			if c.asks {
				p.underWay["1"] = request{heard: at.Now()}
			}
			work := c.work[0]
			c.work = c.work[1:]
			at.Advance(min(work, within))
			return work <= within, false
		}
		began := at.Now()
		if err := p.settle(quiet); err != nil {
			t.Fatal(err)
		}
		if took := at.Now().Sub(began); took < c.ready || took > c.ready+2*poll {
			t.Errorf("%s: ready after %v, not %v", c.name, took, c.ready)
		}
		if lack := p.lacks(); lack.Busy != (c.ready == settling) {
			t.Errorf("%s: %+v", c.name, lack)
		}
	}
}

// whileAsleep is a clock on which something happens each time that somebody has slept.
type whileAsleep struct {
	*clock.Fake
	happens func()
}

func (c whileAsleep) Sleep(ctx context.Context, d time.Duration) error {
	err := c.Fake.Sleep(ctx, d)
	c.happens()
	return err
}

// A page that shows next to nothing is waited for longer than others while what can fill it
// comes, and then until it is filled.
func TestWhatComesSlowlyToAnEmptyPage(t *testing.T) {
	t.Parallel()
	const never = time.Hour
	for _, c := range []struct {
		name  string
		host  string // that is asked for a script, empty for a style
		bare  bool
		over  time.Duration // since it was asked for, all this time bringing something
		ready time.Duration
	}{
		{"a script for an empty page", "example.com", true, 15 * time.Second, 15*time.Second + quiet},
		{"one that has no end", "example.com", true, never, arriving},
		{"one for a page with text", "example.com", false, 15 * time.Second, settling},
		{"a style for an empty page", "", true, 15 * time.Second, settling},
	} {
		at := whileAsleep{Fake: clock.NewFake(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC))}
		began := at.Now()
		p := &page{ctx: t.Context(), heard: &atomic.Uint64{}, shown: &document{complete: began}, quietAt: began,
			underWay: map[network.RequestID]request{"1": {heard: began, host: c.host}},
			idle:     func(within time.Duration) (rest, bare bool) { return within > 0, within > 0 && c.bare },
		}
		at.happens = func() {
			if at.Now().Sub(began) < c.over {
				p.listen(&network.EventDataReceived{RequestID: "1"})
			} else {
				p.listen(&network.EventLoadingFinished{RequestID: "1"})
			}
		}
		p.clock = at
		if err := p.settle(quiet); err != nil {
			t.Fatal(err)
		}
		if took := at.Now().Sub(began); took < c.ready || took > c.ready+2*poll {
			t.Errorf("%s: ready after %v, not %v", c.name, took, c.ready)
		}
		if late := len(p.lacks().Late) > 0; late != (c.host != "" && c.ready != 15*time.Second+quiet) {
			t.Errorf("%s: named as missing: %v", c.name, late)
		}
	}
}

// Of what does not come, only that is told which could have brought the page's text.
func TestWhatAPageLost(t *testing.T) {
	t.Parallel()
	failed := func(e network.EventLoadingFailed) []any {
		e.RequestID = "2"
		return []any{&e}
	}
	status := func(code int64) []any {
		return []any{
			&network.EventResponseReceived{RequestID: "2", Response: &network.Response{Status: code}},
			&network.EventLoadingFailed{RequestID: "2", ErrorText: "net::ERR_ABORTED"},
		}
	}
	reset := network.EventLoadingFailed{ErrorText: "net::ERR_CONNECTION_RESET"}
	for _, c := range []struct {
		name string
		kind network.ResourceType
		by   []any
		lost string
	}{
		{"a script", network.ResourceTypeScript, failed(reset), "static.example.com (net::ERR_CONNECTION_RESET)"},
		{"data", network.ResourceTypeFetch, failed(reset), "static.example.com (net::ERR_CONNECTION_RESET)"},
		{"data without an answer", network.ResourceTypeXHR, nil, "static.example.com, late"},
		{"data that a server could not give", network.ResourceTypeXHR, status(502), "static.example.com (status 502)"},
		{"data that was asked for too often", network.ResourceTypeXHR, status(429), "static.example.com (status 429)"},
		{"data that is not there", network.ResourceTypeXHR, status(404), ""},
		{"data that came", network.ResourceTypeXHR, []any{&network.EventLoadingFinished{RequestID: "2"}}, ""},
		{"a style", network.ResourceTypeStylesheet, failed(reset), ""},
		{"what the page gave up", network.ResourceTypeFetch, failed(network.EventLoadingFailed{ErrorText: "net::ERR_ABORTED", Canceled: true}), ""},
		{"what the page may not have", network.ResourceTypeFetch, failed(network.EventLoadingFailed{ErrorText: "net::ERR_FAILED", CorsErrorStatus: &network.CorsErrorStatus{}}), ""},
		{"what the page itself keeps out", network.ResourceTypeScript, failed(network.EventLoadingFailed{BlockedReason: network.BlockedReasonCsp}), ""},
	} {
		at := clock.NewFake(time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC))
		p := &page{
			View: scrape.View{URL: aPage}, ctx: t.Context(), heard: &atomic.Uint64{}, clock: at,
			known: map[cdp.LoaderID]*document{}, shown: &document{}, underWay: map[network.RequestID]request{},
			frames: map[cdp.FrameID]bool{}, others: map[cdp.FrameID]bool{}, asking: map[network.RequestID]cdp.FrameID{}, sites: map[string]bool{},
			idle: func(time.Duration) (rest, bare bool) { return true, true },
		}
		ask := func(id network.RequestID, kind network.ResourceType, at string) {
			p.listen(&network.EventRequestWillBeSent{RequestID: id, LoaderID: "1", FrameID: "main", Type: kind, Request: &network.Request{URL: at}})
		}
		ask("1", network.ResourceTypeDocument, "https://example.com/")
		p.listen(&devpage.EventFrameNavigated{Frame: &cdp.Frame{ID: "main", LoaderID: "1"}})
		p.listen(&network.EventLoadingFinished{RequestID: "1"})
		ask("2", c.kind, "https://static.example.com/2")
		for _, e := range c.by {
			p.listen(e)
		}
		p.listen(&devpage.EventDomContentEventFired{})
		if err := p.settle(quiet); err != nil {
			t.Fatal(err)
		}
		lack := p.lacks()
		lost := strings.Join(lack.Lost, ", ")
		for _, host := range lack.Late {
			lost += host + ", late"
		}
		if lost != c.lost || lack.Busy {
			t.Errorf("%s: %+v, want %q", c.name, lack, c.lost)
		}
	}
}

// A page can ask for as much as it likes, all of which fails.
func TestAPageThatLosesMuch(t *testing.T) {
	t.Parallel()
	p := &page{underWay: map[network.RequestID]request{}}
	for i := range 10 * mostLost {
		id := network.RequestID(strconv.Itoa(i))
		p.underWay[id] = request{host: string(id) + ".example.com"}
		p.loses(id, "no answer")
	}
	if named := p.lacks().Lost; len(p.lost) != mostLost || len(named) != mostNamed {
		t.Errorf("%d losses are kept and %d named, not %d and %d", len(p.lost), len(named), mostLost, mostNamed)
	}
}
