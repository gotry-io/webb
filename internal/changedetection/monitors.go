package changedetection

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/extract"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/file"
	"github.com/gotry-io/webb/internal/monitors"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/wire"
)

// A File is what is made of a backup.
type File struct {
	About    []string // what stands at its top
	Monitors []file.Shown

	Out   []string // the monitors that stand in comments, by name
	Less  int      // how many of the others have something left out
	Names []string // what the server needs, as its environment names it: the destinations, the proxies and a language model
	// Hidden is that a value which may be secret is to be filled in.
	Hidden bool
	// login is that one of them brings a cookie or types something, as for a login.
	login bool
	model bool // one of them asks a language model
}

// hidden stands in place of what may be secret. A server refuses a monitor that has it
// for a header, for a body or for what is typed.
const hidden = "…"

// A definition is a monitor as the API takes it, in the order in which it is read best.
type definition struct {
	URLs       []string `json:"urls"`
	Page       page     `json:"page,omitzero"`
	Schedule   string   `json:"schedule"`
	Timezone   string   `json:"timezone,omitzero"`
	Notify     []string `json:"notify,omitempty"`
	NotifyWhen []string `json:"notify_when,omitempty"`

	NotifyAbout   string `json:"notify_about,omitzero"`
	NotifySummary bool   `json:"notify_summary,omitzero"`

	NotifyScreenshot bool `json:"notify_screenshot,omitzero"`
}

type page struct {
	Formats      []string                 `json:"formats,omitempty"`
	FullPage     bool                     `json:"full_page,omitzero"`
	Content      string                   `json:"content,omitzero"`
	Include      []string                 `json:"include,omitempty"`
	Exclude      []string                 `json:"exclude,omitempty"`
	IncludeLines []string                 `json:"include_lines,omitempty"`
	ExcludeLines []string                 `json:"exclude_lines,omitempty"`
	Product      bool                     `json:"product,omitzero"`
	Fields       map[string]extract.Field `json:"fields,omitempty"`
	Browser      scrape.Mode              `json:"browser,omitzero"`
	Actions      []scrape.Action          `json:"actions,omitempty"`
	Wait         time.Duration            `json:"wait,omitzero"`
	Timeout      time.Duration            `json:"timeout,omitzero"`
	Method       string                   `json:"method,omitzero"`
	Body         string                   `json:"body,omitzero"`
	Headers      map[string]string        `json:"headers,omitempty"`
	Proxy        string                   `json:"proxy,omitzero"`
}

// A draft is a monitor being made of a watch.
type draft struct {
	*watch
	backup *Backup
	to     *destinations
	by     *proxies
	groups []options // in which the watch is

	definition
	comments []string
	less     int      // of the comments say that something is left out
	out      []string // the reasons why nobody is to watch it as it is
	hidden   bool     // a value is to be filled in
	login    bool     // it brings a cookie or types something
	waits    time.Duration

	whole   bool // the text of the page is compared, beside any fields
	inexact bool // more is compared than changedetection.io looks at
	counts  bool // there is a field for a condition on a number
}

// say is a comment on an option that came over differently.
func (d *draft) say(option, format string, args ...any) {
	d.comments = append(d.comments, option+": "+fmt.Sprintf(format, args...))
}

// leave is a comment on an option that did not come over.
func (d *draft) leave(option, format string, args ...any) {
	d.less++
	d.comments = append(d.comments, option+" is left out: "+fmt.Sprintf(format, args...))
}

// stop has the monitor stand in comments.
func (d *draft) stop(option, format string, args ...any) {
	d.out = append(d.out, option+": "+fmt.Sprintf(format, args...))
}

