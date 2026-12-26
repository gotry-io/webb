package monitors

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/condition"
)

func product(price, stock string) map[string]string {
	return map[string]string{"/a": fmt.Sprintf("<b class=price>%s</b> <i class=stock>%s</i>", price, stock)}
}

const watched = `"schedule": "every 1h", "notify": ["` + chat + `"], "page": {"fields": {"price": ".price", "stock": ".stock"}}`

// judged says what became of the conditions of the last change, as in
// "price falls: $20 → $15, met; price rises: $20 → $15".
func (b *bench) judged(name string) string {
	b.t.Helper()
	all, err := b.store.Changes(b.t.Context(), name, 0, 1<<20)
	if err != nil {
		b.t.Fatal(err)
	}
	var findings []condition.Finding
	if err := json.Unmarshal(all[len(all)-1].Conditions, &findings); err != nil {
		b.t.Fatal(err)
	}
	var out []string
	for _, f := range findings {
		out = append(out, f.String())
		if f.Met {
			out[len(out)-1] += ", met"
		}
	}
	return strings.Join(out, "; ")
}

// reads is what a person reads in the last message of each change.
func (b *bench) reads() string {
	var out []string
	for _, c := range b.last.Changes {
		said := slices.Clone(c.Why)
		for _, e := range c.Entries {
			said = append(said, strings.TrimSuffix("+ "+e.Name+" at "+e.URL, " at "))
			said = append(said, e.About...)
		}
		said = slices.DeleteFunc(append(said, c.Others, c.Text), func(s string) bool { return s == "" })
		out = append(out, strings.Join(said, "\n"))
	}
	return strings.Join(out, " | ")
}

func TestConditions(t *testing.T) {
	b := newBench(t, product("$100", "Sold out"))
	b.put("m", `{"urls": ["@/a"], `+watched+`, "notify_when": ["price falls by 5%", "stock has 'In stock'"]}`)
	b.want("the first check", b.comes("m"), "new /a*")
	b.want("how they stand", b.judged("m"), "price falls by 5%: $100; stock has 'In stock': Sold out")
	b.want("nothing happened", b.comes("m"), "")

	// Each change is recorded and none is told, until the price has fallen by so much.
	for _, price := range []string{"$99", "$98", "$97", "$96"} {
		b.show(product(price, "Sold out"))
		b.want(price, b.comes("m"), "(changed /a)")
	}
	b.want("why", b.judged("m"), "price falls by 5%: $100 → $96; stock has 'In stock': Sold out")
	b.want("it stands", b.stands("m"), "/a changed")
	b.want("nobody is told", b.tells(), "")
	b.show(product("$95", "Sold out"))
	b.want("it has fallen", b.comes("m"), "changed /a")
	b.want("it is told", b.tells(), "chat.example: changed /a")
	b.want("in these words", b.reads(), "price falls by 5%: $100 → $95")

	b.show(product("$94", "In stock"))
	b.want("it is back", b.comes("m"), "changed /a")
	b.want("it is told", b.tells(), "chat.example: changed /a")
	b.want("in these words", b.reads(), "stock has 'In stock': Sold out → In stock\nprice: $95 → $94")

	// What cannot be read is told of as ever, and what came before is still known.
	b.show(map[string]string{"/a": "500"})
	b.comes("m")
	b.comes("m")
	b.want("it cannot be read", b.comes("m"), "failed /a http_error")
	b.show(product("$90", "In stock"))
	b.want("it can be read", b.comes("m"), "changed /a, recovered /a")
	b.want("it has fallen since it was told", b.judged("m"), "price falls by 5%: $95 → $90, met; stock has 'In stock': In stock")
	b.tells()

	// Only what both reads say is judged.
	b.show(map[string]string{"/a": product("$50", "In stock")["/a"] + "|" + product("$60", "In stock")["/a"]})
	b.want("the reads disagree", b.comes("m"), "")
	b.show(product("$90", "In stock"))
	b.comes("m")
	b.show(product("$86", "In stock"))
	b.want("the price of one read counts for nothing", b.comes("m"), "(changed /a)")
	b.want("nobody is told", b.tells(), "")
}

