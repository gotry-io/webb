// Package scrape reads one page (docs/design/reading.md): it chooses between a request
// and Chromium, and makes the formats and values asked for of what came.
package scrape

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/document"
	"github.com/gotry-io/webb/internal/extract"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/model"
	"github.com/gotry-io/webb/internal/session"
	"github.com/gotry-io/webb/internal/wire"
)

// A Document is a page as it was asked for. Its JSON is the API's.
type Document struct {
	URL         string    `json:"url"`       // as it was asked for
	FinalURL    string    `json:"final_url"` // empty for a file, whose status is 0
	Status      int       `json:"status"`
	ContentType string    `json:"content_type,omitempty"`
	ReadAt      time.Time `json:"read_at"`
	content.Metadata
	PageCount  int            `json:"page_count,omitempty"` // of the whole document, when it is a PDF
	Markdown   *string        `json:"markdown,omitzero"`    // nil when it was not asked for
	HTML       string         `json:"html,omitempty"`
	Raw        string         `json:"raw,omitempty"`
	Links      []content.Link `json:"links,omitzero"` // empty and not nil when a page has none
	Screenshot PNG            `json:"screenshot,omitempty"`

	Product *extract.Product `json:"product,omitzero"`
	Fields  extract.Values   `json:"fields,omitzero"`
	Entries []extract.Values `json:"entries,omitzero"` // empty and not nil when there are none

	Model *model.Said `json:"model,omitzero"` // what a language model made of the page

	Ways     []failure.Way `json:"ways,omitzero"`     // that were tried, of a list of proxies; by the last it was read
	Identity Identity      `json:"identity,omitzero"` // under which it was read, when that is not webb's

	ConsentBanner string `json:"consent_banner,omitempty"` // that was left out, as a selector

	Blocked []string `json:"blocked,omitempty"` // hosts that it asked for in Chromium and was kept from

	Session  string           `json:"session,omitempty"` // that it was read with
	Warnings failure.Warnings `json:"warnings,omitzero"`
}

// An Unread is a page that could not be read, as the API and the command line give it among
// others that were.
type Unread struct {
	URL    string         `json:"url"`
	ReadAt time.Time      `json:"read_at"`
	Error  *failure.Error `json:"error"`
}

// Text is the Markdown, empty when it is or when none was asked for.
func (d *Document) Text() string {
	if d.Markdown == nil {
		return ""
	}
	return *d.Markdown
}

// A PNG is a data URL in JSON.
type PNG []byte

const dataURL = "data:image/png;base64,"

func (p PNG) MarshalText() ([]byte, error) {
	if len(p) == 0 {
		return nil, nil
	}
	return base64.StdEncoding.AppendEncode([]byte(dataURL), p), nil
}

func (p *PNG) UnmarshalText(text []byte) (err error) {
	text, ok := bytes.CutPrefix(text, []byte(dataURL))
	if !ok {
		return errors.New("a screenshot is no data URL of a PNG")
	}
	*p, err = base64.StdEncoding.AppendDecode(nil, text)
	return err
}

// A Page is a document, and what a crawl and a monitor need of it.
type Page struct {
	Document
	Anchors  []content.Link
	Keys     []string        // what tells each of the entries from the others, in their order
	Original []byte          // the response as it was served, or as Chromium rendered it
	Whole    bool            // its main content is all but its frame
	Picture  *Picture        // nil when none was asked for
	Lines    []content.Found // what each text and pattern of a choice of lines finds

	// Missing is why Chromium could not add what the page's scripts do, nil when it could
	// or when there is none.
	Missing *failure.Error
	// AsSent is whether Chromium showed what the server had sent already, as far as it was
	// asked for.
	AsSent bool
	// Sent is, of a page for a comparison that is AsSent, a digest of what the server sent.
	Sent string
	// Unseen is whether that was known by Options.Sent, and Chromium not asked.
	Unseen bool
	// Bare is whether it is what the server sent, though Chromium was asked, which showed much
	// less. What the page's scripts add may be missing.
	Bare bool
}

