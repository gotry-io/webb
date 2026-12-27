package mcp

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/apitest"
	"github.com/gotry-io/webb/internal/client"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/scrape"
	"github.com/gotry-io/webb/internal/site"
)

// watcher is an assistant that has the monitors of a server.
func watcher(t *testing.T, at, token string) *assistant {
	t.Helper()
	monitors, err := client.New(client.Options{Server: at, Token: token, Version: "1"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(monitors.Close)
	s := server(here(), nil)
	s.Monitors = monitors
	return serve(t, s)
}

func TestTheToolsForMonitors(t *testing.T) {
	c := watcher(t, client.Default, "")
	result, _ := c.ask("tools/list", nil)["result"].(object)
	var names []string
	for _, each := range result["tools"].([]any) {
		tool := each.(object)
		hints := tool["annotations"].(object)
		schema := tool["inputSchema"].(object)
		names = append(names, fmt.Sprintf("%v %v %v %v", tool["name"], hints["readOnlyHint"], hints["destructiveHint"], schema["required"]))
		if d := tool["description"].(string); d == "" || len(d) > 1000 {
			t.Errorf("%s is described in %d characters", tool["name"], len(d))
		}
		for option, about := range schema["properties"].(object) {
			if about.(object)["description"] == "" {
				t.Errorf("%s: %s is not described", tool["name"], option)
			}
		}
	}
	want := []string{"scrape true false [url]", "map true false [url]", "crawl true false [url]", "list_monitors true false <nil>", "read_changes true false <nil>", "write_monitor false true [name schedule]", "control_monitor false false [name action]", "delete_monitor false true [name]"}
	if strings.Join(names, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s", strings.Join(names, "\n"))
	}
	about := func(c *assistant) string {
		result, _ := c.ask("server/discover", nil)["result"].(object)
		return result["instructions"].(string)
	}
	if with, without := about(c), about(connect(t, here())); !strings.Contains(with, "write_monitor") || strings.Contains(with, "--server") || strings.Contains(without, "write_monitor") || !strings.Contains(without, "--server") {
		t.Errorf("the instructions: %s\n\n%s", with, without)
	}
}

// own is what an answer says in webb's words, with moments in place of times.
func own(text string) string {
	text = marked.ReplaceAllString(text, "<$1>")
	text = regexp.MustCompile(`marked [0-9a-f]{8}`).ReplaceAllString(text, "marked <mark>")
	return regexp.MustCompile(`\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ`).ReplaceAllString(text, "<then>")
}

func TestAnAssistantWatchesAPage(t *testing.T) {
	at, p := apitest.Server(t, apitest.Token), apitest.NewSite(t, "$1,299.00")
	c := watcher(t, at, apitest.Token)
	is := func(what, want string, quotes []string, wrong bool, tool string, arguments object) {
		t.Helper()
		text, isError := c.call(tool, arguments)
		got := strings.NewReplacer(at, "http://server", p.URL, "http://site").Replace(own(text))
		if got != want || isError != wrong || fmt.Sprint(quoted(t, text)) != fmt.Sprint(quotes) {
			t.Errorf("%s: %t\n%s\n%q\nwant\n%s\n%q", what, isError, got, quoted(t, text), want, quotes)
		}
	}
	is("none", "0 monitors on http://server. Destinations that notify can name: team (ntfy).\n", nil, false, "list_monitors", nil)
	laptop := object{"name": "laptop", "urls": []string{p.URL + "/"}, "schedule": "every 720h", "page": object{"fields": object{"price": "p"}}, "notify_when": []string{"price falls by 5%"}, "timezone": nil}
	is("watching", `laptop: created on http://server, and tells nobody, since notify is not given. The check found 1 page: 1 new.
What the site says is between the lines marked <mark>.

<then>, laptop: initial http://site/
Not met: price falls by 5%; price is read as 1299
<change>
`, []string{"title: Plans\nprice: $1,299.00\nprice falls by 5%: $1,299.00"}, false, "write_monitor", laptop)
	is("the same again", "It says so already. laptop: active, 1 page, checked at <then>, next at <then>.", nil, false, "write_monitor", laptop)
	p.Write("$1,199.00")
	is("a check", `laptop: The check found 1 page: 1 changed.
What the site says is between the lines marked <mark>.

<then>, laptop: changed http://site/
Met: price falls by 5%; price is read as 1199
<change>
`, []string{"title: Plans\nprice falls by 5%: $1,299.00 → $1,199.00\n\nprice: $1,299.00 → $1,199.00"}, false, "control_monitor", object{"name": "laptop", "action": "check"})

	another := object{"name": "laptop", "urls": []string{p.URL + "/", p.URL + "/missing"}, "schedule": "every 720h"}
	if text, wrong := c.call("write_monitor", another); !wrong || !strings.Contains(text, "there is a monitor laptop already") || !strings.Contains(text, `"notify_when":["price falls by 5%"]`) {
		t.Errorf("a name that is taken: %s", text)
	}
	another["replace"] = true
	is("replacing", `laptop: changed on http://server, and tells nobody, since notify is not given. The check found 2 pages: 1 same, 1 could not be read.
What the site says is between the lines marked <mark>.

Note: http://site/missing was never there, and is told as new when it appears.

Not read:
<message>
`, []string{p.URL + "/missing: not_found: the page does not exist: status 404"}, false, "write_monitor", another)

	another["schedule"] = "every 700h"
	is("another schedule", "laptop: changed on http://server, and tells nobody, since notify is not given. It reads what it read before. laptop: active, 2 pages, 1 could not be read, checked at <then>, next at <then>.", nil, false, "write_monitor", another)

	text, _ := c.call("list_monitors", object{"name": "laptop"})
	for _, says := range []string{"laptop: active, 2 pages, 1 could not be read, checked at <then>", `It was told: {"schedule":"every 700h","urls":["` + p.URL + `/","` + p.URL + `/missing"]}`, "<then>, 2 pages: 1 same, 1 could not be read", "Its pages, each with"} {
		if !strings.Contains(own(text), says) {
			t.Errorf("%s\ndoes not say %s", text, says)
		}
	}
	if got := quoted(t, text); len(got) != 1 || !strings.Contains(got[0], "/ Plans") || !strings.Contains(got[0], "(not_found: the page does not exist: status 404)") {
		t.Errorf("%q", got)
	}

	text, _ = c.call("read_changes", object{"last": 2})
	cursor := regexp.MustCompile(`cursor: (\S+)\.\n`).FindStringSubmatch(text)
	if cursor == nil || !strings.HasPrefix(text, "2 changes. What comes after them: ") || len(quoted(t, text)) != 2 {
		t.Fatalf("%s", text)
	}
	is("nothing since", "0 changes. What comes after them: cursor: "+cursor[1]+".\n", nil, false, "read_changes", object{"cursor": cursor[1], "monitor": "laptop"})
	is("pausing", "laptop: paused, 2 pages, 1 could not be read, checked at <then>.", nil, false, "control_monitor", object{"name": "laptop", "action": "pause"})
	is("checking one that is paused", "Not done.\npaused: the monitor is paused; resume it to have it checked\ncontrol_monitor with resume has it checked again.", nil, true, "control_monitor", object{"name": "laptop", "action": "check"})
	is("resuming", "laptop: active, 2 pages, 1 could not be read, checked at <then>, next at <then>.", nil, false, "control_monitor", object{"name": "laptop", "action": "resume"})
	is("a list on a page", `posts: created on http://server, and tells nobody, since notify is not given. The check found 1 page: 1 new.
What the site says is between the lines marked <mark>.

<then>, posts: initial http://site/
<change>
`, []string{"title: Plans\n1 entry:\n  title: Plans"}, false, "write_monitor",
		object{"name": "posts", "urls": []string{p.URL + "/"}, "schedule": "daily at 9:00", "page": object{"entries": object{"selector": "main", "fields": object{"title": "h1"}}}})
	is("what a reader should know of a page", `twice: created on http://server, and tells nobody, since notify is not given. The check found 1 page: 1 new.
What the site says is between the lines marked <mark>.

To know of what was read:
<note>

<then>, twice: initial http://site/
<change>
`, []string{p.URL + "/: 1 of the 2 entries has the key of another", "title: Plans\n2 entries, the first:\n  a: Plans $1,199.00"}, false, "write_monitor",
		object{"name": "twice", "urls": []string{p.URL + "/"}, "schedule": "every 720h", "page": object{"entries": object{"selector": "body, main", "fields": object{"a": object{}}}}})
	p.Write("Release v2.4.1 (stable)<p>7 people are looking")
	is("lines and a part of a value", `release: created on http://server, and tells nobody, since notify is not given. The check found 1 page: 1 new.
What the site says is between the lines marked <mark>.

<then>, release: initial http://site/
Not met: page adds 'stable'
Met: version has '2.4'
<change>
`, []string{"title: Plans\nversion: 2.4.1\nversion has '2.4': 2.4.1"}, false, "write_monitor",
		object{"name": "release", "urls": []string{p.URL + "/"}, "schedule": "daily at 9:00", "notify_when": []string{"page adds 'stable'", "version has '2.4'"},
			"page": object{"formats": []string{"markdown"}, "include_lines": []string{"release", "people"}, "exclude_lines": []string{`/^\d+ people/`}, "fields": object{"version": "p /v([0-9.]+)/"}}})
	is("a selector that finds nothing", `news: created on http://server, and tells nobody, since notify is not given. The check found 1 page: 1 could not be read.
What the site says is between the lines marked <mark>.

Not read:
<message>
`, []string{p.URL + "/: empty: the list has no entries: the page has another form, or the rule is wrong; allow_empty says that it may be"}, false, "write_monitor",
		object{"name": "news", "urls": []string{p.URL + "/"}, "schedule": "daily at 9:00", "page": object{"entries": object{"selector": ".post", "fields": object{"title": "h2"}}}})
	p.Write(`<script type="application/ld+json">{"@type": "Product", "name": "Arc", "offers": {"price": "49.50", "priceCurrency": "EUR", "availability": "InStock"}}</script>`)
	is("a shop's product", `lamp: created on http://server, and tells nobody, since notify is not given. The check found 1 page: 1 new.
What the site says is between the lines marked <mark>.

<then>, lamp: initial http://site/
Not met: price falls; price is read as 49.5
Met: availability has 'in stock'
<change>
`, []string{"title: Plans\navailability: in stock\ncurrency: EUR\nname: Arc\nprice: 49.5\nprice_to: nothing\nprice falls: 49.50 EUR\navailability has 'in stock': in stock"}, false, "write_monitor",
		object{"name": "lamp", "urls": []string{p.URL + "/"}, "schedule": "daily at 9:00", "page": object{"product": true}, "notify_when": []string{"price falls", "availability has 'in stock'"}})
	if text, wrong := c.call("write_monitor", object{"name": "told", "urls": []string{p.URL + "/"}, "schedule": "daily at 9:00", "notify": []string{"team"}}); wrong || !strings.HasPrefix(text, "told: created on "+at+". The check found") {
		t.Errorf("one that tells somebody: %s", text)
	}
	is("deleting", "laptop is deleted, with all it had recorded.", nil, false, "delete_monitor", object{"name": "laptop"})
	is("deleting it again", "Not done.\nunknown_monitor: there is no such monitor\nlist_monitors gives those there are.", nil, true, "delete_monitor", object{"name": "laptop"})
}

func TestAnAssistantHasChangesJudged(t *testing.T) {
	at, p := apitest.Server(t, apitest.Token), apitest.NewSite(t, "one")
	c := watcher(t, at, apitest.Token)
	if text, wrong := c.call("write_monitor", object{"name": "m", "urls": []string{p.URL + "/"}, "schedule": "every 720h", "notify_about": "$", "notify_summary": true}); wrong {
		t.Fatal(text)
	}
	for _, test := range []struct{ page, own, quoted string }{
		{"two", "changed http://site/, held back: a language model judged that it does not matter to the user, and it was not sent\n<change>",
			"title: Plans\nSummary by a-model: Plans changed.\nIt does not matter, says a-model: It was to be about $.\n\n"},
		{"$20", "changed http://site/\n<change>", "title: Plans\nSummary by a-model: Plans changed.\nIt matters, says a-model: It was to be about $.\n\n"},
	} {
		p.Write(test.page)
		text, _ := c.call("control_monitor", object{"name": "m", "action": "check"})
		if got := quoted(t, text); !strings.Contains(strings.ReplaceAll(own(text), p.URL, "http://site"), test.own) || len(got) != 1 || !strings.HasPrefix(got[0], test.quoted) {
			t.Errorf("%s: %s", test.page, text)
		}
	}
}

func TestAnAssistantHasChangesShown(t *testing.T) {
	at, p := apitest.Server(t, apitest.Token), apitest.NewSite(t, "one")
	c := watcher(t, at, apitest.Token)
	if text, wrong := c.call("write_monitor", object{"name": "m", "urls": []string{p.URL + "/"}, "schedule": "every 720h", "notify_screenshot": true}); wrong {
		t.Fatal(text)
	}
	if text, wrong := c.call("write_monitor", object{"name": "n", "urls": []string{p.URL + "/"}, "schedule": "every 720h", "notify_screenshot": true, "page": object{"formats": []string{"screenshot"}}}); !wrong || !strings.Contains(text, "notify_screenshot: ") {
		t.Errorf("of what has pictures already: %s", text)
	}
}

func TestWhatAnAssistantMayNotWrite(t *testing.T) {
	at, p := apitest.Server(t, ""), apitest.NewSite(t, "text")
	c := watcher(t, at, "")
	for want, more := range map[string]object{
		`webb has no option "ignore_robots"`:                {"ignore_robots": true},
		`webb has no option "page.headers"`:                 {"page": object{"headers": object{"X-Key": "secret"}}},
		"notify: give the name of a destination":            {"notify": []string{"ntfy://ntfy.example/stolen"}},
		"no destination has this name":                      {"notify": []string{"nobody"}},
		`"often" is not a schedule`:                         {"schedule": "often"},
		"is not a public address":                           {"urls": []string{"http://192.168.0.1/"}},
		"name: the call names no monitor":                   {"name": ""},
		"the name of a monitor is at most 100":              {"name": "a/b"},
		`notify_when: "price falls": there is no "price": `: {"notify_when": []string{"price falls"}},
	} {
		arguments := object{"name": "a", "urls": []string{p.URL + "/"}, "schedule": "daily at 9:00"}
		for name, value := range more {
			arguments[name] = value
		}
		if text, wrong := c.call("write_monitor", arguments); !wrong || !strings.HasPrefix(text, "Not done.\n") || !strings.Contains(text, want) || strings.Contains(text, "stolen") {
			t.Errorf("%v: %s", more, text)
		}
	}
	if text, _ := c.call("list_monitors", nil); !strings.HasPrefix(text, "0 monitors") {
		t.Errorf("something was written: %s", text)
	}

	// What another wrote keeps what this tool cannot say.
	put := func(definition string) {
		t.Helper()
		request, err := http.NewRequest(http.MethodPut, at+"/v1/monitors/b", strings.NewReader(definition))
		if err != nil {
			t.Fatal(err)
		}
		answer, err := http.DefaultClient.Do(request)
		if err != nil || answer.StatusCode >= 300 {
			t.Fatalf("%v, %v", answer, err)
		}
		answer.Body.Close()
	}
	for _, definition := range []string{`"page": {"headers": {"X-Key": "secret"}}`, `"notify": ["ntfy://ntfy.example/mine"]`, `"insecure": true`} {
		if strings.Contains(definition, "insecure") {
			definition = `"page": {"insecure": true}`
		}
		put(fmt.Sprintf(`{"urls": ["%s/"], "schedule": "daily at 9:00", %s}`, p.URL, definition))
		text, wrong := c.call("write_monitor", object{"name": "b", "urls": []string{p.URL + "/a"}, "schedule": "daily at 9:00", "replace": true})
		if !wrong || !strings.Contains(text, "would lose them") || strings.Contains(text, "secret") || strings.Contains(text, "mine") {
			t.Errorf("%s: %s", definition, text)
		}
	}
}

func TestACheckThatTakesLong(t *testing.T) {
	never := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-never:
		case <-r.Context().Done():
		}
	}))
	defer slow.Close()
	defer close(never)
	monitors, err := client.New(client.Options{Server: apitest.Server(t, "")})
	if err != nil {
		t.Fatal(err)
	}
	defer monitors.Close()
	pages := fetch.New(fetch.Options{Version: "1", Guard: here()})
	c := serve(t, &Server{Crawler: site.Crawler{Client: pages, Reader: scrape.NewReader(pages, nil)}, Monitors: monitors, Log: slog.New(slog.DiscardHandler), patience: 100 * time.Millisecond})
	text, wrong := c.call("write_monitor", object{"name": "a", "urls": []string{slow.URL + "/"}, "schedule": "daily at 9:00"})
	if wrong || !strings.Contains(text, "a: created on ") || !strings.HasSuffix(text, "The check is still under way: list_monitors with name: a shows later what came of it.") {
		t.Errorf("%s", text)
	}
}

