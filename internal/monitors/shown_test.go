package monitors

import (
	"context"
	"encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/picture"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/store"
)

const showing = `{"urls": ["@/a"], "schedule": "every 1h", "notify": ["` + chat + `"], "notify_screenshot": true`

// shown is what the last change says of its picture, and what the message about it holds.
func (b *bench) shown() (shown compare.Shown) {
	b.t.Helper()
	if text := b.change().Screenshot; text == nil {
		b.t.Fatal("the change says nothing of a picture")
	} else if err := json.Unmarshal(text, &shown); err != nil {
		b.t.Fatal(err)
	}
	return shown
}

func (b *bench) times(path string) (n int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, p := range b.asked {
		if p == path {
			n++
		}
	}
	return n
}

// A monitor of a text has what changed shown on the page, and reads the page for that once
// more only when somebody is told.
func TestAChangeIsShownOnThePage(t *testing.T) {
	b := newGallery(t, map[string]string{"/a": "<p>Pricing<p>$20 a month<p>5 users"})
	b.put("m", showing+"}")
	b.show(nil)
	b.want("the first check", b.comes("m"), "initial /a")
	b.want("nothing happened", b.comes("m"), "")
	if n := b.times("/a"); n != 2 || b.change().Screenshot != nil || b.change().Shows != "" {
		t.Errorf("without a change the page was read %d times in two checks: %+v", n, b.change())
	}

	b.show(map[string]string{"/a": "<p>Pricing<p>$25 a month<p>5 users"})
	b.want("a price", b.comes("m"), "changed /a")
	if n := b.times("/a"); n != 3 {
		t.Errorf("a page that changed was read %d times, want 3", n)
	}
	if got, want := b.shown(), (compare.Shown{Places: []compare.Place{{X: 20, Y: 60, Width: 100, Height: 20}}}); !slices.Equal(got.Places, want.Places) || got.Error != nil {
		t.Errorf("shown %+v, want %+v", got, want)
	}
	c := b.change()
	page, kind, err := b.Picture(t.Context(), c, After)
	if err != nil || kind != "image/png" {
		t.Fatalf("the page: %q, %v", kind, err)
	}
	if p, err := picture.Read(page); err != nil || p.Width != 200 || p.Height != 160 {
		t.Errorf("the page is %+v, %v", p, err)
	}
	if _, _, err := b.Picture(t.Context(), c, Before); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("before: %v", err)
	}
	if cut, kind, err := b.Picture(t.Context(), c, Difference); err != nil || kind != "image/png" || len(cut) == 0 {
		t.Errorf("cut to it: %q, %v", kind, err)
	}
	b.want("it is told", b.tells(), "chat.example: changed /a")
	if b.last.Picture == nil || b.last.Picture.Change != c.ID || strings.Contains(b.reads(), "No picture") {
		t.Errorf("told %q with the picture %v", b.reads(), b.last.Picture)
	}
	// What is held is the text alone, and what was compared is what it was.
	if p, err := b.store.WatchedPage(t.Context(), "m", b.site+"/a"); err != nil || p.Picture != "" || strings.Contains(string(p.Held), "screenshot") {
		t.Errorf("held is %s, %v", p.Held, err)
	}
	b.want("nothing more", b.comes("m"), "")

	b.show(map[string]string{"/a": "<p>Pricing<p>$25 a month"})
	b.want("a line went", b.comes("m"), "changed /a")
	if got := b.shown(); len(got.Places) != 1 || got.Places[0].Height != 0 || got.Places[0].Y != 80 {
		t.Errorf("shown %+v", got)
	}
}

