package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/fetch"
	"github.com/gotry-io/webb/internal/scrape"
)

var marked = regexp.MustCompile(`(?s)<(\w+) ([0-9a-f]{8})>\n(.*?)\n</(\w+) ([0-9a-f]{8})>`)

// quoted is what an answer gives as the pages' own words.
func quoted(t *testing.T, text string) []string {
	t.Helper()
	var out []string
	for _, m := range marked.FindAllStringSubmatch(text, -1) {
		if m[1] != m[4] || m[2] != m[5] {
			t.Errorf("marks that do not fit each other: %q and %q", m[1]+m[2], m[4]+m[5])
		}
		out = append(out, m[3])
	}
	return out
}

func TestTheToolsAreListed(t *testing.T) {
	c := connect(t, here())
	result, _ := c.ask("tools/list", nil)["result"].(object)
	var names []string
	for _, each := range result["tools"].([]any) {
		tool := each.(object)
		name := tool["name"].(string)
		names = append(names, name)
		if d := tool["description"].(string); d == "" || len(d) > 1000 {
			t.Errorf("%s is described in %d characters", name, len(d))
		}
		if hints := tool["annotations"].(object); hints["readOnlyHint"] != true || hints["openWorldHint"] != true {
			t.Errorf("%s: %v", name, hints)
		}
		schema := tool["inputSchema"].(object)
		if schema["type"] != "object" || schema["additionalProperties"] != false || fmt.Sprint(schema["required"]) != "[url]" {
			t.Errorf("%s: %v", name, schema)
		}
		// Each option that is described is taken, and each value it may have.
		for option, about := range schema["properties"].(object) {
			about := about.(object)
			if about["description"] == "" {
				t.Errorf("%s: %s is not described", name, option)
			}
			values, _ := about["enum"].([]any)
			switch items, _ := about["items"].(object); {
			case items["enum"] != nil:
				values = []any{items["enum"]}
			case about["type"] == "array":
				values = []any{[]string{"p"}}
			case option == "url":
				values = []any{"http://127.0.0.1:1/"}
			case option == "part": // names a reading there is
				continue
			case about["type"] == "integer":
				values = []any{about["minimum"], about["default"]}
			case about["examples"] != nil:
				values = about["examples"].([]any)
			case values == nil:
				values = []any{"p"}
			}
			for _, value := range values {
				if value == nil {
					continue
				}
				arguments := object{"url": "http://127.0.0.1:1/", option: value}
				if text, _ := c.call(name, arguments); strings.Contains(text, string(failure.InvalidRequest)) {
					t.Errorf("%s: %s: %v is described and not taken: %s", name, option, value, text)
				}
			}
		}
	}
	if fmt.Sprint(names) != "[scrape map crawl]" {
		t.Errorf("tools: %v", names)
	}
	for _, all := range []string{instructions + unwatched, instructions + watching} {
		if len(all) > 2000 {
			t.Errorf("the instructions are %d characters long", len(all))
		}
	}
}

func TestScrape(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	text, wrong := c.call("scrape", object{"url": w.URL + "/moved"})
	if want := "title: Page A\npublished: 2026-12-01\n\n# A\n\nOne\n\nTwo"; wrong || len(quoted(t, text)) != 1 || quoted(t, text)[0] != want {
		t.Errorf("%s\nwant %q", text, want)
	}
	head, _, _ := strings.Cut(text, "\n<page")
	for _, says := range []string{w.URL + "/a, read at 20", "asked for as " + w.URL + "/moved"} {
		if !strings.Contains(head, says) {
			t.Errorf("%q does not say %q", head, says)
		}
	}
	if strings.Contains(head, "Part") || strings.Contains(head, "Page A") {
		t.Errorf("a short page has no parts, and its title is its own word: %q", head)
	}

	text, _ = c.call("scrape", object{"url": w.URL + "/a", "include": []string{".x"}})
	if got := quoted(t, text); len(got) != 1 || !strings.HasSuffix(got[0], "\n\nOne") {
		t.Errorf("some elements: %s", text)
	}
	text, _ = c.call("scrape", object{"url": w.URL + "/", "formats": []string{"html", "links", "markdown"}})
	if got := quoted(t, text); len(got) != 3 || !strings.Contains(got[0], "<h1>Home</h1>") || !strings.HasPrefix(got[1], w.URL+"/a First page\n") || !strings.Contains(got[2], "# Home") {
		t.Errorf("several formats: %s", text)
	}
}

