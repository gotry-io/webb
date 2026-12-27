package scrape

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/content"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
)

// An asker is a browser that found a consent banner on the page that it shows.
type asker struct{ stub }

func (a *asker) Show(ctx context.Context, v View) (*Rendering, error) {
	out, err := a.stub.Show(ctx, v)
	if err == nil {
		out.Banner = "#cookies"
	}
	return out, err
}

const banner = `<div id="cookies" ` + content.ConsentMark + `=""><p>We use cookies.</p><a href="/privacy">More</a></div>`

func TestAPageWithAConsentBanner(t *testing.T) {
	at := origin(t).URL + "/shell"
	all := func(o *Options) { o.Content, o.Formats = All, []string{Markdown, HTML, Links, Raw} }
	page, err := read(t, &asker{stub{page: part + banner}}, at, all)
	if err != nil {
		t.Fatal(err)
	}
	if page.ConsentBanner != "#cookies" || page.Warnings.String() != "" || strings.Contains(page.Text()+page.HTML, "cookies") || len(page.Links) != 0 || !strings.Contains(page.Raw, banner) {
		t.Errorf("%q, %q, %q, %s", page.ConsentBanner, page.Warnings.String(), page.Links, page.Text())
	}

	page, err = read(t, &asker{stub{page: part + banner}}, at, func(o *Options) { all(o); o.Banners = true })
	if err != nil || !strings.Contains(page.Text(), "We use cookies.") {
		t.Errorf("a banner that belongs to the page: %v, %+v", err, page)
	}

	_, err = read(t, &asker{stub{page: banner + shell}}, at, nil)
	if !failure.Is(err, failure.Empty) || !strings.Contains(err.Error(), "nothing beside its consent banner, #cookies; webb gives no answer in your name") {
		t.Errorf("a page that is nothing else: %v", err)
	}
	for what, set := range map[string]func(*Options){
		"a few words beside it": nil,
		"a picture alone":       func(o *Options) { o.Formats = []string{Screenshot} },
	} {
		page, err = read(t, &asker{stub{page: "<p>Loading</p>" + banner + shell}}, at, set)
		if err != nil || !strings.Contains(page.Warnings.String(), "hardly any text beside its consent banner") || !strings.HasPrefix(about(page), "consent") {
			t.Errorf("%s: %v, %+v", what, err, page)
		}
	}
}

// A page that asks for consent in the place of the one asked for is not that page.
func TestAPageThatIsAConsentGate(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		if to := r.URL.Query().Get("to"); to != "" {
			http.Redirect(w, r, to, http.StatusFound)
			return
		}
		fmt.Fprint(w, "<h1>Welcome</h1><p>Read on with advertisements.</p>"+r.URL.Query().Get("body"))
	}))
	t.Cleanup(s.Close)
	for to, gate := range map[string]bool{
		"/consent?back=" + url.QueryEscape("http://127.0.0.1/news"): true,
		"/a/consent/tcf/?body=__tcfapi":                             true,
		"/consent":                                                  false,
		"/consent-in-research?body=__tcfapi":                        false,
		"/news?body=__tcfapi":                                       false,
	} {
		_, err := read(t, nil, s.URL+"/?to="+url.QueryEscape(to), nil)
		if got := failure.Is(err, failure.Refused); got != gate || !gate && err != nil {
			t.Errorf("%s: %v", to, err)
		}
		if gate && !strings.Contains(err.Error(), "asks for consent before it shows the page, at "+s.URL) {
			t.Errorf("%s: the failure does not say where it led: %v", to, err)
		}
	}
	if _, err := read(t, nil, s.URL+"/a/consent/tcf/?body=__tcfapi", nil); err != nil {
		t.Errorf("one that was asked for: %v", err)
	}

	// One to which the page's scripts lead is known, too.
	asked, _ := url.Parse("https://www.news.example/")
	for at, is := range map[string]bool{
		"https://consent.portal.example/start?continue=https%3A%2F%2Fwww.news.example%2F": true,
		"https://consent.example/": false,
	} {
		if err := gate(asked, &fetch.Response{URL: at, Status: 200}); (err != nil) != is {
			t.Errorf("%s: %v", at, err)
		}
	}
}
