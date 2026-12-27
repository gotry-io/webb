package browser

import (
	"sync/atomic"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/network"
	devpage "github.com/chromedp/cdproto/page"

	"github.com/gotry-io/webb/internal/clock"
	"github.com/gotry-io/webb/internal/scrape"
)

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
				View: scrape.View{Image: image}, ctx: t.Context(), heard: &atomic.Uint64{}, clock: at,
				known: map[cdp.LoaderID]*document{}, shown: &document{}, underWay: map[network.RequestID]time.Time{},
				frames: map[cdp.FrameID]bool{}, asking: map[network.RequestID]cdp.FrameID{},
				idle: func(time.Duration) bool { return true },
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
		p := &page{ctx: t.Context(), heard: &atomic.Uint64{}, clock: at, shown: &document{complete: at.Now()}, quietAt: at.Now(), underWay: map[network.RequestID]time.Time{}}
		p.idle = func(within time.Duration) bool {
			if len(c.work) == 0 {
				return true
			}
			if c.asks {
				p.underWay["1"] = at.Now()
			}
			work := c.work[0]
			c.work = c.work[1:]
			at.Advance(min(work, within))
			return work <= within
		}
		began := at.Now()
		if err := p.settle(quiet); err != nil {
			t.Fatal(err)
		}
		if took := at.Now().Sub(began); took < c.ready || took > c.ready+2*poll {
			t.Errorf("%s: ready after %v, not %v", c.name, took, c.ready)
		}
	}
}