// A View is a page asked of Chromium.
type View struct {
	URL       *url.URL
	Options   *Options
	Languages []string
	Image     bool           // a screenshot is wanted
	Session   *session.Visit // nil for none
	Client    *fetch.Client  // whose way out it takes, the browser's own when nil
	Own       bool           // it is asked for under the browser's own name, and not webb's

	// Answers is called when the site begins to answer, if it is not nil.
	Answers func()

	// Go waits until the page is known to be wanted, nil when it is.
	Go func(context.Context) error
}

// Wait is called once a tab is open for the page, before the site is asked. Its error ends the
// showing.
func (v View) Wait(ctx context.Context) error {
	if v.Go == nil {
		return nil
	}
	return v.Go(ctx)
}

// A Rendering is a page as Chromium shows it.
type Rendering struct {
	fetch.Response          // the page's document, its body as rendered
	Picture        *Picture // nil when none was asked for

	// Hosts of the same domain that the page wanted data from and the session does not
	// name, so that it was a stranger there, and those that let no stranger in.
	Unnamed, Denied []string

	Banner  string   // the consent banner that is left out of it, as a selector
	Blocked []string // the hosts that it asked for and was kept from

	Lack Lack // of what could have brought the page's text

	// Unfinished are the actions that ended at their number where the page went on, each
	// with what that means.
	Unfinished []string

	// Forget has the next reading ask the sites again for the scripts that this one was given
	// from what is kept. It is called when the page does not hold what was asked for.
	Forget func()
}

// A Picture is what a page looks like.
type Picture struct {
	PNG   []byte
	Lines []Line   // what it says, a line for each block, or for each text where Options.Texts is set
	Lacks []string // what is not in it, in sentences
}

