package changedetection

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/file"
	"github.com/gotry-io/webb/internal/monitors"
)

// The watches and groups of the tests have these names in a backup.
const (
	first  = "11111111-1111-4111-8111-111111111111"
	second = "22222222-2222-4222-8222-222222222222"
	third  = "33333333-3333-4333-8333-333333333333"
	shops  = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	news   = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
)

// zipOf writes a zip with these files, and returns its name.
func zipOf(t testing.TB, files map[string]string) string {
	t.Helper()
	var out bytes.Buffer
	to := zip.NewWriter(&out)
	for name, text := range files {
		w, err := to.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(text)); err != nil {
			t.Fatal(err)
		}
	}
	if err := to.Close(); err != nil {
		t.Fatal(err)
	}
	return written(t, "backup.zip", out.String())
}

func written(t testing.TB, name, text string) string {
	t.Helper()
	name = filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return name
}

// made is the file made of a backup, and its text.
func made(t testing.TB, name string) (*File, string) {
	t.Helper()
	b, err := Open(name)
	if err != nil {
		t.Fatal(err)
	}
	f, err := b.Monitors(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := file.Write(&out, f.About, f.Monitors); err != nil {
		t.Fatal(err)
	}
	return f, out.String()
}

// of is what becomes of a watch at https://example.com/ with these options, given as JSON,
// and with these settings of the application and of requests.
func of(t testing.TB, options, application, requests string) string {
	t.Helper()
	_, out := made(t, zipOf(t, map[string]string{
		newForm:               `{"settings": {"application": {` + application + `}, "requests": {` + requests + `}}}`,
		first + "/watch.json": `{"url": "https://example.com/", "title": "Plans", ` + options + `}`,
	}))
	_, out, _ = strings.Cut(out, "monitors:\n")
	return out
}

// everything is a backup whose watches use much of what there is, with a word in all that is
// secret.
func everything() map[string]string {
	return map[string]string{
		newForm: `{"note": "Hello", "settings": {
			"headers": {"Accept-Language": "de"},
			"requests": {"time_between_check": {"weeks": null, "days": null, "hours": 3, "minutes": null, "seconds": null}, "proxy": "hush-proxy", "extra_proxies": [{"proxy_name": "a", "proxy_url": "http://a:hush-extra@proxy.example.com"}]},
			"application": {"password": "hush-password", "api_access_token": "hush-api", "rss_access_token": "hush-rss", "llm": {"api_key": "hush-llm"}, "schema_version": 36,
				"scheduler_timezone_default": "Europe/Berlin", "fetch_backend": "html_requests",
				"notification_urls": ["discord://hush-id/hush-token", "mailtos://a:hush-mail@example.com"], "tags": {"` + shops + `": {"title": "old"}}}}}`,
		first + "/watch.json": `{"url": "https://www.example.com/laptop", "uuid": "` + first + `", "date_created": 1, "title": "Example Laptop\u001b[2J", "tags": ["` + shops + `"],
			"include_filters": ["//*[@id=\"buy\"]/div[2]"], "trigger_text": ["In stock"], "text_should_not_be_present": ["Refurbished"], "ignore_text": ["Last updated"],
			"extract_lines_containing": [], "time_between_check": {"minutes": 30}, "time_between_check_use_default": false,
			"time_schedule_limit": {"enabled": true, "timezone": "", "monday": {"enabled": true, "start_time": "08:00", "duration": {"hours": "10", "minutes": "00"}}, "tuesday": {"enabled": true, "start_time": "08:00", "duration": {"hours": "10", "minutes": "00"}}},
			"fetch_backend": "html_webdriver", "browser_steps": [{"operation": "Choose one"}, {"operation": "Goto site"}, {"operation": "Click element if exists", "selector": "#accept", "optional_value": ""}],
			"last_checked": 1796115600, "previous_md5": "0"}`,
		second + "/watch.json": `{"url": "https://a:hush-user@example.com/search?q=lamp&api_key=hush-key#token=hush-fragment", "date_created": 2, "method": "POST", "body": "hush-body", "sort_text_alphabetically": true, "notification_urls": ["gotify://example.com/hush-gotify"], "notification_body": "hush-message", "proxy": "http://hush-own"}`,
		third + "/watch.json": `{"url": "https://shop.example.com/desk", "date_created": 3, "page_title": "Desk", "processor": "restock_diff", "content-type": "text/html", "headers": {"Cookie": "hush-cookie"},
			"fetch_backend": "html_webdriver", "webdriver_delay": 5, "browser_steps": [{"operation": "Enter text in field", "selector": "#code", "optional_value": "hush-typed"}, {"operation": "Press Enter"}]}`,
		third + "/headers.txt":       "# ours\nX-Token: hush-file\n",
		third + "/restock_diff.json": `{"restock_diff": {"in_stock_processing": "in_stock_only", "follow_price_changes": true, "price_change_threshold_percent": 5.0, "price_change_max": null}}`,
		third + "/1796115600.txt":    "hush-page",
		shops + "/tag.json":          `{"title": "Shops", "subtractive_selectors": [".banner"], "notification_group_mode": "add", "notification_urls": ["slack://hush-slack"]}`,
		"url-list.txt":               "https://example.com/hush-list",
	}
}

func TestABackup(t *testing.T) {
	f, out := made(t, zipOf(t, everything()))
	want, err := os.ReadFile("testdata/everything.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if out != string(want) {
		t.Errorf("%s\nwant\n%s", out, want)
	}
	if !slices.Equal(f.Out, []string{"example.com-search"}) || f.Less != 0 || !f.Hidden || !slices.Equal(f.Names, []string{"WEBB_NOTIFY_SLACK", "WEBB_NOTIFY_GOTIFY", "WEBB_NOTIFY_DISCORD", "WEBB_NOTIFY_EMAIL", "WEBB_PROXY_OTHER"}) {
		t.Errorf("%v, %d, %t, %v", f.Out, f.Less, f.Hidden, f.Names)
	}
	if strings.Contains(out, "hush") || strings.Contains(out, "\x1b") {
		t.Errorf("it holds a secret or a control character: %s", out)
	}
}

func TestDestinations(t *testing.T) {
	to := newDestinations()
	for _, address := range []string{"gotifys://example.com/hush", "matrixs://hush@example.com/#room", "matrixs://hush@example.com/#other", "apprises://example.com/hush", "https://example.com/hush", "hush", "https://hooks.slack.com/services/hush"} {
		to.add(address, "of a watch")
	}
	want := []string{
		"WEBB_NOTIFY_GOTIFY: gotify://gotify.example.com/token, with the token of an application there. It was gotifys://…, of a watch.",
		"WEBB_NOTIFY_MATRIXS: apprise://apprise.example.com/matrixs, an Apprise server that has the old address under the key matrixs. It was matrixs://…, of a watch.",
		"WEBB_NOTIFY_MATRIXS_2: apprise://apprise.example.com/matrixs_2, an Apprise server that has the old address under the key matrixs_2. It was matrixs://…, of a watch.",
		"WEBB_NOTIFY_APPRISE: apprise://apprise.example.com/key, an Apprise server and the key it has for where to send. It was apprises://…, of a watch.",
		"WEBB_NOTIFY_OTHER: webb has no such destination. Put another behind this name, or take it out of the monitors. It was https://…, of a watch.",
		"WEBB_NOTIFY_OTHER_2: webb has no such destination. Put another behind this name, or take it out of the monitors. It was an address without a kind, of a watch.",
		"WEBB_NOTIFY_SLACK: https://hooks.slack.com/services/…, the address of a Slack webhook. It was https://…, of a watch.",
		"An Apprise server is a program that you run beside webb, and that writes to the services changedetection.io did. It takes the old addresses as they are: https://github.com/gotry-io/webb/blob/main/docs/recipes/watching.md#to-any-other-service",
	}
	if got := to.about(); !slices.Equal(got, want) {
		t.Errorf("%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	// Who needs none does not read of it.
	if to = newDestinations(); to.add("gotify://example.com/hush", "of a watch") != "gotify" || len(to.about()) != 1 {
		t.Errorf("%s", to.about())
	}
}

func TestProxies(t *testing.T) {
	by := newProxies()
	for id, want := range map[string]string{"usa-1": "usa_1", "no-proxy": "direct", "http://a:hush@proxy.example.com": "other"} {
		if got := by.add(id); got != want || by.add(id) != want {
			t.Errorf("%s: %s, want %s", id, got, want)
		}
	}
	want := []string{
		"WEBB_PROXY_DIRECT: direct, for the pages that changedetection.io reads without a proxy.",
		"WEBB_PROXY_OTHER: http://…, https://… or socks5://…, the address that a watch had in the place of a name.",
		"WEBB_PROXY_USA_1: http://…, https://… or socks5://…, the address of “usa-1”.",
	}
	if got := slices.Sorted(slices.Values(by.about())); !slices.Equal(got, want) {
		t.Errorf("%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestADirectoryIsReadAsItsBackupIs(t *testing.T) {
	dir := t.TempDir()
	for name, text := range everything() {
		name = filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	_, want := made(t, zipOf(t, everything()))
	if _, out := made(t, dir); out != want {
		t.Errorf("%s\nwant\n%s", out, want)
	}
	// What a link leads to outside is not read, and headers for all are.
	outside := written(t, "outside.json", `{"url": "https://example.com/outside"}`)
	if err := os.Remove(filepath.Join(dir, second, "watch.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, second, "watch.json")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "headers-shops.txt"), []byte("X-Shop: hush"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, out := made(t, dir)
	if strings.Contains(out, "outside") || strings.Contains(out, "hush") || strings.Count(out, "X-Shop: …") != 1 {
		t.Errorf("%s", out)
	}
}

func TestTheFileOfAnEarlierVersion(t *testing.T) {
	text := `{"note": "Hello", "watching": {
		"` + second + `": {"url": "https://example.com/news", "tag": "Reading, Daily", "title": null, "date_created": 20, "css_filter": "#news", "minutes_between_check": 90, "headers": {}, "in_stock_only": false},
		"` + first + `": {"url": "https://example.com/news", "tags": ["` + news + `"], "date_created": 10, "time_between_check": {"weeks": null, "days": null, "hours": 5, "minutes": null, "seconds": null}, "css_filter": "", "include_filters": []},
		"` + third + `": {"url": "https://example.com/desk", "date_created": 30, "processor": "restock_diff", "in_stock_only": false, "time_between_check": {"hours": 5}}
	}, "settings": {"requests": {"time_between_check": {"hours": 5}}, "application": {"password": "hush", "timezone": "Asia/Tokyo", "notification_urls": [], "tags": {"` + news + `": {"title": "News", "notification_urls": ["tgram://hush/1"]}}}}}`
	_, out := made(t, written(t, "url-watches.json", text))
	_, out, _ = strings.Cut(out, "monitors:\n")
	want := `  # the watch 11111111-1111-4111-8111-111111111111 · group: News
  example.com-news:
    urls:
    - https://example.com/news
    page:
      content: all
    schedule: every 5h
    timezone: Asia/Tokyo
    notify:
    - telegram

  # the watch 22222222-2222-4222-8222-222222222222 · groups: Reading, Daily
  example.com-news-2:
    urls:
    - https://example.com/news
    page:
      include:
      - '#news'
    schedule: every 1h30m
    timezone: Asia/Tokyo
`
	if !strings.HasPrefix(out, want) || !strings.Contains(out, "- availability lacks 'in stock' and availability lacks") {
		t.Errorf("%s\nwant\n%s", out, want)
	}
	// A backup holds this file beside the newer ones when there was an update.
	both := everything()
	both[oldForm] = text
	_, newer := made(t, zipOf(t, everything()))
	if _, out := made(t, zipOf(t, both)); out != newer {
		t.Errorf("of both, the older one was read: %s", out)
	}
	_, older := made(t, written(t, "url-watches.json", text))
	if _, zipped := made(t, zipOf(t, map[string]string{oldForm: text})); zipped != older {
		t.Errorf("%s\nwant\n%s", zipped, older)
	}
}

// days are days of a schedule, all with the same hours.
func days(from string, hours int, names ...string) string {
	var out []string
	for _, name := range names {
		out = append(out, fmt.Sprintf(`"%s": {"enabled": true, "start_time": "%s", "duration": {"hours": "%d", "minutes": "00"}}`, name, from, hours))
	}
	return strings.Join(out, ", ")
}

func ids(n int) (out []string) {
	for i := range n {
		out = append(out, fmt.Sprintf(`"#a%d"`, i))
	}
	return out
}

func TestWhatBecomesOfAnOption(t *testing.T) {
	type is struct {
		options, application, requests string
		want                           []string // parts of what is written
		not                            string   // no part of it
	}
	for name, c := range map[string]is{
		"nothing":      {``, ``, ``, []string{"  # Plans\n  plans:\n    urls:\n    - https://example.com/\n    page:\n      content: all\n    schedule: every 3h\n"}, "left out"},
		"a CSS filter": {`"include_filters": [".price", " .stock ", ""]`, ``, ``, []string{"include:\n      - .price\n      - .stock\n"}, "content"},
		"a filter without a counterpart": {`"include_filters": [".price", "//div[count(p)=2]"], "trigger_text": ["a"]`, ``, ``,
			[]string{"content: all", "include_filters is left out: webb has no counterpart of “//div[count(p)=2]”, so the whole page is compared", "trigger_text is left out: webb tells of every change, since it compares more"}, "notify_when:\n"},
		"an attribute":       {`"include_filters": ["//meta[@name='price']/@content"]`, ``, ``, []string{"fields:\n        content:\n          selector: meta[name=\"price\"]\n          attribute: content\n"}, "content: all"},
		"a filter on JSON":   {`"include_filters": ["json:$.offers[0].price", "jq:.a.price"], "content-type": "application/json"`, ``, ``, []string{"fields:\n        price:\n          path: offers.0.price\n        price_2:\n          path: a.price\n"}, "left out"},
		"JSON within a page": {`"include_filters": ["json:$.offers.price"], "content-type": "text/html; charset=utf-8"`, ``, ``, []string{"selector: script[type='application/ld+json']\n          path: offers.price\n"}, "left out"},
		"more than a path":   {`"include_filters": ["json:$.items[*].price"], "content-type": "application/json"`, ``, ``, []string{"items:\n          path: items\n", "a part of include_filters is left out", "In place of “json:$.items[*].price”, the field items"}, ""},
		"JSON and the page":  {`"include_filters": ["json:$.offers.price", ".stock"], "content-type": "text/html"`, ``, ``, []string{"formats:\n      - markdown\n      include:\n      - .stock\n      fields:\n"}, "content"},
		"a filter on a feed": {`"include_filters": ["//item/title"], "content-type": "application/rss+xml"`, ``, ``, []string{"content: all", "include_filters is left out", "page.entries: {}"}, "include:\n"},
		"offers":             {`"track_ldjson_price_data": "accepted", "content-type": "text/html"`, ``, ``, []string{"page:\n      product: true\n    schedule"}, "markdown"},
		"elements to remove": {`"subtractive_selectors": ["header", "//*[contains(text(), 'Advertisement')]", "/html/body/p[3]/following::p"]`, `"global_subtractive_selectors": ["footer", "header"]`, ``, []string{"exclude:\n      - header\n      - :contains(\"Advertisement\"):not(:has(:contains(\"Advertisement\")))\n      - footer\n", "in any case of its letters", "subtractive_selectors is left out: webb has no counterpart of “/html/body/p[3]/following::p”"}, ""},
		"lines to ignore": {`"ignore_text": ["Seen \"5\" times", "/[0-9]+ views/", "/(?=a)b/", "/a.*b/s", "C:\\data"]`, `"global_ignore_text": ["Updated"]`, ``,
			[]string{"exclude_lines:\n      - Seen \"5\" times\n      - /[0-9]+ views/i\n      - /C:\\\\data/i\n      - Updated\n", "ignore_text is left out: webb cannot look for “/(?=a)b/”, “/a.*b/s”, so lines with it are compared"}, "exclude:"},
		"lines to ignore and to wait for": {`"ignore_text": ["Updated"], "trigger_text": ["In stock"]`, ``, ``, []string{"exclude_lines:\n      - Updated\n", "page has 'In stock'\n", "# ignore_text: webb leaves these lines out of the page, so notify_when does not find what stands in them"}, "left out"},
		"lines to compare":                {`"extract_lines_containing": ["Engineer", "/^C/"], "trigger_text": ["Berlin"], "ignore_text": ["closed"]`, ``, ``, []string{"include_lines:\n      - Engineer\n      - //\\^C//i\n      exclude_lines:\n      - closed\n", "- page has 'Berlin'\n"}, "left out"},
		"too much to look for":            {`"extract_lines_containing": ["a", "` + strings.Repeat("é", 1001) + `"], "trigger_text": ["b"]`, ``, ``, []string{"extract_lines_containing is left out: webb cannot look for “é", "so it compares all lines", "trigger_text is left out: webb tells of every change, since it compares more"}, "_lines:\n"},
		"lines of JSON": {`"include_filters": ["json:$.a"], "ignore_text": ["b"], "extract_text": ["/c/"], "filter_text_removed": false`, ``, ``,
			[]string{"ignore_text is left out: webb compares these values whole, also with “b” in them", "extract_text is left out: webb compares these values whole", "filter_text_removed is left out: webb tells of every change of these values"}, "_lines"},
		"lines and a value": {`"include_filters": ["main", "//meta[@name='price']/@content"], "ignore_text": ["b"], "filter_text_removed": false`, ``, ``,
			[]string{"exclude_lines:\n      - b\n", "a part of ignore_text is left out: webb compares the values of fields whole", "notify_when:\n    - page adds\n    - content changes\n"}, ""},
		"a text to wait for":  {`"trigger_text": ["It's here", "/v[0-9]+/"]`, ``, ``, []string{"notify_when:\n    - page has 'It''s here'\n    - page has '/v[0-9]+/i'\n", "trigger_text: webb tells when this comes to be so"}, "left out"},
		"a text in a value":   {`"include_filters": ["json:$.a", "json:$.b"], "trigger_text": ["x"], "text_should_not_be_present": ["y"]`, ``, ``, []string{"- a has 'x' and a lacks 'y' and b lacks 'y'\n    - b has 'x' and a lacks 'y' and b lacks 'y'\n"}, "page has"},
		"a text to be gone":   {`"text_should_not_be_present": ["Sold out"]`, ``, ``, []string{"text_should_not_be_present is left out: webb tells of every change", "this goes under notify_when: page lacks 'Sold out'"}, "notify_when:\n"},
		"a form not to match": {`"trigger_text": ["a"], "text_should_not_be_present": ["/b+/"]`, ``, ``, []string{"- page has 'a' and page lacks '/b+/i'\n"}, "left out"},
		"a form Go has not":   {`"trigger_text": ["/(?=a)b/"]`, ``, ``, []string{"trigger_text is left out: webb tells of every change, since it cannot look for “/(?=a)b/”"}, "notify_when:\n"},
		"what is extracted": {`"trigger_text": ["a"], "extract_text": ["/v(\\d+)/", "beta"], "ignore_text": ["b"]`, ``, ``,
			[]string{"include_lines:\n      - /v(\\d+)/i\n      - beta\n", "# extract_text: webb compares these lines whole, and so tells more", "ignore_text is left out: beside extract_text", "trigger_text is left out: webb tells of every change, since it compares whole lines"}, "notify_when:\n"},
		"what is extracted over lines": {`"extract_text": ["/a.*b/s", "c"]`, ``, ``, []string{"extract_text is left out: webb cannot look for “/a.*b/s”, so it compares all lines"}, "include_lines"},
		"parts of chosen lines":        {`"extract_text": ["/b/"], "extract_lines_containing": ["a"]`, ``, ``, []string{"include_lines:\n      - a\n", "extract_text is left out: webb compares the lines whole that extract_lines_containing takes"}, "/b/"},
		"only what is added":           {`"filter_text_removed": false`, ``, ``, []string{"notify_when:\n    - page adds\n"}, "left out"},
		"only new lines":               {`"filter_text_removed": false, "filter_text_replaced": false, "trigger_text": ["Engineer", "/v\\d/"]`, ``, ``, []string{"notify_when:\n    - page adds 'Engineer'\n    - page adds '/v\\d/i'\n", "filter_text_replaced is left out: for webb a line that was replaced is one that went and one that came"}, "page has"},
		"only what is removed":         {`"filter_text_added": "false", "text_should_not_be_present": ["b"], "include_filters": ["//p[3]/following::p"]`, ``, ``, []string{"notify_when:\n    - page removes\n", "text_should_not_be_present is left out: webb tells of what is removed, whatever else is there"}, "lacks"},
		"only what is replaced":        {`"filter_text_added": false, "filter_text_removed": false, "trigger_text": ["a"]`, ``, ``, []string{"filter_text_added and filter_text_removed is left out: webb tells of every change", "page has 'a'"}, "page adds"},
		"added lines nobody can find":  {`"filter_text_removed": false, "trigger_text": ["a", "/(?=a)b/"]`, ``, ``, []string{"- page adds\n", "trigger_text is left out: webb tells of all that is added, since it cannot look for “/(?=a)b/”"}, "adds 'a'"},
		"lines where there are none":   {`"processor": "image_ssim_diff", "extract_text": ["a"], "filter_text_added": false`, ``, ``, []string{"extract_text is left out: no lines are compared here", "filter_text_added is left out: no lines are compared here"}, "notify_when"},
		"too many conditions":          {`"trigger_text": [` + strings.Repeat(`"a", `, 0) + `"1","2","3","4","5","6","7","8","9","10","11","12","13","14","15","16","17","18","19","20","21"]`, ``, ``, []string{"trigger_text is left out: webb tells of every change, since the conditions are more or longer than it takes"}, "notify_when:\n"},
		"conditions": {`"conditions": [{"field": "page_filtered_text", "operator": "in", "value": "In stock (new)"}, {"field": "extracted_number", "operator": "<=", "value": "500"}, {"field": null, "operator": null, "value": ""}], "conditions_match_logic": "ALL", "include_filters": [".price"]`, ``, ``,
			[]string{"formats:\n      - markdown\n      include:\n      - .price\n      fields:\n        number:\n          selector: .price\n", `- page has '/In stock \(new\)/' and number below 500.01`}, "left out"},
		"any of the conditions":         {`"conditions": [{"field": "page_filtered_text", "operator": "contains_regex", "value": "a+"}, {"field": "extracted_number", "operator": "==", "value": "9.5"}], "conditions_match_logic": "ANY", "include_filters": [".price"], "trigger_text": ["b"]`, ``, ``, []string{"- page has 'b' and page has '/a+/i'\n    - page has 'b' and number above 9.49 and number below 9.51\n"}, "left out"},
		"a text that looks like a form": {`"trigger_text": ["C:\\data", "a/b"], "text_should_not_be_present": ["(new)"]`, ``, ``, []string{`- page has '/C:\\data/i' and page lacks '(new)'`, "- page has 'a/b' and page lacks '(new)'"}, "left out"},
		"what is not to match":          {`"include_filters": [".a"], "trigger_text": ["x"], "conditions": [{"field": "page_filtered_text", "operator": "!contains_regex", "value": "a+"}]`, ``, ``, []string{"- page has 'x' and page lacks '/a+/i'\n"}, "left out"},
		"a number nowhere":              {`"conditions": [{"field": "extracted_number", "operator": ">", "value": "5"}]`, ``, ``, []string{"conditions is left out: webb tells of every change, since it has no counterpart of the condition “extracted_number > 5”"}, "notify_when:\n"},
		"a condition webb has not":      {`"include_filters": [".a"], "conditions": [{"field": "extracted_number", "operator": ">", "value": "5"}, {"field": "word_count", "operator": ">", "value": "5"}]`, ``, ``, []string{"no counterpart of the condition “word_count > 5”"}, "fields"},
		"a plain request":               {`"fetch_backend": "html_requests"`, `"fetch_backend": "html_webdriver"`, ``, []string{"browser: never"}, ""},
		"as the settings have it":       {`"fetch_backend": "system"`, `"fetch_backend": "html_webdriver", "webdriver_delay": 3`, ``, []string{"browser: always\n      wait: 3s\n"}, ""},
		"a browser of its own":          {`"fetch_backend": "extra_browser_mine"`, ``, ``, []string{"browser: always", "fetch_backend is left out: “extra_browser_mine” was a browser of its own"}, ""},
		"a long wait":                   {`"fetch_backend": "html_webdriver", "webdriver_delay": 90`, ``, `"timeout": 120`, []string{"wait: 50s\n      timeout: 2m\n", "some of webdriver_delay is left out"}, ""},
		"a script":                      {`"fetch_backend": "html_webdriver", "webdriver_js_execute_code": "hush()"`, ``, ``, []string{"# NOT WATCHED. webdriver_js_execute_code: webb runs no scripts", "\n  #plans:\n"}, "hush"},
		"steps without a browser":       {`"browser_steps": [{"operation": "Click element", "selector": "a"}]`, ``, ``, []string{"what is done to the page in a browser is left out"}, "actions"},
		"a proxy":                       {`"proxy": "usa-1"`, ``, `"proxy": "all"`, []string{"\n      proxy: usa_1\n"}, "left out"},
		"a proxy of the settings":       {`"proxy": "ui-2Berlin (home)"`, ``, ``, []string{"\n      proxy: berlin_home\n"}, "left out"},
		"a proxy as an address":         {`"proxy": "http://a:hush@proxy.example.com"`, ``, ``, []string{"\n      proxy: other\n"}, "hush"},
		"no proxy":                      {`"proxy": "no-proxy"`, ``, ``, nil, "proxy"},
		"no proxy, but the others":      {`"proxy": "no-proxy"`, ``, `"proxy": "all"`, []string{"\n      proxy: direct\n"}, "left out"},
		"a form that is sent":           {`"method": "post", "body": "q=hush", "headers": {"Content-Type": "text/plain"}`, ``, ``, []string{"\n      body: …\n      headers:\n        Content-Type: text/plain\n", "# body: fill in what"}, "hush"},
		"a POST of nothing":             {`"method": "POST"`, ``, ``, []string{"\n      method: POST\n"}, "fill in"},
		"a form in a browser":           {`"method": "POST", "body": "hush", "fetch_backend": "html_webdriver"`, ``, ``, []string{"# NOT WATCHED. webb would refuse it: body: a POST is sent without the browser"}, "hush"},
		"a form made by a template":     {`"method": "POST", "body": "{% now 'utc' %} hush"`, ``, ``, []string{"# NOT WATCHED. body: a template makes it anew"}, "hush"},
		"a body with GET":               {`"method": "GET", "body": "hush"`, ``, ``, []string{"# NOT WATCHED. body: changedetection.io sends one with GET"}, "hush"},
		"another method":                {`"method": "DELETE", "body": "hush"`, ``, ``, []string{"# NOT WATCHED. method: changedetection.io sends DELETE here"}, "hush"},
		"a header webb sets":            {`"headers": {"accept-encoding": "br", "USER-AGENT": "Example/1", "x-key": "hush"}`, ``, ``, []string{"the header accept-encoding is left out", "headers:\n        USER-AGENT: Example/1\n        x-key: …\n", "fill in x-key"}, "hush"},
		"screenshots":                   {`"processor": "image_ssim_diff", "notification_screenshot": true, "processor_config_image_ssim_diff": {"min_change_percentage": 3}`, ``, ``, []string{"formats:\n      - screenshot\n      full_page: true\n    schedule", "# processor: webb tells of each place that looks different"}, "left out"},
		"a picture in the messages":     {`"notification_screenshot": true, "content-type": "text/html"`, ``, ``, []string{"\n    notify_screenshot: true\n", "# notification_screenshot: webb's picture is cut to what changed. Its server needs Chrome or Chromium for it, so take notify_screenshot out where there is none"}, "left out"},
		"a picture of what is posted":   {`"notification_screenshot": true, "method": "POST"`, ``, ``, []string{"notification_screenshot is left out: webb takes a picture of a page in the browser, which sends no POST"}, "notify_screenshot"},
		"a picture of JSON":             {`"notification_screenshot": true, "content-type": "application/json"`, ``, ``, []string{"notification_screenshot is left out: webb takes a picture of a web page, and this is none"}, "notify_screenshot"},
		"a screenshot of a part":        {`"processor": "image_ssim_diff", "include_filters": ["//div[@id='chart']", ".other"], "trigger_text": ["a"], "llm_intent": "a higher price"`, ``, ``, []string{"formats:\n      - screenshot\n      include:\n      - div#chart\n    schedule", "trigger_text is left out: changedetection.io does not use it", "llm_intent is left out: webb's language model is not shown"}, "notify_"},
		"a screenshot of something":     {`"processor": "image_ssim_diff", "include_filters": ["/html/body/p[3]/following::p"]`, ``, ``, []string{"full_page: true\n", "include_filters is left out: webb has no counterpart"}, "include:"},
		"a plugin's processor":          {`"processor": "theirs", "processor_config_theirs": {"a": 1}`, ``, ``, []string{"NOT WATCHED. processor: webb has nothing like “theirs”", "“processor_config_theirs” is left out: webb does not know what it means"}, ""},
		"paused":                        {`"paused": true`, ``, ``, []string{"  # Plans\n  # NOT WATCHED. paused: it is not checked in changedetection.io either\n  #plans:\n  #  urls:\n"}, ""},
		"all are paused":                {`"paused": true`, `"all_paused": true`, ``, []string{"\n  plans:\n"}, "NOT WATCHED"},
		"muted":                         {`"notification_muted": true, "notification_urls": ["json://example.com/hush"]`, ``, ``, []string{"notification_muted: it tells nobody"}, "notify:"},
		"all are muted":                 {`"notification_urls": ["json://example.com/hush"]`, `"all_muted": true`, ``, nil, "notify"},
		"what the watch has itself":     {`"notification_urls": ["jsons://example.com/hush"]`, `"notification_urls": ["slack://hush"]`, ``, []string{"notify:\n    - webhook\n"}, "slack"},
		"other options": {`"check_unique_lines": true, "link_to_open": "https://example.com/hush", "history_snapshot_max_length": 5, "ignore_status_codes": true, "trim_text_whitespace": true`, ``, ``,
			[]string{"check_unique_lines is left out", "link_to_open is left out", "history_snapshot_max_length is left out", "ignore_status_codes is left out"}, "hush"},
		"what matters, in words": {`"llm_intent": "Tell me when the price falls\n\nbelow $300.\u001b[2J"`, ``, ``, []string{"schedule: every 3h\n    notify_about: Tell me when the price falls below $300.[2J\n", "# llm_intent: webb tells of a change when your language model finds that it matters. "}, "left out"},
		"words and a condition":  {`"llm_intent": "a lower price", "trigger_text": ["In stock"]`, ``, ``, []string{"notify_when:\n    - page has 'In stock'\n    notify_about: a lower price\n", "finds that it matters, and also when notify_when is met, where changedetection.io asks for both. "}, "left out"},
		"too many words":         {`"llm_intent": "` + strings.Repeat("a", 1001) + `"`, ``, ``, []string{"NOT WATCHED. webb would refuse it: notify_about: ", "#  notify_about: aaa"}, ""},
		"a summary":              {`"llm_change_summary": "Three points, in German"`, ``, ``, []string{"schedule: every 3h\n    notify_summary: true\n", "the wording of llm_change_summary is left out: "}, "German"},
		"an interval too short":  {`"time_between_check": {"seconds": 5}, "time_between_check_use_default": false`, ``, ``, []string{"every 1m\n", "time_between_check: it was 5s, and webb checks at most every minute"}, ""},
		"an interval too long":   {`"time_between_check": {"weeks": 8}, "time_between_check_use_default": false`, ``, ``, []string{"every 720h\n"}, ""},
		"an interval with hours": {`"time_between_check": {"days": 2}, "time_between_check_use_default": false, "time_schedule_limit": {"enabled": true, "sunday": {"enabled": true, "start_time": "00:00", "duration": {"hours": "24", "minutes": "00"}}}`, ``, ``, []string{"every 24h on sundays\n", "it was 48h; with hours or days it is at most a day", "it names no time zone"}, "timezone:"},
		"the hours of all":       {``, `"scheduler_timezone_default": "Asia/Tokyo"`, `"time_between_check": {"minutes": 15}, "time_schedule_limit": {"enabled": true, "monday": {"enabled": true, "start_time": "22:00", "duration": {"hours": "8", "minutes": "30"}}}`, []string{"every 15m from 22:00 to 6:30 on mondays\n    timezone: Asia/Tokyo\n"}, "left out"},
		"no day at all":          {`"time_between_check_use_default": false, "time_schedule_limit": {"enabled": true, "monday": {"enabled": false}}`, ``, ``, []string{"NOT WATCHED. time_schedule_limit: no day is chosen"}, ""},
		"a zone nobody knows":    {``, `"scheduler_timezone_default": "Mars/Base"`, ``, []string{"the time zone is left out: webb knows no “Mars/Base”"}, "timezone:"},
		"hours that differ": {`"time_between_check_use_default": false, "time_between_check": {"hours": 1}, "time_schedule_limit": {"enabled": true, "timezone": "Europe/Berlin", "saturday": {"enabled": true, "start_time": "10:00", "duration": {"hours": "4", "minutes": "0"}}, "sunday": {"enabled": true, "start_time": "12:30", "duration": {"hours": "5", "minutes": "0"}}}`, ``, ``,
			[]string{"every 1h from 10:00 to 17:30 on saturdays and sundays\n    timezone: Europe/Berlin\n", "time_schedule_limit: the hours differ between the days"}, ""},
		"days that begin late":      {`"time_between_check_use_default": false, "time_schedule_limit": {"enabled": true, ` + days("08:00", 24, week[:5]...) + `}`, ``, ``, []string{"every 3h from 8:00 to 7:59 on weekdays\n"}, ""},
		"every day, whole":          {`"time_between_check_use_default": false, "time_schedule_limit": {"enabled": true, ` + days("08:00", 24, week...) + `}`, ``, ``, []string{"every 3h\n"}, ""},
		"hours of every day":        {`"time_between_check_use_default": false, "time_schedule_limit": {"enabled": true, ` + days("nine", 5, week...) + `}`, ``, ``, []string{"every 3h from 0:00 to 5:00\n"}, " on "},
		"three days":                {`"time_between_check_use_default": false, "time_schedule_limit": {"enabled": true, ` + days("00:00", 24, "monday", "friday", "wednesday") + `, "sunday": {"enabled": true}}`, ``, ``, []string{"every 3h on mondays, wednesdays and fridays\n"}, ""},
		"numbers":                   {`"include_filters": ["jq:.price"], "conditions": [{"field": "extracted_number", "operator": ">", "value": "5"}, {"field": "extracted_number", "operator": "<", "value": "9"}, {"field": "extracted_number", "operator": ">=", "value": "7.125"}, {"field": "page_filtered_text", "operator": "!in", "value": "a"}]`, ``, ``, []string{"- price above 5 and price below 9 and price above 7.124 and price lacks '/a/'\n"}, "left out"},
		"no number to compare with": {`"include_filters": [".a"], "conditions": [{"field": "extracted_number", "operator": ">", "value": "a lot"}]`, ``, ``, []string{"conditions is left out"}, "fields"},
		"more than webb takes":      {`"subtractive_selectors": [` + strings.Join(ids(101), ", ") + `]`, ``, ``, []string{"NOT WATCHED. webb would refuse it: include and exclude: at most 100 selectors\n"}, ""},
		"UTC":                       {``, `"scheduler_timezone_default": "UTC"`, ``, nil, "timezone"},
		"numbers written as text":   {`"time_between_check": {"minutes": "45"}, "time_between_check_use_default": "false"`, ``, ``, []string{"every 45m\n"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			options := c.options
			if options == "" {
				options = `"paused": false`
			}
			out := of(t, options, c.application, c.requests)
			for _, want := range c.want {
				if !strings.Contains(out, want) {
					t.Errorf("%s\nwant\n%s", out, want)
				}
			}
			if c.not != "" && strings.Contains(out, c.not) {
				t.Errorf("%s\nwant no %q", out, c.not)
			}
		})
	}
}

// inGroups is what becomes of a watch that is in the first of these groups, and of the
// second by its address.
func inGroups(t *testing.T, watch, one, two string) string {
	t.Helper()
	_, out := made(t, zipOf(t, map[string]string{
		newForm:               `{"settings": {"application": {"notification_urls": ["discord://hush"], "fetch_backend": "html_requests"}, "requests": {"time_between_check": {"hours": 3}}}}`,
		first + "/watch.json": `{"url": "https://Example.com/shop/a", "title": "Plans", "tags": ["` + shops + `", "` + third + `"], ` + watch + `}`,
		shops + "/tag.json":   `{"title": "Shops", ` + one + `}`,
		news + "/tag.json":    `{"title": "News", "url_match_pattern": "example.org, https://example.*/SHOP/?", ` + two + `}`,
	}))
	_, out, _ = strings.Cut(out, "monitors:\n")
	return out
}

func TestGroups(t *testing.T) {
	for name, c := range map[string]struct {
		watch, one, two string
		want, not       string
	}{
		"filters add up": {`"include_filters": [".a"]`, `"include_filters": [".b", ".a"]`, `"include_filters": [".c"], "extract_text": ["/d/"]`,
			"  # Plans · groups: Shops, News\n  # extract_text: webb compares these lines whole, and so tells more. A field takes only the part, once its element is named, as in page.fields: {version: 'h1 /v([0-9.]+)/'}\n  plans:\n    urls:\n    - https://Example.com/shop/a\n    page:\n      include:\n      - .a\n      - .b\n      - .c\n      include_lines:\n      - /d/i\n", ""},
		"an interval that stands in":       {`"time_between_check_use_default": true`, `"time_between_check": {"minutes": 5}, "time_between_check_group_mode": "fallback"`, `"paused": true`, "every 5m\n", "NOT WATCHED"},
		"an interval that is not needed":   {`"time_between_check": {"minutes": 7}, "time_between_check_use_default": false`, `"time_between_check": {"minutes": 5}, "time_between_check_group_mode": "fallback"`, `"a": 0`, "every 7m\n", ""},
		"an interval that replaces":        {`"time_between_check": {"minutes": 7}, "time_between_check_use_default": false`, `"time_between_check": {"minutes": 5}, "time_between_check_group_mode": "off"`, `"time_between_check": {"minutes": 6}, "time_between_check_group_mode": "replace"`, "every 6m\n", ""},
		"a browser":                        {`"fetch_backend": "system"`, `"fetch_backend": "html_webdriver"`, `"fetch_backend": "html_webdriver", "fetch_backend_group_mode": "fallback"`, "browser: always\n", ""},
		"a proxy":                          {`"proxy": null`, `"proxy": "ui-a", "proxy_group_mode": "replace"`, `"a": 0`, "proxy: ui_a\n", ""},
		"a processor":                      {`"processor": "text_json_diff"`, `"processor": "restock_diff", "processor_group_mode": "fallback", "overrides_watch": true, "processor_config_restock_diff": {"in_stock_processing": "off", "follow_price_changes": true, "price_change_min": 20, "price_change_max": "50.5"}`, `"a": 0`, "    notify_when:\n    - price falls and price below 20\n    - price falls and price above 50.5\n    - price rises and price below 20\n    - price rises and price above 50.5\n", "stock:"},
		"what matters to a group":          {`"llm_intent": ""`, `"llm_intent": "a lower price"`, `"llm_intent": "a new product", "llm_change_summary": "short"`, "    notify_about: a lower price\n    notify_summary: true\n", "new product"},
		"what matters to a watch":          {`"llm_intent": "a lower price"`, `"llm_intent": "a new product"`, `"a": 0`, "    notify_about: a lower price\n", "new product"},
		"messages of the main settings":    {`"a": 0`, `"notification_urls": ["slack://hush"], "notification_group_mode": "off", "notification_body": "hush"`, `"a": 0`, "notify:\n    - discord\n", "left out"},
		"messages of a group":              {`"a": 0`, `"notification_urls": ["slack://hush"], "notification_body": "hush"`, `"notification_urls": ["ntfy://hush"]`, "notify:\n    - slack\n", "ntfy"},
		"messages of a group beside":       {`"notification_urls": ["tgram://hush"]`, `"notification_urls": ["slack://hush"], "notification_group_mode": "add"`, `"notification_urls": ["ntfy://hush"], "notification_group_mode": "add"`, "notify:\n    - slack\n    - ntfy\n    - telegram\n", "discord"},
		"messages of a group and not ours": {`"notification_urls": ["tgram://hush"]`, `"notification_urls": ["slack://hush", "slack://hush-2"], "notification_group_mode": "replace"`, `"a": 0`, "notify:\n    - slack\n    - slack_2\n", "telegram"},
		"the same address twice":           {`"notification_urls": ["discord://hush"]`, `"notification_urls": ["discord://hush", "https://discord.com/api/webhooks/1/hush"], "notification_group_mode": "add"`, `"a": 0`, "notify:\n    - discord\n    - discord_2\n", "discord_3"},
		"messages of a group that is mute": {`"a": 0`, `"notification_urls": ["slack://hush"], "notification_group_mode": "replace", "notification_muted": true`, `"a": 0`, "notify:\n    - discord\n", "slack"},
	} {
		t.Run(name, func(t *testing.T) {
			out := inGroups(t, c.watch, c.one, c.two)
			if !strings.Contains(out, c.want) || c.not != "" && strings.Contains(out, c.not) {
				t.Errorf("%s\nwant\n%s\nand no %q", out, c.want, c.not)
			}
		})
	}
}

func TestPricesAndStock(t *testing.T) {
	const found = "page:\n      product: true\n    schedule: every 3h\n    notify_when:\n    - availability has '/in stock|pre-sale/'\n"
	const price = "page:\n      product: true\n    schedule: every 3h\n    notify_when:\n    - price falls\n    - price rises\n"
	for restock, want := range map[string]string{
		`{"in_stock_processing": "in_stock_only", "follow_price_changes": false}`: found,
		`{"in_stock_processing": "off", "follow_price_changes": true}`:            price,
		`{"in_stock_processing": "off", "follow_price_changes": false}`:           price,
		`{"in_stock_processing": "all_changes", "follow_price_changes": true, "price_change_threshold_percent": 2.5}`: found +
			"    - availability lacks 'in stock' and availability lacks 'pre-sale'\n    - price falls by 2.5%\n    - price rises by 2.5%\n",
	} {
		_, out := made(t, zipOf(t, map[string]string{
			newForm:                      `{"settings": {}}`,
			first + "/watch.json":        `{"url": "https://example.com/", "processor": "restock_diff"}`,
			first + "/restock_diff.json": `{"restock_diff": ` + restock + `}`,
		}))
		if !strings.HasSuffix(out, want) {
			t.Errorf("%s: %s\nwant\n%s", restock, out, want)
		}
	}
	out := of(t, `"processor": "restock_diff", "include_filters": ["//span[count(b)=1]", "json:$.offers[1].price"]`, ``, ``)
	if !strings.Contains(out, "path: offers.1.price\n") || !strings.Contains(out, "include_filters is left out: webb has no counterpart of “//span[count(b)=1]”") {
		t.Errorf("%s", out)
	}
	out = of(t, `"processor": "restock_diff", "include_filters": ["//span[@id='p']", ".other"], "trigger_text": ["a"]`, ``, ``)
	if !strings.Contains(out, "price:\n          selector: span#p\n") || !strings.Contains(out, "trigger_text is left out") || strings.Contains(out, ".other") {
		t.Errorf("%s", out)
	}
	_, out = made(t, zipOf(t, map[string]string{
		newForm:                      `{"settings": {}}`,
		first + "/watch.json":        `{"url": "https://example.com/", "processor": "restock_diff", "include_filters": [".price"]}`,
		first + "/restock_diff.json": `{"restock_diff": {"in_stock_processing": "in_stock_only", "follow_price_changes": true}}`,
	}))
	if !strings.Contains(out, "product: true\n      fields:\n        price:\n          selector: .price\n") {
		t.Errorf("a price of the user's own beside the stock: %s", out)
	}
	_, out = made(t, zipOf(t, map[string]string{
		newForm:                      `{"settings": {}}`,
		first + "/watch.json":        `{"url": "https://example.com/", "processor": "restock_diff", "include_filters": [".price"]}`,
		first + "/restock_diff.json": `{"restock_diff": {"in_stock_processing": "off", "follow_price_changes": true, "price_change_max": 99.5}}`,
	}))
	if !strings.HasSuffix(out, "page:\n      fields:\n        price:\n          selector: .price\n    schedule: every 3h\n    notify_when:\n    - price falls and price above 99.5\n    - price rises and price above 99.5\n") {
		t.Errorf("a price of the user's own alone: %s", out)
	}
	out = of(t, `"track_ldjson_price_data": "accepted", "trigger_text": ["InStock"]`, ``, ``)
	if !strings.Contains(out, "product: true\n") || strings.Contains(out, "notify_when:") || !strings.Contains(out, "trigger_text is left out: webb tells of every change, since it has words of its own") {
		t.Errorf("a text in what a page says of its offers: %s", out)
	}
}

func TestSteps(t *testing.T) {
	out := of(t, `"fetch_backend": "html_webdriver", "browser_steps": [
		{"operation": "Click element", "selector": "//button[@id='more'] >> nth=0"}, {"operation": "Check checkbox", "selector": "#a"}, {"operation": "Uncheck checkbox", "selector": "xpath=//*[@id='b']"},
		{"operation": "Select by label", "selector": "css=select", "optional_value": "Germany"}, {"operation": "Scroll down"}, {"operation": "Wait for seconds", "optional_value": "2.5"},
		{"operation": "Wait for text in element", "selector": ".list", "optional_value": "Lamp"}, {"operation": "Remove elements", "selector": ".ad"}, {"operation": "Wait for text", "optional_value": "Done"},
		{"operation": "Click element containing text if exists", "optional_value": "Accept"}, {"operation": "Enter text in field", "selector": "#q", "optional_value": ""}]`, ``, ``)
	want := `      exclude:
      - .ad
      browser: always
      actions:
      - click: button#more
      - click: '#a:not(:checked)'
        optional: true
      - click: '#b:checked'
        optional: true
      - select: select
        option: Germany
      - scroll: 1
      - wait: 2.5s
      - wait_for: .list
`
	if !strings.Contains(out, want) || strings.Count(out, "left out") != 3 || !strings.Contains(out, "and not for the text “Lamp” in it") {
		t.Errorf("%s\nwant\n%s", out, want)
	}
	for _, step := range []string{`"operation": "Click element", "selector": "text=More"`, `"operation": "Click element", "selector": "a >> nth=2"`, `"operation": "Click element", "selector": "//a[contains(., 'More')]"`,
		`"operation": "Check checkbox", "selector": "#a, #b"`, `"operation": "Click element containing text", "optional_value": "More"`, `"operation": "Click X,Y", "optional_value": "1,2"`,
		`"operation": "Execute JS", "optional_value": "hush()"`, `"operation": "Goto URL", "optional_value": "https://example.com/hush"`, `"operation": "Dance"`} {
		if out := of(t, `"fetch_backend": "html_webdriver", "browser_steps": [{`+step+`}]`, ``, ``); !strings.Contains(out, "NOT WATCHED. browser_steps, “") || strings.Contains(out, "hush") {
			t.Errorf("%s: %s", step, out)
		}
	}
}

func TestAddresses(t *testing.T) {
	for address, want := range map[string]string{
		"https://example.com/a?b=c#d":                      "  plans:\n    urls:\n    - https://example.com/a?b=c#d\n",
		"http://192.168.1.5:8080/a":                        "url: the server reads this host only when it is started with --allow-host 192.168.1.5\n  plans:\n",
		"https://a:hush@example.com/b":                     "header Authorization takes them",
		"https://example.com?mail=a@example.org":           "    - https://example.com?mail=a@example.org\n",
		"https://a:hu/sh@example.com/b":                    "webb reads http and https addresses, and this is none",
		"https://example.com/?a=1;%74oken=hush":            "  #  - https://example.com/?a=1;%74oken=…\n",
		"https://example.com/?rss_key=hush&x-api-key=hush": "  #  - https://example.com/?rss_key=…&x-api-key=…\n",
		"https://example.com/?page=2&monkey=3&keys=a":      "  plans:\n    urls:\n    - https://example.com/?page=2&monkey=3&keys=a\n",
		"ftp://a:hush@example.com/":                        "NOT WATCHED. url: webb reads http and https addresses, and this is none: the watch " + first,
		"source:https://example.com/":                      "NOT WATCHED. url: with source: before it",
		"https://example.com/{{ now }}?key=hush":           "NOT WATCHED. url: a template makes it anew",
		"javascript:hush":                                  "NOT WATCHED. url: ",
		"":                                                 "NOT WATCHED. url: ",
	} {
		_, out := made(t, zipOf(t, map[string]string{newForm: `{"settings": {}}`, first + "/watch.json": `{"title": "Plans", "url": "` + address + `"}`}))
		if !strings.Contains(out, want) || strings.Contains(out, "hu") && !strings.Contains(address, "?page") {
			t.Errorf("%s: %s\nwant\n%s", address, out, want)
		}
	}
}

func TestNames(t *testing.T) {
	watches := map[string]string{newForm: `{"settings": {}}`}
	for i, one := range []string{
		`"title": "Prices, Plans & More!"`, `"title": "PRICES plans more"`, `"title": "価格 A"`, `"title": "Preise für Büros"`, `"url": "https://www.example.com/a/b/?c=hush"`,
		`"url": "source:https://example.com"`, `"title": "` + strings.Repeat("long ", 50) + `"`, `"url": "::"`,
	} {
		if !strings.Contains(one, `"url"`) {
			one += `, "url": "https://example.com/a/b"`
		}
		watches[strings.Replace(first, "11111111", "1111111"+string(rune('0'+i)), 1)+"/watch.json"] = "{" + one + "}"
	}
	f, _ := made(t, zipOf(t, watches))
	var got []string
	for _, m := range f.Monitors {
		got = append(got, m.Name)
	}
	want := []string{"prices-plans-more", "prices-plans-more-2", "example.com-a-b", "preise-f-r-b-ros", "example.com-a-b-2", "example.com", "long-long-long-long-long-long-long-long-long-long-long-long", "watch-11111117"}
	if !slices.Equal(got, want) {
		t.Errorf("%q\nwant\n%q", got, want)
	}
}

func TestWhatIsNoBackup(t *testing.T) {
	many := map[string]string{newForm: `{"settings": {}}`}
	for i := range 4*(maxWatches+maxGroups) + 1 {
		many[fmt.Sprintf("%08d-1111-4111-8111-111111111111/watch.json", i)] = "{}"
	}
	flat := map[string]jsontext.Value{}
	for i := range maxWatches + 1 {
		flat[fmt.Sprint(i)] = jsontext.Value(`{"url": "https://example.com/"}`)
	}
	list, err := json.Marshal(flat)
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct{ name, want string }{
		"nothing there":      {filepath.Join(t.TempDir(), "missing.zip"), "missing.zip: no such file or directory"},
		"a page":             {written(t, "a.html", "<html>"), "is no backup of changedetection.io, which is a zip, nor the url-watches.json of an earlier version"},
		"an empty file":      {written(t, "a.zip", ""), "is no backup"},
		"another zip":        {zipOf(t, map[string]string{"a/changedetection.json": "{}", "../url-watches.json": "{}"}), "holds neither a changedetection.json nor a url-watches.json"},
		"a broken zip":       {written(t, "a.zip", "PK\x03\x04 and so on"), "is a zip that cannot be read: zip: not a valid zip file"},
		"another JSON":       {written(t, "a.json", `{"a": 1}`), "it holds no settings"},
		"broken JSON":        {written(t, "a.json", `{"settings": hush`), "url-watches.json: it is not valid JSON"},
		"the settings alone": {written(t, "changedetection.json", `{"settings": {}}`), "holds the settings and no watches, which are in folders beside it"},
		"no watches":         {zipOf(t, map[string]string{newForm: `{"settings": {}}`, "url-list.txt": ""}), "holds the settings and no watches"},
		"an empty directory": {t.TempDir(), "holds neither"},
		"too many files":     {zipOf(t, many), "it holds more watches than webb reads"},
		"too many watches":   {written(t, "a.json", `{"settings": {}, "watching": `+string(list)+`}`), "holds more than the 10000 watches"},
		"a zip that expands": {zipOf(t, map[string]string{newForm: `{"settings": {"a": "` + strings.Repeat("a", maxWhole) + `"}}`}), "changedetection.json: it is larger than 64 MB"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Open(c.name)
			if err == nil || !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "hush") {
				t.Errorf("%v, want %s", err, c.want)
			}
		})
	}
}

// A backup that means harm has as much in it as fits, and none of it is worked through
// again and again.
func TestABackupWithMuchInIt(t *testing.T) {
	list := func(n int, form string) string {
		var out []string
		for i := range n {
			out = append(out, fmt.Sprintf(form, i))
		}
		return "[" + strings.Join(out, ",") + "]"
	}
	files := map[string]string{
		newForm: `{"settings": {}}`,
		first + "/watch.json": `{"url": "https://example.com/", "fetch_backend": "html_webdriver", "ignore_text": ` + list(40_000, `"a%d"`) + `, "include_filters": ` + list(40_000, `"//a[@id='%d']/@href"`) +
			`, "browser_steps": ` + list(4_000, `{"operation": "Click element", "selector": "#a%d"}`) + `}`,
		second + "/watch.json": `{"url": "https://example.com/", "trigger_text": ` + list(40_000, `"a%d"`) + `, "text_should_not_be_present": ` + list(40_000, `"b%d"`) + `}`,
	}
	for i := range maxWatches - 2 {
		files[fmt.Sprintf("%08d-1111-4111-8111-111111111112/watch.json", i)] = fmt.Sprintf(`{"url": "https://example.com/", "title": "Plans", "notification_urls": ["discord://%d"]}`, i)
	}
	name := zipOf(t, files)
	f, _ := made(t, name)
	if len(f.Monitors) != maxWatches || len(f.Out) != 1 || f.Less != 1 || !slices.Contains(f.Names, "WEBB_NOTIFY_DISCORD_9998") {
		t.Errorf("%d monitors, %v are not watched, %d with something left out, %d names", len(f.Monitors), f.Out, f.Less, len(f.Names))
	}
	b, err := Open(name)
	if err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if _, err := b.Monitors(ctx); !errors.Is(err, context.Canceled) {
		t.Errorf("%v once nobody waits for it", err)
	}
}

func TestAWatchThatCannotBeRead(t *testing.T) {
	files := map[string]string{
		newForm:                `{"settings": {"application": {"tags": [1], "global_ignore_text": 5}, "requests": {"time_between_check": "often"}}}`,
		first + "/watch.json":  `{"url": "https://example.com/", "include_filters": {"a": 1}, "tags": "x", "browser_steps": [1], "conditions": "hush", "headers": [], "time_schedule_limit": 7}`,
		second + "/watch.json": `{"url": "https://example.com/hush`,
		third + "/watch.json":  `{"url": "` + strings.Repeat("a", maxFile) + `"}`,
		shops + "/tag.json":    `[]`,
		// What is no name of a backup is not opened.
		"../" + first + "/watch.json": `{"url": "https://example.com/outside"}`,
	}
	f, out := made(t, zipOf(t, files))
	b, err := Open(zipOf(t, files))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"the group " + shops + ": it holds something else than was expected", "the watch " + second + ": it is not valid JSON", "the watch " + third + ": it is larger than 10 MB"}
	for _, one := range want {
		if !strings.Contains(out, "# COULD NOT BE READ and is missing here: "+one+".\n") {
			t.Errorf("%s\nwant %s", out, one)
		}
	}
	if !slices.Equal(b.Unread, want) || len(f.Monitors) != 1 || strings.Contains(out, "hush") || strings.Contains(out, "outside") {
		t.Errorf("%v, %s", b.Unread, out)
	}
}

// Whatever a backup holds, what is written is a file that webb reads, and each monitor in
// it is one that webb takes.
func TestWhateverABackupHolds(t *testing.T) {
	names := slices.Concat(others, ofApplication, ofRequests, week, strings.Fields("enabled start_time duration hours minutes days operation selector optional_value field operator value"))
	for _, one := range leftovers {
		names = append(names, one.name)
	}
	texts := []string{"", " ", "a", "\x1b[2J\u202e", "https://example.com/?key=1", "source:a", "//a[@b='c']/d[2]", "//a[contains(., 'b')]", ".a, b", "a:contains('", "json:$.a[0].b", "jq:.a[]", "/a+/", "/(/s", "'\"\\ and '",
		"restock_diff", "html_webdriver", "html_requests", "replace", "fallback", "add", "Click element", "Enter text in field", "Wait for seconds", "Remove elements", "Check checkbox", "page_filtered_text", "extracted_number",
		"in", "!in", "<=", "==", "12.50", "-3", "08:00", "25:99", "Europe/Berlin", "Local", "application/json", "text/html", "slack://a", "x", "in_stock_only", "all_changes", "accepted", strings.Repeat("long ", 300), shops, "monitors:\n  b: {}\n---\n"}
	random := rand.New(rand.NewPCG(1, 2))
	var value func(depth int) any
	object := func(depth, most int) map[string]any {
		out := map[string]any{}
		for range random.IntN(most) {
			out[names[random.IntN(len(names))]] = value(depth)
		}
		return out
	}
	value = func(depth int) any {
		switch n := random.IntN(20); {
		case n < 9:
			return texts[random.IntN(len(texts))]
		case n < 11:
			return []any{nil, true, false, 0, 1, -5, 2.5, 90, 1e300}[random.IntN(9)]
		case depth == 0:
			return true
		case n < 16:
			out := []any{}
			for range random.IntN(4) {
				out = append(out, value(depth-1))
			}
			return out
		}
		return object(depth-1, 12)
	}
	out := 0
	for i := range 400 {
		watch, group := object(3, 40), object(3, 20)
		if watch["tags"] = []string{shops}; i%4 != 0 {
			watch["url"] = "https://example.com/"
		}
		files := map[string]string{}
		for name, one := range map[string]any{newForm: map[string]any{"settings": map[string]any{"application": object(3, 20), "requests": object(3, 10), "headers": object(1, 5)}},
			first + "/watch.json": watch, shops + "/tag.json": group, first + "/restock_diff.json": map[string]any{"restock_diff": object(2, 10)}} {
			text, err := json.Marshal(one, jsontext.AllowInvalidUTF8(true))
			if err != nil {
				t.Fatal(err)
			}
			files[name] = string(text)
		}
		made, text := made(t, zipOf(t, files))
		if out += len(made.Out); strings.ContainsFunc(text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' }) {
			t.Fatalf("%s\nholds control characters: %q", files, text)
		}
		all, wrong := file.Read("monitors.yaml", []byte(text))
		if active := len(made.Monitors) - len(made.Out); len(all) != active || active > 0 && wrong != nil {
			t.Fatalf("%s\n%d monitors, want %d: %v\n%s", files, len(all), active, wrong, text)
		}
		for _, m := range all {
			if err := monitors.Check(m.Name, m.Definition); err != nil {
				t.Fatalf("%s\n%v\n%s", files, err, text)
			}
		}
	}
	if out == 0 || out > 320 {
		t.Errorf("%d of 400 are not watched: the test shows little", out)
	}
}

func TestTheServerNeedsALanguageModel(t *testing.T) {
	backup := func(options string) string {
		return zipOf(t, map[string]string{
			newForm:               `{"settings": {"application": {"notification_urls": ["discord://hush"], "llm": {"api_key": "hush"}}}}`,
			first + "/watch.json": `{"url": "https://example.com/", ` + options + `}`,
		})
	}
	const top = "# notify_about and notify_summary ask a language model"
	f, out := made(t, backup(`"llm_intent": "a lower price"`))
	if !slices.Equal(f.Names, []string{"WEBB_NOTIFY_DISCORD", "WEBB_MODEL_URL", "WEBB_MODEL"}) || !strings.Contains(out, top) || strings.Contains(out, "hush") {
		t.Errorf("%v\n%s", f.Names, out)
	}
	for _, options := range []string{`"title": "a"`, `"llm_intent": "a lower price", "paused": true`} {
		if f, out := made(t, backup(options)); !slices.Equal(f.Names, []string{"WEBB_NOTIFY_DISCORD"}) || strings.Contains(out, top) {
			t.Errorf("%s: %v\n%s", options, f.Names, out)
		}
	}
}