// Monitors makes the file.
func (b *Backup) Monitors(ctx context.Context) (*File, error) {
	out := &File{}
	to, by := newDestinations(), newProxies()
	taken := names{}
	stopped := b.application.is("all_paused", false)
	whole := false
	for _, w := range b.watches {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		d := &draft{watch: w, backup: b, to: to, by: by, groups: b.groupsOf(w)}
		name := taken.of(w)
		if !stopped && w.is("paused", false) {
			d.stop("paused", "it is not checked in changedetection.io either")
		}
		d.address()
		d.fetch()
		d.compare()
		d.schedule()
		d.notify()
		d.words()
		d.picture()
		d.rest()
		text, err := wire.Write(d.definition)
		if err != nil {
			return nil, err
		}
		if d.out == nil {
			if err := monitors.Check(name, text); err != nil {
				d.stop("webb would refuse it", "%s", said(failure.Of(err).Message))
			}
		}
		whole = whole || d.Page.Content != ""
		about := []string{d.title()}
		for _, reason := range d.out {
			about = append(about, "NOT WATCHED. "+reason)
		}
		switch {
		case d.out != nil:
			out.Out = append(out.Out, name)
		case d.less > 0:
			out.Less++
		}
		if d.out == nil {
			out.Hidden = out.Hidden || d.hidden
			out.login = out.login || d.login
			out.model = out.model || d.NotifyAbout != "" || d.NotifySummary
		}
		out.Monitors = append(out.Monitors, file.Shown{Name: name, Definition: text, About: append(about, d.comments...), Out: d.out != nil})
	}
	out.Names = to.names()
	for _, one := range by.all {
		out.Names = append(out.Names, one.variable())
	}
	if out.model {
		out.Names = append(out.Names, "WEBB_MODEL_URL", "WEBB_MODEL")
	}
	out.About = b.about(out, to, by, whole)
	return out, nil
}

// title says which watch it was.
func (d *draft) title() string {
	out := said(cmp.Or(d.text("title"), d.text("page_title"), "the watch "+d.id))
	var in []string
	for _, group := range d.groups {
		if title := said(group.text("title")); title != "" {
			in = append(in, title)
		}
	}
	for one := range strings.SplitSeq(d.text("tag"), ",") { // of early versions
		if one = said(one); one != "" {
			in = append(in, one)
		}
	}
	switch len(in) {
	case 0:
		return out
	case 1:
		return out + " · group: " + in[0]
	}
	return out + " · groups: " + strings.Join(in, ", ")
}

