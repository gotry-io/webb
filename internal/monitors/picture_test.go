package monitors

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/notify"
	"github.com/gotry-io/webb/internal/picture"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/store"
)

// newGallery is a bench whose browser takes pictures.
func newGallery(t *testing.T, pages map[string]string) *bench {
	b := newBench(t, pages)
	b.crawler.Reader = scrape.NewReader(b.crawler.Client, &scrape.Fake{Client: b.crawler.Client})
	return b
}

func (b *bench) change() *store.Change {
	b.t.Helper()
	c, err := b.store.Change(b.t.Context(), b.seen)
	if err != nil {
		b.t.Fatal(err)
	}
	return c
}

const looking = `{"urls": ["@/a"], "schedule": "every 1h", "page": {"formats": ["screenshot"], "full_page": true}`

func TestWhatAPageLooksLike(t *testing.T) {
	b := newGallery(t, map[string]string{"/a": "<p>one<p>two<p>three"})
	b.put("m", looking+`, "notify": ["`+chat+`"]}`)
	b.want("the first check", b.comes("m"), "initial /a")
	if c := b.change(); c.Was != "" || c.Shows == "" || !strings.Contains(string(c.After), `"screenshot":{"digest":"`+c.Shows+`","width":200,"height":160,"read_at":"2026-12-01T`) {
		t.Errorf("the first one: %q, %q, %s", c.Was, c.Shows, c.After)
	}
	b.want("nothing happened", b.comes("m"), "")
	// The picture and the many lines it may show are kept once, and not with each check.
	if p, err := b.store.WatchedPage(t.Context(), "m", b.site+"/a"); err != nil || len(p.Held) > 200 {
		t.Errorf("what is held is %s, %v", p.Held, err)
	}

	b.show(map[string]string{"/a": "<p>one<p>2<p>three"})
	b.want("it looks different", b.comes("m"), "changed /a")
	c := b.change()
	if want := `{"areas":[{"before":{"x":20,"y":60,"width":100,"height":20},"after":{"x":20,"y":60,"width":100,"height":20}}]}`; string(c.Difference) != want {
		t.Errorf("the difference is %s, want %s", c.Difference, want)
	}
	size := func(which string) (width, height int) {
		t.Helper()
		data, kind, err := b.Picture(t.Context(), c, which)
		if err != nil || kind != "image/png" {
			t.Fatalf("%s: %q, %v", which, kind, err)
		}
		p, err := picture.Read(data)
		if err != nil {
			t.Fatal(err)
		}
		return p.Width, p.Height
	}
	for _, which := range []string{Before, After} {
		if w, h := size(which); w != 200 || h != 160 {
			t.Errorf("%s is %d by %d", which, w, h)
		}
	}
	if w, h := size(Difference); w != 480 || h < 2*100 {
		t.Errorf("the difference is shown in %d by %d", w, h)
	}
	b.want("it is told", b.tells(), "chat.example: changed /a")
	if told := b.last.Changes[0]; told.Text != "The page looks different in one place:\n~ 100 × 20, 60 pixels down, 20 across" || b.last.Picture == nil || b.last.Picture.Type != "image/png" {
		t.Errorf("told %q with the picture %v", told.Text, b.last.Picture)
	}

	b.show(map[string]string{"/a": "<p>"})
	b.want("nothing is to be seen", b.comes("m"), "")
	b.want("that is no change", b.stands("m"), "/a failed")
	b.show(map[string]string{"/a": "<p>one<p>2<p>three<p>four"})
	b.want("a line came", b.comes("m"), "changed /a")
	if c := b.change(); !strings.Contains(string(c.Difference), `"before":{"x":0,"y":1`) && !strings.Contains(string(c.Difference), `"height":0`) {
		t.Errorf("the difference is %s", c.Difference)
	}

	b.show(map[string]string{"/a": ""})
	b.comes("m")
	b.want("the page is gone", b.comes("m"), "removed /a not_found")
	gone := b.change()
	if data, _, err := b.Picture(t.Context(), gone, Before); err != nil || len(data) == 0 {
		t.Errorf("what it looked like: %v", err)
	}
	for _, which := range []string{After, Difference} {
		if _, _, err := b.Picture(t.Context(), gone, which); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s of a page that is gone: %v", which, err)
		}
	}
}