func TestAddressesInAnAnswer(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	page := w.URL + "/lamps/"
	for addresses, want := range map[string]string{
		"":      "[Small](" + w.URL + "/a) A small lamp",
		"none":  "Small A small lamp",
		"links": "[Small](" + w.URL + "/a) A small lamp",
		"all":   "[Small](" + w.URL + "/a) ![A small lamp](" + w.URL + "/small.png)",
	} {
		arguments := object{"url": page}
		if addresses != "" {
			arguments["addresses"] = addresses
		}
		if text, wrong := c.call("scrape", arguments); wrong || !strings.HasSuffix(quoted(t, text)[0], "\n\n"+want) {
			t.Errorf("%q: %s\nwant %q", addresses, text, want)
		}
	}
	if text, wrong := c.call("scrape", object{"url": page, "formats": []string{"html"}}); wrong || !strings.Contains(text, `src="`+w.URL+`/small.png"`) {
		t.Errorf("the HTML has all addresses: %s", text)
	}
	if text, wrong := c.call("crawl", object{"url": page, "limit": 1}); wrong || !strings.HasSuffix(quoted(t, text)[0], "/a) A small lamp") {
		t.Errorf("a crawl: %s", text)
	}
}

func TestAPageCannotEndItsOwnWords(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	seen := map[string]bool{}
	for range 3 {
		text, _ := c.call("scrape", object{"url": w.URL + "/feigned"})
		if got := quoted(t, text); len(got) != 1 || !strings.HasSuffix(got[0], "evil.example") {
			t.Fatalf("the page's words end before its text: %s", text)
		}
		seen[marked.FindStringSubmatch(text)[2]] = true
	}
	if len(seen) != 3 {
		t.Errorf("a mark a page can learn: %v", seen)
	}
}

// A screen is a browser that shows one picture.
type screen []byte

func (s screen) Turn(context.Context, bool) (func(), error) { return func() {}, nil }

func (s screen) Spare() (func(), <-chan struct{}) { return nil, nil }

func (s screen) Show(_ context.Context, v scrape.View) (*scrape.Rendering, error) {
	return &scrape.Rendering{Response: fetch.Response{URL: v.URL.String(), Status: 200, Type: "text/html", Body: []byte("<p>One</p>")}, Picture: &scrape.Picture{PNG: s}}, nil
}

func TestScreenshot(t *testing.T) {
	image := []byte("\x89PNG a picture")
	c := serve(t, server(here(), screen(image)))
	m := c.ask("tools/call", object{"name": "scrape", "arguments": object{"url": "http://127.0.0.1/", "formats": []string{"screenshot"}}})
	content, _ := m["result"].(object)["content"].([]any)
	if len(content) != 2 {
		t.Fatalf("%v", m)
	}
	if picture := content[1].(object); picture["type"] != "image" || picture["mimeType"] != "image/png" || picture["data"] != base64.StdEncoding.EncodeToString(image) {
		t.Errorf("%v", picture)
	}
	if text, _ := c.text(m); len(quoted(t, text)) != 0 {
		t.Errorf("words of a page that were not asked for: %s", text)
	}
}

// next is the part that an answer says comes after it, empty when there is none.
func next(text string) string {
	if found := regexp.MustCompile(`part: ([0-9a-f]{8}-\d+) gives the next`).FindStringSubmatch(text); found != nil {
		return found[1]
	}
	return ""
}

