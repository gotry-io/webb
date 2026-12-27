package monitors

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"image"
	"image/png"
	"slices"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/compare"
	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/notify"
	"github.com/gotry-io/webb/internal/picture"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
	"github.com/gotry-io/webb/internal/store"
)

// maxPicturing is how long all pictures beside the changes of a check may take, whose
// messages wait for them (docs/design/screenshots.md, Beside a change of what a page says).
const maxPicturing = time.Minute

// showable refuses notify_screenshot where there is nothing to take a picture of, or no need,
// as far as the definition says so.
func (d *Definition) showable() error {
	if !d.NotifyScreenshot {
		return nil
	}
	e := d.Page.Entries
	ofJSON := e != nil && e.Selector == "" && e.Path != nil
	for _, f := range d.Page.Fields {
		ofJSON = ofJSON || f.Selector == ""
	}
	switch {
	case slices.Contains(d.Page.Formats, scrape.Screenshot):
		return invalid("notify_screenshot: this monitor compares what the page looks like, so its messages hold a picture already")
	case d.Page.Posted() != "":
		return invalid("notify_screenshot: a picture is taken in the browser, which does not send the POST that page.%s asks for", d.Page.Posted())
	case ofJSON:
		return invalid("notify_screenshot: these rules are for a response that is JSON, of which there is no picture")
	case e != nil && e.Selector == "":
		return invalid("notify_screenshot: entries without rules are those of a feed or a sitemap, of which there is no picture; with a selector and fields they are a page's")
	}
	return nil
}

// warn says of a page that was named and is none that there will be no pictures of it.
func (d *Definition) warn(page *scrape.Page) {
	if d.NotifyScreenshot && d.Start == nil && !content.IsPage(page.Original, page.ContentType) {
		page.Warnings.Add(failure.WarnScreenshot, "a picture is taken of web pages, and this is none, so its changes are told without one")
	}
}

// show has a picture taken of a page on which something changed that is to be told, and says
// in the change where on it that stands. Whatever keeps it from being is said there too, and
// the change is told in any case. It fails when the check is interrupted.
func (c *check) show(p *store.Watched, change *store.Change, read site.Result, r *compare.Result) (err error) {
	if !c.def.NotifyScreenshot || change.Kind != store.PageChanged || change.HeldBack {
		return nil
	}
	var shown compare.Shown
	data, places, err := c.picture(read, r)
	if c.ctx.Err() != nil {
		return c.ctx.Err()
	}
	if err != nil {
		if shown.Error = failure.Of(err); shown.Error == nil {
			return err
		}
	} else {
		// It is another one than the same picture that a monitor compares, whose clocks and
		// counters are kept with it.
		change.Shows, shown.Places = "beside "+compare.NameOf(data), places
		if p.Pictures == nil {
			p.Pictures = map[string]store.Picture{}
		}
		p.Pictures[change.Shows] = store.Picture{PNG: data, Lines: []byte("[]")}
	}
	change.Screenshot, err = written(shown)
	return err
}

// picture takes one of the whole page, and finds what changed on it.
func (c *check) picture(read site.Result, r *compare.Result) (data []byte, places []compare.Place, err error) {
	if !content.IsPage(read.Page.Original, read.Page.ContentType) {
		return nil, nil, failure.New(failure.UnsupportedType, "a picture is taken of web pages, and this is none")
	}
	left := maxPicturing - c.pictured
	if left < time.Second {
		return nil, nil, failure.New(failure.Timeout, "the pictures of a check have %d seconds, which those of other pages have taken", int(maxPicturing.Seconds()))
	}
	o := c.def.Page.Asking()
	o.Browser, o.Formats, o.FullPage, o.Texts, o.Banners = scrape.Auto, []string{scrape.Screenshot}, true, true, c.def.Page.Banners
	o.Timeout = min(c.def.Page.Timeout, left)
	if err := o.Compile(); err != nil {
		return nil, nil, err
	}
	began := c.clock.Now()
	page, err := read.Reread(c.ctx, o, left)
	c.pictured += c.clock.Now().Sub(began)
	switch {
	case err != nil && failure.Of(err) == nil:
		return nil, nil, failure.New(failure.Timeout, "the page was not shown within the time there is for its picture")
	case err != nil:
		return nil, nil, err
	case len(page.Picture.PNG) > maxPicture:
		return nil, nil, failure.New(failure.TooLarge, "the page's screenshot is larger than %d MB, and is not kept", maxPicture>>20)
	}
	size, err := png.DecodeConfig(bytes.NewReader(page.Picture.PNG))
	if err != nil {
		return nil, nil, failure.New(failure.Browser, "the page's screenshot cannot be read: %s", failure.Said(err.Error()))
	}
	pieces := make([]compare.Piece, len(page.Picture.Lines))
	for i, l := range page.Picture.Lines {
		pieces[i] = compare.Piece{Text: l.Text, On: l.On, Place: compare.Place{X: l.X, Y: l.Y, Width: l.Width, Height: l.Height}}
	}
	places = r.On(pieces, image.Rect(0, 0, size.Width, size.Height))
	if places == nil {
		return nil, nil, failure.New(failure.Empty, "%s", strings.Join(append([]string{"nothing of what changed is to be seen on the page"}, page.Picture.Lacks...), "; "))
	}
	return page.Picture.PNG, places, nil
}

// marked is the picture beside a change, cut to where what changed stands, nil when there is
// none.
func (r *Runner) marked(ctx context.Context, c *store.Change) (*notify.Picture, error) {
	var shown compare.Shown
	if err := json.Unmarshal(c.Screenshot, &shown); err != nil || len(shown.Places) == 0 {
		return nil, err
	}
	done, err := r.turn(ctx)
	if err != nil {
		return nil, err
	}
	defer done()
	stored, err := r.store.Picture(ctx, c.Shows)
	if err != nil {
		return nil, err
	}
	page, err := picture.Read(stored.PNG)
	if err != nil {
		return nil, err
	}
	areas := make([]picture.Area, len(shown.Places))
	for i, p := range shown.Places {
		areas[i] = picture.Area{Before: p.Rect(), After: p.Rect()}
	}
	out := picture.Show(nil, page, areas)
	return &notify.Picture{Change: c.ID, Data: out.Data, Type: out.Type, Says: "The page, with what changed marked"}, nil
}

// unpictured says to a person why there is no picture beside a change, "" when there is one
// or none was asked for.
func unpictured(c *store.Change) string {
	var shown compare.Shown
	if c.Screenshot == nil || json.Unmarshal(c.Screenshot, &shown) != nil || shown.Error == nil {
		return ""
	}
	return "No picture: " + shown.Error.Message
}