func TestAConditionThatCannotBeJudged(t *testing.T) {
	b := newBench(t, product("Contact us", "In stock"))
	b.put("m", `{"urls": ["@/a"], `+watched+`, "notify_when": ["price falls"]}`)
	b.want("from the beginning", b.comes("m"), "new /a*, unclear /a")
	b.want("it is told", b.tells(), "chat.example: unclear /a")
	b.want("in these words", b.reads(), "price falls: there is no number in “Contact us”")
	b.want("once", b.comes("m"), "")

	b.show(product("$100", "In stock"))
	b.want("there is a price", b.comes("m"), "(changed /a)")
	b.show(product("Sold out", ""))
	b.want("there is none", b.comes("m"), "(changed /a), unclear /a")
	b.show(product("$99", "In stock"))
	b.want("the price from before counts", b.comes("m"), "changed /a")

	// A definition that is written anew may ask for what the page does not have.
	b.put("m", `{"urls": ["@/a"], `+strings.Replace(watched, `".price"`, `".stock"`, 1)+`, "notify_when": ["price falls"]}`)
	b.want("another field", b.comes("m"), "unclear /a")
	b.put("m", `{"urls": ["@/a"], `+watched+`, "notify_when": ["price falls"]}`)
	b.want("the field from before", b.comes("m"), "")
	b.put("m", `{"urls": ["@/a"], `+watched+`, "notify_when": ["stock above 5"]}`)
	b.want("another condition", b.comes("m"), "unclear /a")
	b.put("m", `{"urls": ["@/a"], `+watched+`}`)
	b.show(product("$120", "In stock"))
	b.want("without conditions", b.comes("m"), "changed /a")
	if p, err := b.store.WatchedPage(t.Context(), "m", b.site+"/a"); err != nil || p.Judged != nil {
		t.Errorf("what conditions knew stays: %s, %v", p.Judged, err)
	}
}

func TestConditionsOnEntries(t *testing.T) {
	list := func(titles ...string) map[string]string {
		var out string
		for _, title := range titles {
			out += "<a href='/" + strings.ReplaceAll(title, " ", "-") + "'>" + title + "</a>"
		}
		return map[string]string{"/a": out}
	}
	b := newBench(t, list("Go 1.26"))
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "notify": ["`+hook+`", "`+chat+`"], "notify_when": ["title matches '^Go '"], "page": {"entries": {"selector": "a", "key": "url", "fields": {"url": {"attribute": "href"}, "title": {}}}}}`)
	b.want("the first check", b.comes("m"), "new /a*")
	b.show(list("Rust 2", "Zig 1", "Go 1.26"))
	b.want("none of them", b.comes("m"), "(changed /a)")
	b.show(list("Rust 3", "Zig 2", "Go 1.27", "Rust 2", "Zig 1", "Go 1.26"))
	b.want("one of them", b.comes("m"), "changed /a")
	b.tells()
	b.want("in these words", b.reads(), "title matches '^Go '\n+ Go 1.27 at "+b.site+"/Go-1.27\nand 2 new entries that meet no condition")
	all, _ := b.store.Changes(t.Context(), "m", 0, 1<<20)
	if d := string(all[2].Difference); strings.Count(d, `"held_back":true`) != 2 || strings.Index(d, "Go 1.27") > strings.Index(d, "Rust 3") {
		t.Errorf("a program gets %s", d)
	}
}

func TestConditionsOnASite(t *testing.T) {
	b := newBench(t, map[string]string{"/": `<p>Start</p><a href="/a">a</a>`, "/a": "<p>A lamp</p>"})
	b.put("m", `{"url": "@/", "schedule": "every 1h", "notify_when": ["page has 'recall'"]}`)
	b.want("the first check", b.comes("m"), "new /*, new /a*")
	b.show(map[string]string{"/": `<p>Start</p><a href="/a">a</a> <a href="/b">b</a> <a href="/c">c</a>`, "/b": "<p>Recall of a lamp</p>", "/c": "<p>A chair</p>"})
	b.want("new pages", b.comes("m"), "(changed /), (new /c), new /b")
	b.show(map[string]string{"/a": "<p>A lamp</p><p>There is a <b>re</b>call.</p>", "/b": "", "/c": "<p>Two chairs</p>"})
	b.want("an old page", b.comes("m"), "(changed /c), changed /a")
	b.want("a page that is gone", b.comes("m"), "removed /b not_found")
	if m := b.monitor("m"); m.Failing != 0 || m.Pages != 3 {
		t.Errorf("%+v", m)
	}
}

func TestConditionsWhileAPageComesAndGoes(t *testing.T) {
	b := newBench(t, product("$100", "In stock"))
	b.put("m", `{"urls": ["@/a"], `+watched+`, "notify_when": ["stock has 'In stock'"]}`)
	b.comes("m")
	b.put("n", `{"urls": ["@/a"], `+watched+`, "notify_when": ["price falls"]}`)
	b.comes("n")
	for i := range 5 {
		b.show(product("$100", "Sold out"))
		b.want("it is sold out", b.comes("m"), "(changed /a)")
		b.comes("n")
		b.show(product("$100", "In stock"))
		b.want("it is back", b.comes("m"), "changed /a")
		// What no condition is about waits.
		if got := b.comes("n"); (got == "") != (i > 1) {
			t.Errorf("time %d: %q", i, got)
		}
	}
}