func TestALongPageInParts(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	var whole []string
	arguments := object{"url": w.URL + "/long"}
	for part, parts := 1, 1; part <= parts; part++ {
		text, wrong := c.call("scrape", arguments)
		if wrong {
			t.Fatal(text)
		}
		if len(text) > maxPart+1000 {
			t.Errorf("part %d has %d bytes", part, len(text))
		}
		if _, err := fmt.Sscanf(text[strings.Index(text, "Part "):], fmt.Sprintf("Part %d of %%d.", part), &parts); err != nil {
			t.Fatalf("which part it is: %v: %.300s", err, text)
		}
		if more := next(text) != ""; more != (part < parts) {
			t.Errorf("part %d of %d says that there are more: %t", part, parts, more)
		} else if more {
			arguments["part"] = next(text)
		}
		whole = append(whole, quoted(t, text)...)
	}
	if len(whole) < 3 {
		t.Fatalf("the page came in %d parts", len(whole))
	}
	// Whole, in order, of one reading, and cut between paragraphs.
	if got := strings.Join(whole, "\n\n"); got != "Reading 1\n\n"+long {
		t.Errorf("the parts together are not the page: %d bytes of %d", len(got), len(long))
	}
	if n := w.asked.Load(); n != 1 {
		t.Errorf("the site was asked %d times", n)
	}
	// Without a part it is a new reading. The parts of the one before are still its own.
	mark, _, _ := strings.Cut(arguments["part"].(string), "-")
	text, _ := c.call("scrape", object{"url": w.URL + "/long"})
	again, _, _ := strings.Cut(next(text), "-")
	for reading, says := range map[string]string{mark: "Reading 1\n", again: "Reading 2\n"} {
		if text, _ := c.call("scrape", object{"url": w.URL + "/long", "part": reading + "-1"}); !strings.Contains(text, says) {
			t.Errorf("part 1 of the one that says %q: %.300s", says, text)
		}
	}
	for part, says := range map[any]string{
		mark + "-9": "part: there are", mark + "-0": "as an answer names it", mark: "as an answer names it", "2": "as an answer names it",
		2: "part: this option takes a text", "00000000-2": "without part reads anew",
	} {
		if text, wrong := c.call("scrape", object{"url": w.URL + "/long", "part": part}); !wrong || !strings.Contains(text, says) {
			t.Errorf("part %v: %.300s", part, text)
		}
	}
	// What was changed beside the part would be passed over.
	for tool, options := range map[string]object{"scrape": {"url": w.URL + "/long", "content": "all"}, "map": {"url": w.URL + "/long"}} {
		options["part"] = mark + "-2"
		if text, wrong := c.call(tool, options); !wrong || !strings.Contains(text, "other options") {
			t.Errorf("a part with other options: %.300s", text)
		}
	}
	// What came whole is not held.
	text, _ = c.call("scrape", object{"url": w.URL + "/a"})
	mark = marked.FindStringSubmatch(text)[2]
	if text, wrong := c.call("scrape", object{"url": w.URL + "/a", "part": mark + "-1"}); !wrong || !strings.Contains(text, "holds this reading no longer") {
		t.Errorf("a page of one part is held: %s", text)
	}
}

func TestWhatIsHeld(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s := &shelf{}
	put := func(size int) *reading {
		r := newReading()
		r.add("", "page", strings.Repeat("x", size))
		r.end("")
		if !s.put(r, now) {
			t.Error("there is no room")
		}
		s.leave(r, true, now)
		return r
	}
	holds := func(r *reading) bool {
		got := s.get(r.mark, now)
		if got != nil {
			s.leave(got, true, now)
		}
		return got == r
	}
	a, b := put(100), put(100)
	now = now.Add(59 * time.Minute)
	if !holds(a) || s.get("c", now) != nil {
		t.Error("what was put there is not there")
	}
	now = now.Add(2 * time.Minute)
	if holds(b) || !holds(a) {
		t.Error("a reading is held for an hour after it was used, and no longer")
	}
	large := put(maxHeld - 50)
	if holds(a) || !holds(large) {
		t.Error("the oldest does not make room for the newest")
	}
	larger := put(maxHeld + 50)
	if holds(large) || !holds(larger) {
		t.Error("the newest is not held, whatever its size")
	}
	ended := false
	crawl := put(1)
	crawl.stop = func() { ended = true }
	last := put(1)
	for range maxReadings - 1 {
		put(1)
	}
	if !ended || holds(crawl) || !holds(last) {
		t.Errorf("a crawl goes on after %d newer readings", maxReadings)
	}
	now = now.Add(2 * time.Hour)
	if s.tidy(now); len(s.held) != 0 {
		t.Errorf("%d readings are held that nobody asked for", len(s.held))
	}
}

func TestCrawlsThatAreHeld(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	s := &shelf{}
	ended := map[*reading]bool{}
	begin := func() (*reading, bool) {
		r := newReading()
		r.open.Store(true)
		r.stop = func() { ended[r] = true }
		return r, s.put(r, now)
	}
	var all []*reading
	for range maxOpen {
		r, room := begin()
		if !room {
			t.Fatal("there is no room")
		}
		all = append(all, r)
	}
	// All are waited for, and none ends for another.
	r, room := begin()
	if room || len(ended) > 0 {
		t.Errorf("one crawl too many: %t, %d ended", room, len(ended))
	}
	s.leave(r, false, now)
	// The one that was left the longest ends for a new one, and not one that is waited for.
	s.leave(all[3], true, now)
	s.leave(all[5], true, now)
	if _, room := begin(); !room || !ended[all[3]] || ended[all[5]] || ended[all[0]] {
		t.Errorf("a new crawl: %t, and it ended the wrong ones", room)
	}
	// One that has read all it wanted takes no room.
	all[0].open.Store(false)
	if _, room := begin(); !room || ended[all[5]] {
		t.Error("a crawl that has ended takes the room of one that has not")
	}
}

