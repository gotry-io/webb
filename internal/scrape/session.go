package scrape

import (
	"bytes"
	"context"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/session"
)

// Sessions are the logins a page can be read with (docs/design/sessions.md).
type Sessions interface {
	// OpenSession begins the reading of a page with the session of a name. The failure of
	// one that is not there is a failure.Session.
	OpenSession(ctx context.Context, name string) (*session.Visit, error)
	// KeepSession keeps what the site changed, unless there is another login by now.
	KeepSession(ctx context.Context, v *session.Visit) error
}

// Allows refuses options with a proxy or a session that is not there, or with a session that
// is not for one of the pages that are named.
func (r *Reader) Allows(ctx context.Context, o Options, pages ...string) error {
	if _, err := r.client.By(o.Proxy); err != nil {
		return err
	}
	if o.Session == "" {
		return nil
	}
	v, err := r.opens(ctx, o.Session)
	if f := failure.Of(err); f != nil {
		return failure.New(failure.InvalidRequest, "session: %s", f.Own())
	}
	if err != nil {
		return err
	}
	for _, at := range pages {
		if u, err := address.Parse(at); err == nil && !v.For(u) {
			return v.NotFor(u)
		}
	}
	return nil
}

func (r *Reader) opens(ctx context.Context, name string) (*session.Visit, error) {
	if r.Sessions == nil {
		return nil, failure.New(failure.Session, "there are no sessions here")
	}
	return r.Sessions.OpenSession(ctx, name)
}

// visits is the session as a page uses it, nil for a page that is read without one.
func (r *Reader) visits(ctx context.Context, u *url.URL, o Options) (*session.Visit, error) {
	if o.Session == "" {
		return nil, nil
	}
	v, err := r.opens(ctx, o.Session)
	switch {
	case err != nil:
		return nil, err
	case !v.For(u) && o.Found:
		return nil, nil
	case !v.For(u):
		return nil, v.NotFor(u)
	case v.Spent():
		return nil, failure.New(failure.Session, "each cookie of the session has passed its end; log in again")
	}
	return v, nil
}

// unwelcome reports whether a site took the session's user for a stranger. What it gives
// one would take the place of a login that may still be good.
func unwelcome(err error) bool {
	return failure.Is(err, failure.Session, failure.Refused, failure.Challenge)
}

// leaves ends what a page did with a session.
func (r *Reader) leaves(ctx context.Context, v *session.Visit, page *Page, err error) {
	if page != nil {
		page.Session = v.Name
	}
	if v.Changes().None() || unwelcome(err) {
		return
	}
	// The page's own time may be over.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := r.Sessions.KeepSession(ctx, v); err != nil && page != nil {
		why := "storing it failed"
		if f := failure.Of(err); f != nil {
			why = f.Own()
		}
		page.warn(failure.WarnSession, "what the site changed of the session is lost: "+why)
	}
}

// welcome is the failure of a page that the site did not give to the session's user, and
// else that of reading it. These signs are the same on every site; most others are not.
func welcome(v *session.Visit, asked *url.URL, resp *fetch.Response, err error) error {
	if f := failure.Of(err); f != nil && f.Code == failure.Refused && f.Status == http.StatusUnauthorized {
		return failure.New(failure.Session, "%s does not know the session any more: status 401; log in again", asked.Hostname()).WithStatus(f.Status)
	}
	if err != nil {
		return err
	}
	at, wrong := address.Parse(resp.URL)
	switch {
	case wrong != nil:
		return wrong
	case !v.For(at):
		return v.LedAway(asked, at).WithStatus(resp.Status)
	case route(at) == route(asked):
		return nil
	case ledToLogin(asked, at):
		return failure.New(failure.Session, "%s led to its login, %s, so the session has run out; log in again", asked.Hostname(), failure.Said(route(at))).WithStatus(resp.Status)
	case asksPassword(resp):
		return failure.New(failure.Session, "%s led to %s, which asks for a password, so the session has run out; log in again", asked.Hostname(), failure.Said(route(at))).WithStatus(resp.Status)
	}
	return nil
}

// ledToLogin reports whether a page that was asked for is a login's in the end.
func ledToLogin(asked, at *url.URL) bool {
	return session.LogsIn(route(at)) && !session.LogsIn(route(asked))
}

// strange warns of a page read without a session that led to a login. The login's address
// is the site's to choose, and is not repeated.
func strange(asked *url.URL, page *Page) {
	if at, err := address.Parse(page.FinalURL); err == nil && page.Session == "" && ledToLogin(asked, at) {
		page.warn(failure.WarnSession, asked.Hostname()+" led to its login, so this is probably not the page that was asked for; to read that one, make a session with \"webb session login\" and give it in the option session")
	}
}

// route is the path of an address, and that which some scripts write behind a #.
func route(u *url.URL) string {
	path := "/" + strings.Trim(u.EscapedPath(), "/")
	if strings.HasPrefix(strings.TrimPrefix(u.Fragment, "!"), "/") {
		path += "#" + u.Fragment
	}
	return path
}

// asksPassword reports whether a page has a field for the password one has, not one for a
// new one.
func asksPassword(resp *fetch.Response) bool {
	if t, _, _ := mime.ParseMediaType(resp.Type); t != "text/html" && t != "application/xhtml+xml" {
		return false
	}
	for z := html.NewTokenizer(bytes.NewReader(resp.Body)); ; {
		switch z.Next() {
		case html.ErrorToken:
			return false
		case html.StartTagToken, html.SelfClosingTagToken:
			tag := z.Token()
			if tag.DataAtom != atom.Input {
				continue
			}
			password, fresh := false, false
			for _, a := range tag.Attr {
				password = password || a.Key == "type" && strings.EqualFold(strings.TrimSpace(a.Val), "password")
				fresh = fresh || a.Key == "autocomplete" && strings.Contains(strings.ToLower(a.Val), "new-password")
			}
			if password && !fresh {
				return true
			}
		}
	}
}

// Unnamed says what it means that a page wanted data from hosts the session does not name,
// and what to do about it. They are of the domain its user named, and a page read with a
// session is for its user and for no assistant, so the names are told.
func Unnamed(hosts []string) string {
	const most = 5
	var names []string
	for _, host := range hosts[:min(len(hosts), most)] {
		names = append(names, strings.TrimPrefix(host, "https://"))
	}
	text := strings.Join(names, ", ")
	if len(hosts) > most {
		text += " and others"
	}
	return "the page also wants data from " + text + ", where it was a stranger, since the session does not name this; if something is missing, add it to the hosts of the session"
}

// incomplete looks at a page that Chromium showed with a session: when it lacks what only
// another host of the domain could give its user, it is not that user's page.
func incomplete(shown *Rendering, page *Page, h held, err error) (*Page, held, error) {
	switch {
	case len(shown.Denied) > 0:
		return nil, h, failure.New(failure.Session, "%s lets in only who is logged in, and the session does not name it; add it to the hosts of the session", failure.Said(strings.Join(shown.Denied, ", ")))
	case len(shown.Unnamed) == 0:
	case err != nil:
		if f := failure.Of(err); f != nil {
			f.Add("; " + Unnamed(shown.Unnamed))
		}
	case h.Shell:
		return nil, h, failure.New(failure.Session, "next to nothing is on the page; %s", failure.Said(Unnamed(shown.Unnamed)))
	default:
		page.warn(failure.WarnSession, Unnamed(shown.Unnamed))
	}
	return page, h, err
}