// A price beside an image that is another one each time.
func TestAPictureOfWhichTwoReadsDisagree(t *testing.T) {
	b := newGallery(t, map[string]string{"/a": "<p>$20<p>an image<p>below"})
	b.put("m", looking+`, "keep_days": 1}`)
	b.comes("m")
	b.show(map[string]string{"/a": "<p>$25<p>another<p>below|<p>$25<p>a third<p>below"})
	b.want("the price is told", b.comes("m"), "changed /a")
	price := b.change()
	if want := `{"areas":[{"before":{"x":20,"y":20,"width":100,"height":20},"after":{"x":20,"y":20,"width":100,"height":20}}]}`; string(price.Difference) != want {
		t.Errorf("the difference is %s, want %s", price.Difference, want)
	}
	p, err := b.store.WatchedPage(t.Context(), "m", b.site+"/a")
	if err != nil || string(p.Aside) != `[{"reason":"unstable","areas":[{"x":20,"y":60,"width":100,"height":20}]}]` || p.Doubted != "" {
		t.Errorf("set aside: %s, %v", p.Aside, err)
	}
	b.show(map[string]string{"/a": "<p>$25<p>an image<p>below"})
	b.want("what is held is what was told", b.comes("m"), "")
	if p, err := b.store.WatchedPage(t.Context(), "m", b.site+"/a"); err != nil || p.Aside != nil {
		t.Errorf("set aside: %s, %v", p.Aside, err)
	}
	// A picture is there for as long as something names it.
	b.show(map[string]string{"/a": "<p>$30<p>an image<p>below"})
	b.want("another price", b.comes("m"), "changed /a")
	b.now.Advance(25 * time.Hour)
	b.comes("m")
	if _, err := b.store.Picture(t.Context(), price.Was); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the first picture: %v", err)
	}
	if _, err := b.store.Picture(t.Context(), price.Shows); err != nil {
		t.Errorf("the one before the last change: %v", err)
	}
}

func TestAClockInAPicture(t *testing.T) {
	b := newGallery(t, map[string]string{"/a": "<p>one<p>updated 1 hour ago"})
	b.put("m", looking+"}")
	b.comes("m")
	b.show(map[string]string{"/a": "<p>one<p>updated 2 hours ago"})
	b.want("time went by", b.comes("m"), "")
	b.show(map[string]string{"/a": "<p>two<p>updated 3 hours ago"})
	b.want("something else changed", b.comes("m"), "changed /a")
	if got := string(b.change().Difference); strings.Count(got, "before") != 1 {
		t.Errorf("the difference is %s", got)
	}
}