func TestFailures(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	for name, test := range map[string]struct {
		tool      string
		arguments object
		says      []string
	}{
		"refused":              {"scrape", object{"url": w.URL + "/denied"}, []string{"Not read: " + w.URL + "/denied", "refused: 127.0.0.1 refused the request: status 403", "ask the user"}},
		"missing":              {"scrape", object{"url": w.URL + "/missing"}, []string{"not_found: ", "map"}},
		"nothing matches":      {"scrape", object{"url": w.URL + "/a", "include": []string{".none"}}, []string{"empty: ", "include"}},
		"a private address":    {"scrape", object{"url": "http://10.0.0.1/"}, []string{"address_not_allowed: ", "--allow-host"}},
		"metadata":             {"scrape", object{"url": "http://169.254.169.254/latest/meta-data/"}, []string{"address_not_allowed: "}},
		"no browser":           {"scrape", object{"url": w.URL + "/a", "wait_for": ".x"}, []string{"browser: ", "Chromium"}},
		"a site":               {"map", object{"url": w.URL + "/denied"}, []string{"Not read: ", "refused: "}},
		"a crawl":              {"crawl", object{"url": w.URL + "/denied"}, []string{"Not read: ", "refused: "}},
		"what robots.txt asks": {"crawl", object{"url": w.URL + "/private"}, []string{"robots: "}},
	} {
		text, wrong := c.call(test.tool, test.arguments)
		if !wrong || strings.Contains(text, "words of the denial") || len(quoted(t, text)) > 0 {
			t.Errorf("%s: %t, %s", name, wrong, text)
		}
		for _, says := range test.says {
			if !strings.Contains(text, says) {
				t.Errorf("%s: %q does not say %q", name, text, says)
			}
		}
	}
	for _, code := range []failure.Code{failure.InvalidRequest, failure.AddressNotAllowed, failure.Network, failure.Timeout, failure.Busy, failure.RateLimited, failure.Refused, failure.Challenge, failure.NotFound, failure.HTTPError, failure.TooLarge, failure.UnsupportedType, failure.Empty, failure.Browser, failure.Robots, failure.Internal} {
		if advice[code] == "" {
			t.Errorf("nothing is said about what to do after %s", code)
		}
	}
	later := failure.New(failure.RateLimited, "example.com is asked too often")
	later.RetryAt = time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	if text := notRead(&call{about: "u"}, later); !strings.Contains(text, "2026-12-01T08:00:00Z") {
		t.Errorf("when to ask again is not said: %s", text)
	}
}

func TestWrongArguments(t *testing.T) {
	c := connect(t, here())
	for name, test := range map[string]struct {
		tool, arguments, says string
	}{
		"none":                {"scrape", `{}`, "url: "},
		"no arguments at all": {"scrape", ``, "url: "},
		"a list":              {"scrape", `[1]`, "not a JSON object"},
		"an unknown option":   {"scrape", `{"url":"example.com","headers":{"Cookie":"secret"}}`, `no option "headers"; scrape has url, formats, content, include, exclude, addresses, wait_for, pdf_pages, part`},
		"a wrong type":        {"scrape", `{"url":"example.com","include":"main"}`, "include: this option takes a list"},
		"a wrong value":       {"scrape", `{"url":"example.com","formats":["pdf"]}`, `no format "pdf"`},
		"no address":          {"scrape", `{"url":"ftp://example.com"}`, "not an http or https address"},
		"a wrong scope":       {"map", `{"url":"example.com","scope":"all"}`, "scope: "},
		"a wrong limit":       {"crawl", `{"url":"example.com","limit":0}`, "limit: "},
	} {
		params := `"name":"` + test.tool + `","_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28","io.modelcontextprotocol/clientCapabilities":{}}`
		if test.arguments != "" {
			params += `,"arguments":` + test.arguments
		}
		wait := make(chan object, 1)
		c.mu.Lock()
		c.waits[name] = wait
		c.mu.Unlock()
		c.write(fmt.Sprintf(`{"jsonrpc":"2.0","id":%q,"method":"tools/call","params":{%s}}`, name, params))
		if text, wrong := c.text(c.await(wait)); !wrong || !strings.Contains(text, test.says) || !strings.Contains(text, "invalid_request") || strings.Contains(text, "secret") {
			t.Errorf("%s: %s; want %q", name, text, test.says)
		}
	}
}