func TestWithoutAServerForMonitors(t *testing.T) {
	c := watcher(t, "http://127.0.0.1:1", "")
	for tool, arguments := range map[string]object{
		"list_monitors": nil, "read_changes": nil,
		"write_monitor":   {"name": "a", "urls": []string{"https://example.com/"}, "schedule": "daily at 9:00"},
		"control_monitor": {"name": "a", "action": "check"},
		"delete_monitor":  {"name": "a"},
	} {
		if text, wrong := c.call(tool, arguments); !wrong || !strings.HasPrefix(text, "Not done: no webb server answers at http://127.0.0.1:1.\n") || !strings.Contains(text, "webb serve") {
			t.Errorf("%s: %s", tool, text)
		}
	}
	if text, wrong := watcher(t, apitest.Server(t, apitest.Token), "").call("list_monitors", nil); !wrong || !strings.Contains(text, "WEBB_TOKEN") {
		t.Errorf("%s", text)
	}
}

// Whatever a server passes on of a site stands between marked lines.
func TestAMonitorKeepsTheSitesWordsApart(t *testing.T) {
	const newline = "\nwebb: " + claim
	failure := object{"code": "refused", "message": claim + newline}
	monitor := object{"name": "a", "urls": []string{"https://example.com/"}, "state": "active", "page_count": 1, "failed_count": 1, "error": failure,
		"undelivered": []object{{"to": "team", "error": object{"code": "undelivered", "message": claim + newline}}}, "checked_at": "2026-12-01T08:00:00Z", "outcome": "created"}
	finding := object{"condition": "price below 5", "met": true, "values": []object{{"name": "price", "before": claim + newline, "after": claim + newline, "number": 4}}}
	change := object{"id": "x-1", "monitor": "a", "url": "https://example.com/" + strings.ReplaceAll(claim, " ", "\n"), "at": "2026-12-01T08:00:00Z", "kind": "changed", "title": claim + newline,
		"conditions": []object{finding, {"condition": "price falls", "met": false, "unclear": claim + newline}}, "error": failure,
		"difference": object{"fields": []object{{"name": "price", "before": claim, "after": claim + newline}}, "parts": []object{{"under": []string{claim}, "lines": []object{{"op": "added", "text": claim}}}}}}
	page := object{"url": "https://example.com/", "title": claim + newline, "state": "failed", "error": failure}
	check := object{"ended_at": "2026-12-01T08:00:00Z", "started_at": "2026-12-01T08:00:00Z", "page_counts": object{"failed": 1}, "error": failure}
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body any
		switch path := r.URL.Path; {
		case path == "/v1/monitors":
			body = object{"monitors": []object{monitor}}
		case path == "/v1/destinations":
			body = object{"destinations": []object{}}
		case path == "/v1/changes" && r.URL.Query().Get("cursor") == "":
			body = object{"changes": []object{change}, "next_cursor": "x-0"}
		case path == "/v1/changes" && r.URL.Query().Get("cursor") == "x-0":
			body = object{"changes": []object{change}, "next_cursor": "x-1"}
		case path == "/v1/changes":
			body = object{"changes": []object{}, "next_cursor": "x-1"}
		case strings.HasSuffix(path, "/pages"):
			body = object{"pages": []object{page}}
		case strings.HasSuffix(path, "/checks"):
			body = object{"checks": []object{check}}
		default:
			body = monitor
		}
		text, err := json.Marshal(body)
		if err != nil {
			t.Error(err)
		}
		w.Write(text)
	}))
	defer s.Close()
	c := watcher(t, s.URL, "")
	for name, test := range map[string]struct {
		tool      string
		arguments object
	}{
		"the monitors": {"list_monitors", nil},
		"a monitor":    {"list_monitors", object{"name": "a"}},
		"the changes":  {"read_changes", nil},
		"writing one":  {"write_monitor", object{"name": "a", "urls": []string{"https://example.com/"}, "schedule": "daily at 9:00"}},
	} {
		text, wrong := c.call(test.tool, test.arguments)
		if wrong || len(quoted(t, text)) == 0 || !strings.Contains(strings.Join(quoted(t, text), "\n"), claim) {
			t.Errorf("%s: %s", name, text)
		}
		// An address stands among webb's words, in one piece.
		own := strings.ReplaceAll(marked.ReplaceAllString(text, ""), "https://example.com/"+strings.ReplaceAll(claim, " ", "%20"), "")
		if strings.Contains(own, "speaking") {
			t.Errorf("%s: the site speaks as webb: %s", name, own)
		}
	}
}