// Without the option there is no picture, and nothing is read for one.
func TestAChangeWithoutAPicture(t *testing.T) {
	b := newGallery(t, map[string]string{"/a": "<p>one"})
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "notify": ["`+chat+`"]}`)
	b.comes("m")
	b.show(map[string]string{"/a": "<p>two"})
	b.want("it changed", b.comes("m"), "changed /a")
	if c := b.change(); b.times("/a") != 2 || c.Screenshot != nil || c.Shows != "" {
		t.Errorf("read %d times, %+v", b.times("/a"), c)
	}
	b.tells()
	if b.last.Picture != nil || strings.Contains(b.reads(), "picture") {
		t.Errorf("told %q with the picture %v", b.reads(), b.last.Picture)
	}
	b.put("m", showing+"}")
	b.want("the option is no change of the page", b.comes("m"), "")
}

// What nobody is told is not shown.
func TestNoPictureOfWhatIsHeldBack(t *testing.T) {
	b := newGallery(t, map[string]string{"/a": "<p>$20<p>A quote"})
	thinking(b).Verdict = func(c model.Change, _ string, _ bool) *model.Verdict {
		return &model.Verdict{Name: model.FakeName, Matters: new(strings.Contains(c.Text, "$25"))}
	}
	b.put("m", showing+`, "notify_about": "prices"}`)
	b.comes("m")
	b.show(map[string]string{"/a": "<p>$20<p>Another quote"})
	b.want("a quote", b.comes("m"), "(changed /a)")
	if n := b.times("/a"); n != 2 || b.change().Screenshot != nil {
		t.Errorf("read %d times, %s", n, b.change().Screenshot)
	}
	b.show(map[string]string{"/a": "<p>$25<p>Another quote"})
	b.want("a price", b.comes("m"), "changed /a")
	if len(b.shown().Places) != 1 {
		t.Errorf("shown %+v", b.shown())
	}
}

// Whatever there is instead of a picture, the change is told, with the reason.
func TestWhyThereIsNoPicture(t *testing.T) {
	const was, is = "<p>one<p>two", "<p>one<p>three"
	for name, test := range map[string]struct {
		pages string // what each reading of the check gets
		code  failure.Code
		why   string
	}{
		"the page says something else by now": {is + "|" + is + "|" + was, failure.Empty, "nothing of what changed is to be seen"},
		"the site refuses":                    {is + "|" + is + "|403", failure.Refused, "status 403"},
	} {
		b := newGallery(t, map[string]string{"/a": was})
		b.put("m", showing+"}")
		b.comes("m")
		b.show(map[string]string{"/a": test.pages})
		b.want(name, b.comes("m"), "changed /a")
		if got := b.shown(); got.Places != nil || !failure.Is(got.Error, test.code) || !strings.Contains(got.Error.Message, test.why) {
			t.Errorf("%s: shown %+v", name, got)
		}
		if c := b.change(); c.Shows != "" || len(c.After) == 0 {
			t.Errorf("%s: %+v", name, c)
		}
		if _, _, err := b.Picture(t.Context(), b.change(), Difference); !errors.Is(err, store.ErrNotFound) {
			t.Errorf("%s: the picture: %v", name, err)
		}
		b.want("it is told", b.tells(), "chat.example: changed /a")
		if got := b.reads(); b.last.Picture != nil || !strings.Contains(got, "No picture: ") || !strings.Contains(got, test.why) || !strings.Contains(got, "+ three") {
			t.Errorf("%s: a person reads %q", name, got)
		}
		b.want("the page stands as it does", b.stands("m"), "/a changed")
	}
}

// A slow browser takes its time over a picture, as the clock has it. The page itself it shows
// at once: while the clock moves on for the picture of one page, the request for another one is
// taken for a silent one, which has Chromium asked too.
type slow struct {
	scrape.Browser
	mu    sync.Mutex
	takes func()
	asked []string
}

func (l *slow) Show(ctx context.Context, v scrape.View) (*scrape.Rendering, error) {
	if v.Image {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.asked = append(l.asked, v.URL.Path)
		l.takes()
	}
	return l.Browser.Show(ctx, v)
}

// The pictures of a check have a minute together, for its messages wait for them.
func TestPicturesHaveAMinute(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "<p>one", "/b": "<p>one", "/c": "<p>one"})
	l := &slow{Browser: &scrape.Fake{Client: b.crawler.Client}, takes: func() { b.now.Advance(35 * time.Second) }}
	b.crawler.Reader = scrape.NewReader(b.crawler.Client, l)
	b.put("m", `{"urls": ["@/a", "@/b", "@/c"], "schedule": "every 1h", "notify_screenshot": true}`)
	b.comes("m")
	seen := b.seen
	b.show(map[string]string{"/a": "<p>two", "/b": "<p>two", "/c": "<p>two"})
	b.want("all changed", b.comes("m"), "changed /a, changed /b, changed /c")
	changes, err := b.store.Changes(t.Context(), "m", nil, seen, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	var there, none int
	for _, c := range changes {
		if strings.Contains(string(c.Screenshot), `"places":[{`) {
			there++
		} else if strings.Contains(string(c.Screenshot), `"code":"timeout"`) {
			none++
		}
	}
	if there != 2 || none != 1 || len(l.asked) != 2 {
		t.Errorf("%d pictures and %d reasons after %q", there, none, l.asked)
	}
}

// A check that is interrupted while a picture is taken is made again.
func TestAPictureThatIsInterrupted(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "<p>one"})
	ctx, cancel := context.WithCancel(t.Context())
	l := &slow{Browser: &scrape.Fake{Client: b.crawler.Client}, takes: cancel}
	b.crawler.Reader = scrape.NewReader(b.crawler.Client, l)
	b.put("m", showing+"}")
	b.comes("m")
	b.show(map[string]string{"/a": "<p>two"})
	b.now.Advance(time.Hour)
	b.check(ctx, b.monitor("m"))
	b.want("nothing is recorded", b.found("m"), "")
	l.takes = func() {}
	b.want("the change is still there", b.comes("m"), "changed /a")
	if len(b.shown().Places) != 1 {
		t.Errorf("shown %+v", b.shown())
	}
}

// What no browser shows as a page is watched, and its user is told that there are no
// pictures of it.
func TestNoPictureOfWhatIsNoPage(t *testing.T) {
	const warning = "a picture is taken of web pages, and this is none, so its changes are told without one"
	b := newGallery(t, map[string]string{"/v1.json": `{"price":20}`, "/a": "<p>one"})
	definition := `{"urls": ["@/v1.json", "@/a"], "schedule": "every 1h", "notify_screenshot": true}`
	b.put("m", definition)
	b.comes("m")
	warned := func(path string) string {
		p, err := b.store.WatchedPage(t.Context(), "m", b.site+path)
		if err != nil {
			t.Fatal(err)
		}
		return p.Warnings.String()
	}
	b.want("JSON", warned("/v1.json"), warning)
	b.want("a page", warned("/a"), "")
	b.show(map[string]string{"/v1.json": `{"price":25}`})
	b.want("a price", b.comes("m"), "changed /v1.json")
	if got := b.shown(); !failure.Is(got.Error, failure.UnsupportedType) || b.times("/v1.json") != 2 {
		t.Errorf("shown %+v after %d readings", got, b.times("/v1.json"))
	}
	b.want("it is said each time", warned("/v1.json"), warning)
	got, err := b.Read(t.Context(), []byte(strings.ReplaceAll(definition, "@", b.site)))
	if err != nil || got.Warnings.String() != warning || got.Warnings[0].Code != failure.WarnScreenshot {
		t.Errorf("a trial says %+v, %v", got, err)
	}
}

// A page that is asked for as its user says is asked for so for its picture too, and always
// in the browser.
func TestHowAPictureIsAskedFor(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "<p>one<p class=x>two"})
	var asked []scrape.Options
	l := &slow{takes: func() {}}
	l.Browser = asking{&scrape.Fake{Client: b.crawler.Client}, &asked}
	b.crawler.Reader = scrape.NewReader(b.crawler.Client, l)
	b.put("m", showing+`, "page": {"browser": "never", "include": [":contains('one')"], "headers": {"X-Key": "k"}, "languages": ["de"], "timeout": "20s", "consent_banners": true}}`)
	b.comes("m")
	b.show(map[string]string{"/a": "<p>one more<p class=x>two"})
	b.want("it changed", b.comes("m"), "changed /a")
	if len(asked) != 1 {
		t.Fatalf("the browser was asked %d times", len(asked))
	}
	if o := asked[0]; !o.FullPage || !o.Texts || o.Include != nil || o.Headers["X-Key"] != "k" || !slices.Equal(o.Languages, []string{"de"}) || o.Timeout != 20*time.Second || !o.Banners {
		t.Errorf("asked with %+v", o)
	}
	if len(b.shown().Places) != 1 {
		t.Errorf("shown %+v", b.shown())
	}
}

// asking notes what a browser is asked for.
type asking struct {
	scrape.Browser
	all *[]scrape.Options
}

func (a asking) Show(ctx context.Context, v scrape.View) (*scrape.Rendering, error) {
	*a.all = append(*a.all, *v.Options)
	return a.Browser.Show(ctx, v)
}

func TestWhatNoPictureCanBeTakenOf(t *testing.T) {
	b := newGallery(t, nil)
	for option, want := range map[string]string{
		`"page": {"formats": ["screenshot"]}`:                               "its messages hold a picture already",
		`"page": {"formats": ["markdown", "screenshot"]}`:                   "its messages hold a picture already",
		`"page": {"body": "q=a"}`:                                           "POST",
		`"page": {"method": "POST"}`:                                        "POST",
		`"page": {"fields": {"price": {"path": "price"}}}`:                  "JSON",
		`"page": {"entries": {"path": "", "fields": {"a": {"path": "a"}}}}`: "JSON",
		`"page": {"entries": {}}`:                                           "feed",
	} {
		_, err := b.Try(t.Context(), "m", []byte(strings.ReplaceAll(showing+", "+option+"}", "@", b.site)))
		if !failure.Is(err, failure.InvalidRequest) || !strings.HasPrefix(failure.Of(err).Message, "notify_screenshot: ") || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want one about %s", option, err, want)
		}
	}
	for _, option := range []string{`"page": {"browser": "never"}`, `"page": {"product": true}`, `"page": {"fields": {"rating": {"selector": "script", "path": "a"}}}`} {
		if _, err := b.Try(t.Context(), "m", []byte(strings.ReplaceAll(showing+", "+option+"}", "@", b.site))); err != nil {
			t.Errorf("%s: %v", option, err)
		}
	}
	without := newBench(t, nil)
	if _, err := without.Try(t.Context(), "m", []byte(strings.ReplaceAll(showing+"}", "@", b.site))); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "--browser-path") {
		t.Errorf("without a browser: %v", err)
	}
}

// Several pages that changed are told in one message, with the picture of the first that has
// one.
func TestThePictureOfOneOfSeveral(t *testing.T) {
	b := newGallery(t, map[string]string{"/a": "<p>one", "/b": "<p>one", "/c": "<p>one"})
	b.put("m", `{"urls": ["@/a", "@/b", "@/c"], "schedule": "every 1h", "notify": ["`+chat+`", "gotify://gotify.example/AbcToken123"], "notify_screenshot": true}`)
	b.comes("m")
	b.show(map[string]string{"/a": "<p>two|<p>two|<p>one", "/b": "<p>two", "/c": "<p>two"})
	b.comes("m")
	b.tells()
	if b.last.Changes == nil || len(b.last.Changes) != 3 {
		t.Fatalf("told of %+v", b.last.Changes)
	}
	changes, err := b.store.Changes(t.Context(), "m", nil, 0, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range changes {
		if c.Kind == store.PageChanged && strings.HasSuffix(c.URL, "/a") != strings.Contains(string(c.Screenshot), `"error"`) {
			t.Errorf("%s: %s", c.URL, c.Screenshot)
		}
	}
}