// groupsOf are the groups a watch is in: its own, and those whose pattern its address
// has.
func (b *Backup) groupsOf(w *watch) []options {
	var out []options
	in := map[string]bool{}
	for _, id := range w.list("tags") {
		if group := b.groups[id]; group != nil {
			in[id] = true
			out = append(out, group)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(b.groups)) {
		if !in[id] && holds(b.groups[id].text("url_match_pattern"), w.text("url")) {
			out = append(out, b.groups[id])
		}
	}
	return out
}

var between = regexp.MustCompile(`,(?:\s+|$)`)

// holds reports whether an address has one of a group's patterns: as a part of it or,
// with * and ?, as the whole.
func holds(patterns, address string) bool {
	address = strings.ToLower(address)
	for _, pattern := range between.Split(strings.ToLower(patterns), -1) {
		pattern = strings.TrimSpace(pattern)
		if pattern == "" || address == "" || len(pattern) > 1000 {
			continue
		}
		if strings.Contains(address, pattern) {
			return true
		}
		if strings.ContainsAny(pattern, "*?") {
			form := strings.NewReplacer(`\*`, `.*`, `\?`, `.`).Replace(regexp.QuoteMeta(pattern))
			if whole, err := regexp.Compile(`(?s)^` + form + `$`); err == nil && whole.MatchString(address) {
				return true
			}
		}
	}
	return false
}

// merged is a list that the watch and all of its groups fill.
func (d *draft) merged(name string) []string {
	out := d.list(name)
	for _, group := range d.groups {
		for _, one := range group.list(name) {
			if !slices.Contains(out, one) {
				out = append(out, one)
			}
		}
	}
	return out
}

// decided is who decides an option: a group that replaces the watch's own, the watch, or
// a group that stands in for it. It is nil when none does. own reports whether the watch
// has one of its own, and has whether a group has.
func (d *draft) decided(mode string, own bool, has func(options) bool) options {
	var instead options
	for _, group := range d.groups {
		if !has(group) {
			continue
		}
		switch group.text(mode) {
		case "replace":
			return group
		case "fallback":
			if instead == nil {
				instead = group
			}
		}
	}
	if own {
		return d.options
	}
	return instead
}

// secret are the names of parameters whose values are.
var secret = regexp.MustCompile(`(?i)^(?:.*[_.-])?(?:(?:access|api|auth|app|client|private|secret|session|rss|feed|user)?[_.-]?(?:key|token|secret)|pass|password|passwd|pwd|auth|authorization|signature|sig|jwt|session(?:id)?|sid|credentials?)$`)

var parameter = regexp.MustCompile(`[^&;=]+=[^&;]+`)

// bare are the parameters of an address without what may be secret in them. It says
// whether anything was.
func bare(parameters string) (string, bool) {
	found := false
	return parameter.ReplaceAllStringFunc(parameters, func(one string) string {
		name, _, _ := strings.Cut(one, "=")
		plain, err := url.QueryUnescape(name)
		if err == nil && !secret.MatchString(plain) {
			return one
		}
		found = true
		return name + "=" + hidden
	}), found
}

func (d *draft) address() {
	text := d.text("url")
	if strings.HasPrefix(strings.ToLower(text), "source:") {
		text = text[len("source:"):]
		d.stop("url", "with source: before it, changedetection.io compares the page's HTML, and webb what a reader sees. What stands in an attribute is taken by page.fields, as in meta[name=description]@content")
	}
	if template(text) {
		d.URLs = []string{hidden}
		d.stop("url", "a template makes it anew for each check, and webb's addresses are fixed")
		return
	}
	// The user name and password are taken out before anything is said of the address.
	scheme, rest, _ := strings.Cut(text, "://")
	host := regexp.MustCompile(`^[^/?#]*`).FindString(rest)
	if i := strings.LastIndexByte(host, '@'); i >= 0 {
		text = scheme + "://" + rest[i+1:]
		d.header("Authorization", "")
		d.say("url", "the user name and the password in it are taken out. The header Authorization takes them: Basic, a space, and name:password in base64")
	}
	u, err := address.Parse(text)
	if err != nil {
		d.URLs = []string{hidden}
		d.stop("url", "webb reads http and https addresses, and this is none: the watch %s", d.id)
		return
	}
	query, found := bare(u.RawQuery)
	fragment, also := bare(u.EscapedFragment())
	text, _, _ = strings.Cut(text, "#")
	text, _, _ = strings.Cut(text, "?")
	if query != "" {
		text += "?" + query
	}
	if fragment != "" {
		text += "#" + fragment
	}
	if found || also {
		d.stop("url", "a parameter of it has the name of a secret, and its value is not shown. Fill it in where … stands, if the file is kept where it may")
	}
	d.URLs = []string{text}
	if failure.Is((&address.Guard{}).Check(u), failure.AddressNotAllowed) {
		d.say("url", "the server reads this host only when it is started with --allow-host %s", u.Hostname())
	}
	d.posts()
}

// posts brings over what is asked for with another method than GET. What it needs a browser
// for, webb itself refuses.
func (d *draft) posts() {
	method := strings.ToUpper(cmp.Or(d.text("method"), scrape.Get))
	switch {
	case method != scrape.Get && method != scrape.Post:
		d.stop("method", "changedetection.io sends %s here, and webb only GET and POST", said(method))
	case d.set("body") && method == scrape.Get:
		d.stop("body", "changedetection.io sends one with GET, and webb with POST only")
	case d.set("body") && template(d.text("body")):
		d.stop("body", "a template makes it anew for each check, and webb's is fixed")
	case d.set("body"):
		d.Page.Body, d.hidden = hidden, true
		d.say("body", "fill in what changedetection.io sends. It may be secret and is not shown")
	case method == scrape.Post:
		d.Page.Method = method
	}
}

// template reports whether changedetection.io fills something in.
func template(text string) bool { return strings.Contains(text, "{{") || strings.Contains(text, "{%") }

// harmless are the headers whose values are no secrets.
var harmless = []string{"accept", "accept-language", "cache-control", "content-type", "dnt", "pragma", "upgrade-insecure-requests", "user-agent"}

// header adds one of the page's headers, its value only when it is no secret. Of two with
// the same name the later one counts.
func (d *draft) header(name, value string) {
	low := strings.ToLower(name)
	if slices.Contains([]string{"accept-encoding", "connection", "content-length", "host", "transfer-encoding"}, low) {
		d.leave("the header "+said(name), "webb sets it itself")
		return
	}
	if !slices.Contains(harmless, low) || value == "" {
		value = hidden
		d.hidden = true
		d.login = d.login || low == "cookie"
	}
	for other := range d.Page.Headers {
		if strings.EqualFold(other, name) {
			delete(d.Page.Headers, other)
		}
	}
	if d.Page.Headers == nil {
		d.Page.Headers = map[string]string{}
	}
	d.Page.Headers[name] = value
}

func (d *draft) headers() {
	texts := func(all options) map[string]string {
		out := map[string]string{}
		for name := range all {
			out[name] = all.text(name)
		}
		return out
	}
	from := []map[string]string{texts(d.backup.headers), d.backup.files["headers.txt"], d.backup.files[d.id+"/headers.txt"]}
	for _, group := range d.groups {
		plain := strings.Map(func(r rune) rune {
			if strings.ContainsRune("abcdefghijklmnopqrstuvwxyz0123456789", r) {
				return r
			}
			return -1
		}, strings.ToLower(group.text("title")))
		from = append(from, d.backup.files["headers-"+plain+".txt"])
	}
	for _, all := range append(from, texts(d.object("headers"))) {
		for _, name := range slices.Sorted(maps.Keys(all)) {
			if name = strings.TrimSpace(name); name != "" {
				d.header(name, all[name])
			}
		}
	}
	var missing []string
	for _, name := range slices.Sorted(maps.Keys(d.Page.Headers)) {
		if d.Page.Headers[name] == hidden {
			missing = append(missing, said(name))
		}
	}
	if missing != nil {
		d.say("headers", "fill in %s. What was there may be secret and is not shown", strings.Join(missing, " and "))
	}
}

func (d *draft) fetch() {
	d.headers()
	has := func(o options) bool { return o.set("fetch_backend") && o.text("fetch_backend") != "system" }
	usual := cmp.Or(d.backup.application.text("fetch_backend"), "html_requests")
	with, chosen := usual, false
	if by := d.decided("fetch_backend_group_mode", has(d.options), has); by != nil {
		with, chosen = by.text("fetch_backend"), true
	}
	browser := with != "html_requests"
	switch {
	case browser:
		d.Page.Browser = scrape.Always
		if with != "html_webdriver" {
			d.leave("fetch_backend", "%s was a browser of its own; webb has one for all pages, which --browser-url names", quoted(with))
		}
	case chosen && usual != "html_requests":
		d.Page.Browser = scrape.Never
	}
	proxied := func(o options) bool { return o.set("proxy") }
	switch by := d.decided("proxy_group_mode", proxied(d.options), proxied); {
	case by == nil:
	case by.text("proxy") != direct:
		d.Page.Proxy = d.by.add(by.text("proxy"))
	case d.backup.proxied():
		d.leave("proxy", "changedetection.io reads this page without the proxy of the others, and WEBB_PROXY is for each page that names none. Leave it unset for this one, and give the others page.proxy")
	}
	if seconds, _ := d.backup.requests.number("timeout"); seconds > 60 {
		d.Page.Timeout = time.Duration(min(seconds, 300)) * time.Second
	}

	steps, script := d.steps(), d.set("webdriver_js_execute_code")
	if !browser {
		if steps != nil || script {
			d.leave("what is done to the page in a browser", "changedetection.io does not do it either, since it reads this page without one")
		}
		return
	}
	if script {
		d.stop("webdriver_js_execute_code", "webb runs no scripts, and without this one the page may be another. page.actions click, type and scroll")
	}
	for _, step := range steps {
		d.do(step)
	}
	seconds, ok := d.number("webdriver_delay")
	if !ok {
		seconds, _ = d.backup.application.number("webdriver_delay")
	}
	d.Page.Wait = d.wait("webdriver_delay", seconds)
}

// wait is how long webb waits of the seconds asked for: less than a minute for all of them
// together, since a page has a minute for everything.
func (d *draft) wait(option string, seconds float64) time.Duration {
	wanted := time.Duration(max(0, min(seconds, 1000)) * float64(time.Second)).Round(time.Millisecond)
	given := min(wanted, 50*time.Second-d.waits)
	d.waits += given
	if given < wanted {
		d.leave("some of "+option, "webb waits for less than a minute in all")
	}
	return given
}

// count is a number and what it is of.
func count(n int, one string) string {
	switch {
	case n == 1:
		return "1 " + one
	case strings.HasSuffix(one, "ch"):
		one += "e"
	}
	return strconv.Itoa(n) + " " + one + "s"
}