func TestPicturesBesideTextsAndValues(t *testing.T) {
	b := newGallery(t, map[string]string{"/a": "<p>one<p class=x>$20"})
	put := func(page string) {
		b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "page": {`+page+`}}`)
	}
	put(`"formats": ["markdown", "screenshot"]`)
	b.comes("m")
	b.show(map[string]string{"/a": "<p>two<p class=x>$20"})
	b.want("both changed", b.comes("m"), "changed /a")
	if got := string(b.change().Difference); !strings.Contains(got, `"areas":[{`) || !strings.Contains(got, `"text":"two"`) {
		t.Errorf("the difference is %s", got)
	}
	put(`"formats": ["markdown", "screenshot"], "exclude": [".x"]`)
	b.show(map[string]string{"/a": "<p>three<p class=x>$20"})
	b.want("another picture is asked for", b.comes("m"), "initial /a")
	b.show(map[string]string{"/a": "<p>four<p class=x>$20"})
	b.want("it is compared from then on", b.comes("m"), "changed /a")

	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "page": {"formats": ["screenshot"], "fields": {"price": ".x"}}, "notify_when": ["price rises"]}`)
	b.show(map[string]string{"/a": `<p>four</p><b class=x>$20</b>`})
	b.comes("m")
	b.show(map[string]string{"/a": `<p>five</p><b class=x>$20</b>`})
	b.want("no condition is about a picture", b.comes("m"), "(changed /a)")
	b.show(map[string]string{"/a": `<p>six</p><b class=x>$25</b>`})
	b.want("the price rose", b.comes("m"), "changed /a")
}

// A language model is given texts, and judges a change by them.
func TestAPictureThatAModelIsNotShown(t *testing.T) {
	b := newGallery(t, map[string]string{"/a": "<p>$20"})
	m := thinking(b)
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "page": {"formats": ["markdown", "screenshot"]}, "notify_about": "prices"}`)
	b.comes("m")
	b.show(map[string]string{"/a": "<p>$20<p>A quote"})
	b.want("what does not matter", b.comes("m"), "(changed /a)")
	if told := m.Told(); len(told) != 1 || strings.Contains(told[0], "pixels") {
		t.Errorf("the model was told %q", told)
	}
	seen := b.seen
	b.show(map[string]string{"/a": "<p>$20<p style=x>A quote"})
	b.want("another look", b.comes("m"), "changed /a")
	b.want("why", b.verdicts(seen), "Not read by a language model: it is not shown what a page looks like, and nothing else has changed")
}

func TestAPictureThatIsTooLarge(t *testing.T) {
	page := &scrape.Page{Picture: &scrape.Picture{PNG: make([]byte, maxPicture+1)}}
	if _, err := new(Definition).looks(page, ""); !failure.Is(err, failure.TooLarge) || !strings.Contains(err.Error(), "20 MB") {
		t.Error(err)
	}
}

func TestPicturesThatNothingCanBeAskedOf(t *testing.T) {
	b := newGallery(t, nil)
	for _, option := range []string{`"notify_when": ["price falls"]`, `"notify_about": "a price"`, `"notify_summary": true`} {
		_, err := b.Put(t.Context(), "m", []byte(strings.ReplaceAll(looking+", "+option+"}", "@", b.site)))
		if err == nil || !strings.Contains(err.Error(), "markdown") {
			t.Errorf("%s: %v", option, err)
		}
	}
}

func TestASiteOfPictures(t *testing.T) {
	b := newGallery(t, map[string]string{"/": `<p>one<a href="/b">more</a>`, "/b": "<p>two"})
	b.put("m", `{"site": "@/", "schedule": "every 1h", "page": {"formats": ["screenshot"]}}`)
	b.want("the first check", b.comes("m"), "initial /, initial /b")
	b.show(map[string]string{"/b": "<p>three"})
	b.want("one changed", b.comes("m"), "changed /b")
	pages, _, err := b.store.Watched(t.Context(), "m", 0, 10)
	if err != nil || len(pages) != 2 || pages[0].Picture == "" || pages[1].Picture == "" || pages[0].Picture == pages[1].Picture {
		t.Errorf("%v, %v", pages, err)
	}
	if err := b.Delete(t.Context(), "m"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.store.Picture(t.Context(), pages[0].Picture); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("its picture stays: %v", err)
	}
}

// A message arrives without its picture where nothing else helps, rather than not at all.
func TestAPictureThatMayBeInTheWay(t *testing.T) {
	for failed, shown := range map[int]bool{0: true, 2: true, 3: false} {
		b := newGallery(t, map[string]string{"/a": "<p>one"})
		b.put("m", looking+`, "notify": ["`+chat+`"]}`)
		b.comes("m")
		b.show(map[string]string{"/a": "<p>two"})
		b.comes("m")
		b.down = &notify.Error{Reason: "it is down"}
		for range failed {
			b.tells()
			b.now.Advance(time.Hour)
		}
		b.down = nil
		b.want("it is told", b.tells(), "chat.example: changed /a")
		if (b.last.Picture != nil) != shown {
			t.Errorf("after %d attempts: the picture is %v", failed, b.last.Picture)
		}
	}
}

func TestReadingWhatAPageLooksLike(t *testing.T) {
	b := newGallery(t, map[string]string{"/a": "<p>one<p>two"})
	read := func() *Reading {
		t.Helper()
		got, err := b.Read(t.Context(), []byte(strings.ReplaceAll(looking+"}", "@", b.site)))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(); got.Error != nil || strings.Join(got.Content.Taken(), "; ") != "a screenshot of 200 × 120 pixels" {
		t.Errorf("%+v", got)
	}
	b.show(map[string]string{"/a": "<p>"})
	if got := read(); !failure.Is(got.Error, failure.Empty) || got.Content != nil {
		t.Errorf("a page that shows nothing: %+v", got)
	}
}