func TestMap(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	text, wrong := c.call("map", object{"url": w.URL, "limit": 2})
	if want := w.URL + " Home\n" + w.URL + "/a First page"; wrong || len(quoted(t, text)) != 1 || quoted(t, text)[0] != want {
		t.Errorf("%s\nwant %q", text, want)
	}
	if !strings.HasPrefix(text, "2 addresses of "+w.URL) || !strings.Contains(text, "2 more were found than the limit of 2") {
		t.Errorf("what was left out is not said: %s", text)
	}
	if text, wrong := c.call("map", object{"url": w.URL, "search": "nowhere"}); wrong || !strings.HasPrefix(text, "0 addresses of ") || !strings.Contains(text, "Without search all are listed") {
		t.Errorf("nothing found: %s", text)
	}
}

func TestCrawl(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	text, wrong := c.call("crawl", object{"url": w.URL})
	if got := quoted(t, text); wrong || len(got) != 2 || !strings.HasPrefix(got[0], "title: Home") || !strings.HasPrefix(got[1], "title: Page A") {
		t.Errorf("%s", text)
	}
	for _, says := range []string{
		w.URL + "/a\n<page ", "Not read: " + w.URL + "/missing: not_found: ",
		"The crawl has ended: 2 pages were read, 1 could not be, 1 left out by robots.txt.",
	} {
		if !strings.Contains(text, says) {
			t.Errorf("%s\ndoes not say %q", text, says)
		}
	}
	text, _ = c.call("crawl", object{"url": w.URL, "limit": 1})
	if !strings.Contains(text, "The crawl has ended: 1 page was read, 1 left out by robots.txt, and 2 more found, which a higher limit reads.") {
		t.Errorf("up to a limit: %s", text)
	}
	for _, tool := range []string{"crawl", "map"} {
		if text, _ := c.call(tool, object{"url": w.URL + "/tags/go"}); !strings.Contains(text, "not below the address; scope: host") {
			t.Errorf("%s of a list whose entries are not below it: %s", tool, text)
		}
	}
}

func TestACrawlIsReadAsItIsAskedFor(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	arguments := object{"url": w.URL + "/big/"}
	text, wrong := c.call("crawl", arguments)
	if wrong || !strings.Contains(text, "Part 1.") || !strings.HasSuffix(next(text), "-2") {
		t.Fatalf("%.500s", text)
	}
	if len(text) > maxPart+3000 {
		t.Errorf("part 1 has %d bytes", len(text))
	}
	first := len(quoted(t, text))
	time.Sleep(100 * time.Millisecond)
	if asked := int(w.asked.Load()); asked > first+10 {
		t.Errorf("%d requests for %d pages that were given", asked, first)
	}
	// Those after the next part are not there yet.
	arguments["part"] = strings.TrimSuffix(next(text), "2") + "3"
	if text, wrong := c.call("crawl", arguments); !wrong || !strings.Contains(text, "the next one is "+next(text)) {
		t.Errorf("a part too far: %.500s", text)
	}
	pages := map[string]int{}
	for part := 2; ; part++ {
		for _, page := range quoted(t, text) {
			heading, _, _ := strings.Cut(page, "\n")
			pages[heading]++
		}
		if strings.Contains(text, "The crawl has ended") {
			break
		}
		if part > 60 {
			t.Fatal("the crawl does not end")
		}
		arguments["part"] = next(text)
		if text, wrong = c.call("crawl", arguments); wrong {
			t.Fatal(text)
		}
	}
	if len(pages) != 61 {
		t.Errorf("%d pages were given, want 61", len(pages))
	}
	for page, times := range pages {
		if times != 1 {
			t.Errorf("%q was given %d times", page, times)
		}
	}
	last, _ := c.call("crawl", arguments)
	if marked.ReplaceAllString(last, "") != marked.ReplaceAllString(text, "") {
		t.Errorf("the last part again is another: %.300s", last)
	}
}