// A Line is a text of a page and where in the picture it is.
type Line struct {
	Text   string `json:"text"`
	On     bool   `json:"on"` // it goes on where the one before ended, as those do that are a word together
	X      int    `json:"x"`
	Y      int    `json:"y"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
}

// A Browser shows pages in Chromium. A page that could not be shown is a failure.
type Browser interface {
	// Turn waits until one more page may be open. batch is one of the pages of a crawl or a
	// monitor, which nobody waits for alone. done is called when it is closed.
	Turn(ctx context.Context, batch bool) (done func(), err error)
	// Spare is a turn for a page that may not need one: only when a place is free at once, and
	// done is nil when none is. asked receives when another page waits for a place, which this
	// one is to give back then.
	Spare() (done func(), asked <-chan struct{})
	// Show waits for the view's Wait before it asks the site.
	Show(ctx context.Context, v View) (*Rendering, error)
}

// A Reader reads pages.
type Reader struct {
	Sessions Sessions // nil when there are none

	client    *fetch.Client
	browser   Browser
	documents document.Reader
	large     *content.Large
	silence   time.Duration // silence, and less in tests
	plains    plains
	names     fetch.Order    // which hosts let in the browser under its own name, and not webb
	showings  sync.WaitGroup // those that end after their page was given
}

// NewReader returns a Reader. browser is nil when there is no Chromium.
func NewReader(c *fetch.Client, b Browser) *Reader {
	return &Reader{client: c, browser: b, large: content.NewLarge(), silence: silence}
}

// Browses reports whether there is a Chromium.
func (r *Reader) Browses() bool { return r.browser != nil }

// Close waits for the pages that are still shown to nobody, and lets go of what reading
// documents holds.
func (r *Reader) Close() {
	r.showings.Wait()
	r.documents.Close()
}

// patience is how long Chromium may take for a page of which there is a plain reading, and
// silence how long a host may take to begin an answer before Chromium asks it too, or a third
// of the page's time when that is less.
const (
	patience = 30 * time.Second
	silence  = 10 * time.Second
)

// Why a page is read without Chromium.
const (
	noBrowser = "no Chrome or Chromium was found; install one, or name it with --browser-path"
	posted    = "what is sent with POST is sent without one; read the form's page, with actions that fill it in and click"
)

// Read reads the page at an address with options that were compiled.
func (r *Reader) Read(ctx context.Context, at string, o Options) (*Page, error) {
	u, err := address.Parse(at)
	if err != nil {
		return nil, err
	}
	o.hosts, o.places = fetch.NewWaited(r.client.Clock()), fetch.NewWaited(r.client.Clock())
	page, err := r.byWays(o.hosts.In(ctx), u, o)
	if err != nil {
		o.explain(err)
		return nil, err
	}
	strange(u, page)
	page.URL, page.ReadAt = at, r.client.Clock().Now().UTC().Truncate(time.Millisecond)
	return page, nil
}

// explain has a failure of a page that took longer than allowed say how much of the time went
// by in line, which is not the site's doing.
func (o *Options) explain(err error) {
	f := failure.Of(err)
	if f == nil || f.Code != failure.Timeout {
		return
	}
	host, browser := o.hosts.Time().Round(time.Second), o.places.Time().Round(time.Second)
	switch {
	case host > 0 && browser > 0:
		f.Add("; %s went by waiting for a turn to ask the site, and %s for one in the browser", wire.Duration(host), wire.Duration(browser))
	case host > 0:
		f.Add("; %s went by waiting for a turn to ask the site", wire.Duration(host))
	case browser > 0:
		f.Add("; %s went by waiting for a turn in the browser", wire.Duration(browser))
	}
}

// Remake makes a page of a response that was kept, as reading it with these options would
// have then. at is the address that was asked for.
func (r *Reader) Remake(ctx context.Context, at string, resp *fetch.Response, o Options) (page *Page, err error) {
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	defer broken(&page, &err)
	if page, _, err = r.document(ctx, at, resp, nil, o); err != nil {
		return nil, err
	}
	page.URL, page.ReadAt = at, resp.At
	return page, nil
}

// File makes a page of what a file holds, or of what else a person has under a name. The
// options are ones that passed ForFile.
func (r *Reader) File(ctx context.Context, name string, body []byte, o Options) (page *Page, err error) {
	ctx, cancel := context.WithTimeout(ctx, o.Timeout)
	defer cancel()
	defer broken(&page, &err)
	at := r.client.Clock().Now().UTC().Truncate(time.Millisecond)
	page, h, err := r.document(ctx, "", &fetch.Response{Type: types[strings.ToLower(filepath.Ext(name))], Body: body, At: at}, nil, o)
	if err != nil {
		return nil, err
	}
	if h.Shell {
		page.warn(failure.WarnBrowser, "a file is read without a browser, and the page seems to need its scripts to show its content")
	}
	page.URL, page.ReadAt = name, at
	return page, nil
}

// types are what the names of files say of them that is not to be seen from what they hold.
var types = map[string]string{
	".csv": "text/csv", ".tsv": "text/tab-separated-values", ".md": "text/markdown", ".markdown": "text/markdown", ".txt": "text/plain",
}

// broken is deferred where a page is read. Pages are anything, and what one of them breaks
// ends with it.
func broken(page **Page, err *error) {
	if p := recover(); p != nil {
		*page, *err = nil, failure.New(failure.Internal, "webb failed on this page: %s", failure.Said(fmt.Sprint(p)))
	}
}

// read counts what is spent on the page towards its time. Waiting for a turn of
// Chromium's is not, which is webb's own doing: a page is not slow because others are
// being read.
func (r *Reader) read(all context.Context, u *url.URL, o Options) (page *Page, err error) {
	began := r.client.Clock().Now()
	ctx, cancel := context.WithTimeout(all, o.Timeout)
	defer cancel()
	defer broken(&page, &err)
	if o.visit, err = r.visits(all, u, o); err != nil {
		return nil, err
	}
	stays := "" // what a proxy that leads out in many places goes by to keep to one
	if o.visit != nil {
		stays = session.Place(o.visit.Hosts())
	}
	client, err := r.client.By(o.way, stays)
	if err != nil {
		return nil, err
	}
	if _, err := client.Out(o.Block, u); err != nil {
		return nil, err
	}
	o.client = client
	stores := false // what only a browser can hand over
	if o.visit != nil {
		defer func() { r.leaves(all, o.visit, page, err) }()
		stores = o.Browser == Auto && o.visit.Stores(u)
	}
	without := "" // why there is no browser for it
	switch {
	case r.browser == nil:
		without = noBrowser
	case o.Posted() != "":
		without = posted
	}
	if o.own || o.Browser == Always || o.needsBrowser() || stores && without == "" {
		if r.browser == nil {
			return nil, failure.New(failure.Browser, "this needs a browser, and %s", noBrowser)
		}
		return r.show(all, u, o)
	}
	may, host := o.Browser == Auto && without == "", u.Hostname()
	asking, answered := context.WithCancel(ctx)
	defer answered()
	q := o.request(u)
	var shows *showing
	if may {
		// The answer to a session may renew it, and Chromium begins with it.
		early := !o.Batch && !filed(u) && !r.plains.has(host) && o.visit == nil
		known := o.Sent != "" || o.Sites.proven(host)
		shows = r.beside(all, u, o, began, early, answered)
		defer shows.end()
		q.Silence, q.Silent = min(r.silence, o.Timeout/3), func() { shows.ask(true) }
		if !known { // else the page is asked for once it is seen to be another one
			q.Arrives = shows.arrives(&content.Scout{})
		}
	}
	resp, err := client.Get(asking, q)
	if err != nil && shows != nil && shows.isAsked() {
		if shown, _, again := shows.wait(all, false); again == nil {
			return shown, nil
		}
		return nil, err
	}
	if o.visit != nil {
		err = welcome(o.visit, u, resp, err)
	}
	if err == nil {
		err = gate(u, resp)
	}
	if err != nil {
		if may && failure.Is(err, failure.Refused, failure.Challenge, failure.HTTPError, failure.Network, failure.Session) {
			if o.visit != nil && unwelcome(err) && !shows.isAsked() {
				anew, wrong := r.visits(all, u, o)
				if wrong != nil {
					return nil, wrong
				}
				o.visit, shows.o.visit = anew, anew
			}
			shows.ask(false)
			if shown, _, again := shows.wait(all, false); again == nil {
				return shown, nil
			}
		}
		return nil, err
	}
	page, plain, err := r.document(ctx, u.String(), resp, nil, o)
	if page != nil && stores {
		page.warn(failure.WarnSession, "the session has local storage for this page too, which only a browser can use, and "+without)
	}
	needs := plain.Scripts || plain.Frames
	if may && !filed(u) {
		r.plains.set(host, !needs)
	}
	switch {
	case !needs || o.Browser == Never:
		return page, err
	case !may:
		if page != nil && plain.Shell {
			page.warn(failure.WarnBrowser, "the page seems to need a browser to show its content, and "+without)
		}
		if f := failure.Of(err); f != nil && f.Code == failure.Empty {
			f.Add("; a browser may show what is missing, and " + without)
		}
		return page, err
	}
	if page != nil && !plain.Shell && !plain.Frames && !shows.isAsked() && o.Sites.whole(host, plain.Traits) {
		return page, nil
	}
	if page != nil && o.Sent != "" && !plain.Shell && !shows.isAsked() && page.sent(plain) == o.Sent {
		page.AsSent, page.Sent, page.Unseen = true, o.Sent, true
		return page, nil
	}
	shows.ask(false)
	return r.fuller(all, shows, page, plain, o)
}

// sent is a digest of what a plain reading holds of what was asked for, and of what the page is
// built of: another script can add what the one before did not.
func (p *Page) sent(plain held) string {
	h := sha256.New()
	if err := json.MarshalWrite(h, []any{p.Text(), p.Product, p.Fields, p.Entries, plain.Traits}, json.Deterministic(true)); err != nil {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))
}

// fuller waits for Chromium to show a page that was read plainly and holds scripts, and
// returns the reading that holds more. page is nil when the plain one does not hold what was
// asked for.
func (r *Reader) fuller(ctx context.Context, shows *showing, page *Page, plain held, o Options) (*Page, error) {
	useful := page != nil && (!plain.Shell || o.Formats == nil)
	shown, seen, err := shows.wait(ctx, useful)
	if err != nil {
		// A page whose scripts lead to a login is not what the plain one makes it seem.
		if f := failure.Of(err); useful && f != nil && f.Code != failure.Session {
			page.Missing = f
			what := "scripts add"
			if !plain.Scripts {
				what = "frames hold"
			}
			page.warn(failure.WarnBrowser, "what the page's "+what+" may be missing: "+f.Own())
			return page, nil
		}
		return nil, err
	}
	values := page != nil && reflect.DeepEqual(page.Product, shown.Product) && reflect.DeepEqual(page.Fields, shown.Fields) && reflect.DeepEqual(page.Entries, shown.Entries)
	o.Sites.compared(shows.u.Hostname(), plain.Traits, values && alike(plain.Letters, seen.Letters))
	if shown.AsSent = values && page.Text() == shown.Text(); shown.AsSent && o.Lines {
		shown.Sent = page.sent(plain)
	}
	if useful && plain.over(seen) {
		page.Blocked, page.Bare = shown.Blocked, true
		return page, nil
	}
	return shown, nil
}

func (r *Reader) show(ctx context.Context, u *url.URL, o Options) (*Page, error) {
	page, _, err := r.look(ctx, u, o, func() time.Duration { return o.Timeout })
	return page, err
}

// look reads a page in Chromium when it is its turn. left is the time it has from then on.
func (r *Reader) look(ctx context.Context, u *url.URL, o Options, left func() time.Duration) (*Page, held, error) {
	waited, leaves := o.try.waits(), o.places.Stands()
	done, err := r.browser.Turn(ctx, o.Batch)
	waited()
	leaves()
	if err != nil {
		return nil, held{}, err
	}
	defer done()
	return r.open(ctx, u, o, left(), nil)
}

// open reads a page in Chromium, where it has its turn, within a time. wanted, when it is not
// nil, is waited for before the site is asked.
func (r *Reader) open(ctx context.Context, u *url.URL, o Options, within time.Duration, wanted func(context.Context) error) (*Page, held, error) {
	ctx, cancel := context.WithTimeout(ctx, within)
	defer cancel()
	shown, err := r.browser.Show(ctx, View{URL: u, Options: &o, Languages: o.Languages, Image: o.wants(Screenshot), Session: o.visit, Client: o.client, Own: o.own, Answers: o.try.answers, Go: wanted})
	if o.visit != nil {
		var resp *fetch.Response
		if shown != nil {
			resp = &shown.Response
		}
		err = welcome(o.visit, u, resp, err)
	}
	if err == nil {
		err = gate(u, &shown.Response)
	}
	if err != nil {
		return nil, held{}, err
	}
	page, h, err := r.document(ctx, u.String(), &shown.Response, shown, o)
	shown.Lack.Explain(err)
	if err != nil && shown.Forget != nil {
		shown.Forget()
	}
	if page != nil {
		if h.Shell && len(shown.Lack.parts()) > 0 {
			page.warn(failure.WarnBrowser, "the page shows hardly any text, and parts of it did not come, which may hold more")
		}
		for _, text := range shown.Unfinished {
			page.warn(failure.WarnAction, text)
		}
	}
	return incomplete(shown, page, h, err)
}

// A Lack is what was not there of a page when it was read, among what could have brought its
// text: scripts, data, and the pages of its frames.
type Lack struct {
	Lost []string // what failed, each as its host and what became of it
	Late []string // the hosts of what was not there yet, after all the time that it has
	Busy bool     // the page's scripts were still at work, after all the time that they have
}

// Explain makes a failure of a page that lacks something say what the page itself lacked, when
// it did: one that shows nothing because its script did not come is not an empty one, and one
// more reading may well find it whole. An action waits for its element by itself, so that only
// what failed explains why that is not there.
func (l Lack) Explain(err error) {
	f := failure.Of(err)
	switch {
	case f == nil || f.Code != failure.Empty && f.Code != failure.Action:
	case len(l.Lost) > 0 || f.Code == failure.Empty && len(l.Late) > 0:
		f.Code = failure.Network
		f.Add("; parts of the page did not come, which may hold what is missing: %s", failure.Said(strings.Join(l.parts(), ", ")))
	case f.Code == failure.Empty && l.Busy:
		f.Code = failure.Timeout
		f.Add("; the page's scripts were still at work when it was read, and may bring it")
	}
}

// parts are those that were not there, each as its host and what became of it.
func (l Lack) parts() []string {
	all := slices.Clone(l.Lost)
	for _, host := range l.Late {
		all = append(all, host+" (still awaited)")
	}
	return all
}

// held is what a response turned out to hold, whichever formats are asked for.
type held struct {
	Scripts bool // scripts that may change the page
	Shell   bool // scripts and next to no text
	Frames  bool // frames of its own that a browser fills
	Letters int  // of the content's text
	Fields  int  // that hold something, and a product's values
	Entries int

	Traits []string // what the page is built of, for a crawl
}

// over reports whether a plain reading holds more than what Chromium showed. The values
// asked for decide, and the text when they are as many.
func (h held) over(shown held) bool {
	if h.Fields != shown.Fields {
		return h.Fields > shown.Fields
	}
	if few, many := min(h.Entries, shown.Entries), max(h.Entries, shown.Entries); many > few+few/4 {
		return h.Entries == many
	}
	return h.Letters > shown.Letters+shown.Letters/4
}

// warn adds what a reader of the page should know.
func (p *Page) warn(code failure.WarningCode, message string) { p.Warnings.Add(code, message) }

// document makes the formats of a response, and takes the values from it. at is the address
// that was asked for. shown is what Chromium knows beside the response, nil without it.
func (r *Reader) document(ctx context.Context, at string, resp *fetch.Response, shown *Rendering, o Options) (*Page, held, error) {
	if shown == nil {
		shown = &Rendering{}
	}
	ctx, end := r.large.Begin(ctx)
	defer end()
	body, contentType, pages, warnings := resp.Body, resp.Type, 0, failure.Warnings(nil)
	kind := document.KindOf(body, contentType)
	var unmade error // why the document is no page
	if kind != "" {
		p, err := r.documents.Read(ctx, body, kind, document.Options{Pages: o.pages, Marks: !o.Lines})
		f := failure.Of(err)
		switch {
		case err == nil:
			body, contentType, pages = p.HTML, "text/html; charset=utf-8", p.Pages
			if len(p.Pictures) > 0 {
				warnings.Add(failure.WarnNoText, "the PDF holds no text on "+ranges(p.Pictures)+"; what is an image is not read")
			}
		case f != nil && f.Code == failure.TooLarge && kind.Text() && o.Formats == nil:
			unmade = f // the rules may read the document as it is
		default:
			if f != nil {
				f.Status = resp.Status
			}
			return nil, held{}, err
		}
	}
	c, err := &content.Content{}, unmade
	if unmade == nil {
		o.selection.Whole, o.selection.Lines, o.selection.Files = o.Whole, o.Lines || o.choice != nil, o.Files && o.wants(Markdown)
		o.selection.Banners, o.selection.Traits = o.Banners, o.Sites != nil || o.Lines
		o.selection.NoMarkdown, o.selection.NoHTML, o.selection.NoLinks = !o.wants(Markdown), !o.wants(HTML), !o.wants(Links)
		if o.Banner != "" {
			o.selection.Banner, _ = content.ParseSelector(o.Banner) // nil for one that only a browser knows
		}
		c, err = content.Of(ctx, body, contentType, resp.URL, o.selection, o.InlineImages)
	}
	switch {
	case err == nil:
	case o.Formats == nil && ctx.Err() == nil:
		c = &content.Content{} // the rules may know what to do with what is no page
	default:
		return nil, held{}, err
	}
	h := held{Scripts: c.Scripts && kind == "", Shell: c.Shell, Frames: c.Unfinished && kind == "", Letters: c.Letters, Traits: c.Traits}
	page := &Page{Anchors: c.Anchors, Original: resp.Body, Whole: c.Whole, Document: Document{
		FinalURL: resp.URL, Status: resp.Status, ContentType: resp.Type, Metadata: c.Metadata, PageCount: pages, ConsentBanner: shown.Banner, Blocked: shown.Blocked, Warnings: warnings,
	}}
	if c.Empty && (o.wants(Markdown) || o.wants(HTML) || o.wants(Links)) {
		what := "the page holds no content"
		if kind == document.PDF {
			what = "the PDF holds no text; its pages may be images, whose text webb does not recognize"
		}
		if len(o.Include) > 0 {
			what = "no element of the page matches include, or those that do hold nothing"
		}
		if shown.Banner != "" && len(o.Include) == 0 {
			return nil, h, failure.New(failure.Empty, "the page holds nothing beside its consent banner, %s; %s", failure.Said(shown.Banner), answering).WithStatus(resp.Status)
		}
		f := failure.New(failure.Empty, "%s", what)
		if c.Elsewhere != "" && len(o.Include) == 0 {
			f = failure.New(failure.Empty, "the page holds nothing but a frame, and what that shows is to be read by its own address: %s", failure.Said(c.Elsewhere))
		}
		return nil, h, lacking(f.WithStatus(resp.Status), at, resp.URL)
	}
	if c.File && o.choice.Includes() {
		return nil, h, failure.New(failure.UnsupportedType, "webb cannot read a file of this type, and it has no lines to include").WithStatus(resp.Status)
	}
	if c.File {
		page.warn(failure.WarnUnsupportedType, "webb cannot read a file of this type, and compares only its size and checksum")
	}
	if o.wants(Markdown) {
		if err := page.choose(ctx, c.Markdown, o.choice); err != nil {
			return nil, h, err
		}
	}
	if o.wants(HTML) {
		page.HTML = c.HTML
	}
	if o.wants(Raw) {
		if len(resp.Body) == 0 {
			return nil, h, failure.New(failure.Empty, "the answer holds nothing").WithStatus(resp.Status)
		}
		if kind != "" && !kind.Text() {
			page.Raw = string(body)
		} else {
			page.Raw = content.UTF8(resp.Body, resp.Type)
		}
	}
	if o.wants(Links) {
		page.Links = append([]content.Link{}, c.Links...)
	}
	if shown.Banner != "" && c.Shell {
		page.warn(failure.WarnConsent, "the page holds hardly any text beside its consent banner, and may wait for the answer; "+answering)
	}
	if picture := shown.Picture; picture != nil {
		page.Picture = picture
		page.Screenshot = picture.PNG
		for _, lack := range picture.Lacks {
			page.warn(failure.WarnScreenshot, lack)
		}
	}
	if o.extraction != nil {
		got, err := o.extraction.Of(ctx, extract.Response{Body: resp.Body, Type: resp.Type, Asked: at}, extract.Response{Body: body, Type: contentType, Err: unmade}, resp.URL)
		if f := failure.Of(err); f != nil {
			f.Status = resp.Status
			if f.Code != failure.Empty {
				h.Scripts, h.Frames = false, false // the page is not of the kind the rules are for, which a browser does not change
			}
			lacking(f, at, resp.URL)
		}
		if err != nil {
			return nil, h, err
		}
		page.Product, page.Fields, page.Entries, page.Keys = got.Product, got.Fields, got.Entries, got.Keys
		h.Fields, h.Entries = got.Product.Values().Held()+got.Fields.Held(), len(got.Entries)
		page.Warnings = append(page.Warnings, got.Warnings...)
	}
	return page, h, nil
}

// lacking has a failure say where the address led, when that is another page than was asked
// for: it often is why the page lacks something, as with a product that is gone.
func lacking(f *failure.Error, asked, at string) *failure.Error {
	from, err := url.Parse(asked)
	if to, failed := url.Parse(at); at != "" && err == nil && failed == nil && place(from) != place(to) {
		f.Add("; the address led to %s", failure.Said(at))
	}
	return f
}

// place is an address without what sites add to one of theirs, or take from it.
func place(u *url.URL) string {
	return strings.TrimPrefix(u.Hostname(), "www.") + strings.TrimRight(u.EscapedPath(), "/")
}

// choose gives the page those lines of its Markdown that count. That no line has what is to be
// included is an answer, and that nothing is left of a page is none.
func (p *Page) choose(ctx context.Context, markdown string, lines *content.Choice) (err error) {
	p.Markdown = &markdown
	if lines == nil {
		return nil
	}
	if markdown, p.Lines, err = lines.Of(ctx, markdown); err != nil || markdown != "" {
		return err
	}
	if !lines.Includes() {
		return failure.New(failure.Empty, "exclude_lines leaves out every line of the page that says something").WithStatus(p.Status)
	}
	if slices.ContainsFunc(p.Lines, func(f content.Found) bool { return f.Option == content.IncludeLines && f.Found > 0 }) {
		p.warn(failure.WarnEmpty, "exclude_lines leaves out every line that include_lines names")
	} else {
		p.warn(failure.WarnEmpty, "no line of the page has what include_lines names")
	}
	return nil
}

// ranges writes page numbers that ascend, as in "pages 1, 3-5".
func ranges(pages []int) string {
	out := "page "
	if len(pages) > 1 {
		out = "pages "
	}
	for i := 0; i < len(pages); {
		end := i
		for end+1 < len(pages) && pages[end+1] == pages[end]+1 {
			end++
		}
		if i > 0 {
			out += ", "
		}
		out += strconv.Itoa(pages[i])
		if end > i {
			out += "-" + strconv.Itoa(pages[end])
		}
		i = end + 1
	}
	return out
}