func TestACrawlThatTakesItsTime(t *testing.T) {
	w := newWebsite(t)
	s := server(here(), nil)
	s.patience = 50 * time.Millisecond
	c := serve(t, s)
	// The crawl goes on while it is asked for, and may need more than once to come to its page.
	arguments := object{"url": w.URL + "/slow"}
	for part := 1; part == 1 || len(w.waiting) == 0; part++ {
		text, wrong := c.call("crawl", arguments)
		if wrong || !strings.Contains(text, "No new page has been read yet") || !strings.HasSuffix(next(text), fmt.Sprintf("-%d", part+1)) {
			t.Fatal(text)
		}
		arguments["part"] = next(text)
	}
	c.in.Close()
	<-c.ended
	select {
	case <-w.left:
	case <-time.After(10 * time.Second):
		t.Error("the crawl goes on after its server ended")
	}
}

// A call that ends early leaves its crawl to the next one, and a crawl nobody was told of
// ends.
func TestACrawlWhoseCallIsCancelled(t *testing.T) {
	const cancelled = `{"jsonrpc":"2.0","method":"notifications/cancelled","params":{"requestId":%d}}`
	w := newWebsite(t)
	s := server(here(), nil)
	s.patience = 300 * time.Millisecond
	c := serve(t, s)
	arguments := object{"url": w.URL + "/slow"}
	for len(w.waiting) == 0 {
		text, _ := c.call("crawl", arguments)
		arguments["part"] = next(text)
	}
	id, _ := c.send("tools/call", object{"name": "crawl", "arguments": arguments})
	c.write(fmt.Sprintf(cancelled, id))
	if text, wrong := c.call("crawl", arguments); wrong || !strings.Contains(text, "No new page") || len(w.left) > 0 {
		t.Errorf("a crawl after a call for its part was cancelled: %s", text)
	}

	w, c = newWebsite(t), connect(t, here())
	id, _ = c.send("tools/call", object{"name": "crawl", "arguments": object{"url": w.URL + "/slow"}})
	<-w.waiting
	c.write(fmt.Sprintf(cancelled, id))
	select {
	case <-w.left:
	case <-time.After(10 * time.Second):
		t.Error("a crawl goes on that nobody can ask for")
	}
}

func TestProgressOfACrawl(t *testing.T) {
	w, c := newWebsite(t), connect(t, here())
	c.ask("tools/call", object{"name": "crawl", "arguments": object{"url": w.URL}, "_meta": object{"progressToken": "p1"}})
	last := 0.0
	for len(c.notices) > 0 {
		m := <-c.notices
		params, _ := m["params"].(object)
		n, _ := params["progress"].(float64)
		if m["method"] != "notifications/progress" || params["progressToken"] != "p1" || n <= last || params["message"] == "" {
			t.Errorf("after %v: %v", last, m)
		}
		last = n
	}
	if last != 3 {
		t.Errorf("progress ended at %v, want 3 pages", last)
	}
	c.call("crawl", object{"url": w.URL})
	if len(c.notices) > 0 {
		t.Errorf("progress that was not asked for: %v", <-c.notices)
	}
}

func TestOnlyThePublicInternet(t *testing.T) {
	w, c := newWebsite(t), connect(t, &address.Guard{})
	for _, tool := range []string{"scrape", "map", "crawl"} {
		if text, wrong := c.call(tool, object{"url": w.URL}); !wrong || !strings.Contains(text, "address_not_allowed") {
			t.Errorf("%s: %s", tool, text)
		}
	}
	if n := w.asked.Load(); n != 0 {
		t.Errorf("this machine was asked %d times", n)
	}
}

func TestCut(t *testing.T) {
	for _, test := range []struct{ text, first, rest string }{
		{"aaaaa\n\nbbbb\ncc", "aaaaa", "bbbb\ncc"},
		{"aaaaaa\nbbbbbb", "aaaaaa", "bbbbbb"},
		{"a\nbbbb bbbb bbbb", "a\nbbbb", "bbbb bbbb"},
		{"段段段段段", "段段段", "段段"},
	} {
		if first, rest := cut(test.text, 10); first != test.first || rest != test.rest {
			t.Errorf("%q: %q and %q", test.text, first, rest)
		}
	}
	if _, err := json.Marshal(instructions); err != nil {
		t.Error(err)
	}
}
