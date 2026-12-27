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
	all, err := b.store.Changes(b.t.Context(), name, nil, 0, 1<<20)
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
			said = append(said, strings.TrimSuffix(e.Mark()+" "+e.Name+" at "+e.URL, " at "))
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
	b.want("the first check", b.comes("m"), "initial /a")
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
	b.want("from the beginning", b.comes("m"), "initial /a, unclear /a")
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
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "notify": ["`+hook+`", "`+chat+`"], "notify_when": ["title has '/^Go /'"], "page": {"entries": {"selector": "a", "key": "url", "fields": {"url": {"attribute": "href"}, "title": {}}}}}`)
	b.want("the first check", b.comes("m"), "initial /a")
	b.show(list("Rust 2", "Zig 1", "Go 1.26"))
	b.want("none of them", b.comes("m"), "(changed /a)")
	b.show(list("Rust 3", "Zig 2", "Go 1.27", "Rust 2", "Zig 1", "Go 1.26"))
	b.want("one of them", b.comes("m"), "changed /a")
	b.tells()
	b.want("in these words", b.reads(), "title has '/^Go /'\n+ Go 1.27 at "+b.site+"/Go-1.27\nand 2 other entries that meet no condition")
	all, _ := b.store.Changes(t.Context(), "m", nil, 0, 1<<20)
	if d := string(all[2].Difference); strings.Count(d, `"held_back":true`) != 2 || strings.Index(d, "Go 1.27") > strings.Index(d, "Rust 3") {
		t.Errorf("a program gets %s", d)
	}
}

// goods is a list as in "lamp $10 3; desk $20 5": a name, a price and the votes for it.
func goods(text string) map[string]string {
	var out strings.Builder
	for one := range strings.SplitSeq(text, "; ") {
		f := strings.Fields(one)
		fmt.Fprintf(&out, "<li><a href='/%[1]s'>%[1]s</a> <b>%s</b> <i>%s</i></li>", f[0], f[1], f[2])
	}
	return map[string]string{"/a": out.String()}
}

const listed = `"page": {"entries": {"selector": "li", "key": "url", "fields": {"name": "a", "url": {"selector": "a", "attribute": "href"}, "price": "b", "votes": "i"}}}`

func TestEntriesThatComeToMeetACondition(t *testing.T) {
	b := newBench(t, goods("lamp $10 3; desk $20 5; bulb $3 1"))
	put := func(conditions string) {
		b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "notify": ["`+chat+`"], "notify_when": [`+conditions+`], `+listed+`}`)
	}
	put(`"price below 9"`)
	b.want("the first check", b.comes("m"), "initial /a")
	b.want("how they stand", b.judged("m"), "price below 9, met")
	b.want("votes move", func() string { b.show(goods("desk $20 7; lamp $10 8; bulb $3 1")); return b.comes("m") }(), "")
	b.show(goods("desk $20 9; lamp $5 9; bulb $3 2"))
	b.want("a price falls", b.comes("m"), "changed /a")
	b.want("it is told", b.tells(), "chat.example: changed /a")
	b.want("in these words", b.reads(), "price below 9\n~ lamp at "+b.site+"/lamp\nprice: $10 → $5")
	all, _ := b.store.Changes(t.Context(), "m", nil, 0, 1<<20)
	if d := string(all[1].Difference); !strings.Contains(d, `"key":"`+b.site+`/lamp","fields":{`) || !strings.Contains(d, `"op":"changed","before":{"price":"$10"}`) {
		t.Errorf("a program gets %s", d)
	}
	b.want("once", b.comes("m"), "")

	b.show(map[string]string{"/a": goods("desk $8 9; lamp $5 9; bulb $3 2")["/a"] + "|" + goods("desk $20 9; lamp $5 9; bulb $3 2")["/a"]})
	b.want("one read is not enough", b.comes("m"), "")
	if p, _ := b.store.WatchedPage(t.Context(), "m", b.site+"/a"); !strings.Contains(string(p.Aside), "desk: price $8") {
		t.Errorf("what is left for the next check: %s", p.Aside)
	}
	b.show(goods("desk $20 9; lamp $12 9; bulb $3 2"))
	b.want("it is not so any more", b.comes("m"), "(changed /a)")
	b.want("nobody is told", b.tells(), "")
	b.show(goods("desk $20 9; lamp $7 9; bulb $3 2; bed $90 0"))
	b.want("it is so again", b.comes("m"), "changed /a")
	b.tells()
	b.want("beside a new one", b.reads(), "price below 9\n~ lamp at "+b.site+"/lamp\nprice: $12 → $7\nand 1 other entry that meets no condition")

	// Conditions that are edited begin with what is held.
	b.show(goods("desk $8 9; lamp $7 9; bulb $3 2; bed $90 0"))
	put(`"entry leaves", "price falls by 10%"`)
	b.want("another condition", b.comes("m"), "changed /a")
	b.tells()
	b.want("in these words", b.reads(), "price falls by 10%\n~ desk at "+b.site+"/desk\nprice: $20 → $8")
	b.show(goods("desk $8 9; lamp $7 9; bulb $3 2"))
	b.want("an entry is gone", b.comes("m"), "changed /a")
	b.tells()
	b.want("in these words", b.reads(), "entry leaves\n- bed at "+b.site+"/bed")
	b.show(map[string]string{"/a": "<p>Nothing here</p>"})
	b.want("a page without the list", b.comes("m"), "")
	b.show(goods("desk $8 9; lamp $7 9; bulb $3 2"))
	b.want("the list is there again", b.comes("m"), "")

	// Without conditions, new entries are what is told.
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", `+listed+`}`)
	b.show(goods("desk $1 9; lamp $1 9"))
	b.want("without conditions", b.comes("m"), "")
	b.show(goods("desk $1 9; lamp $1 9; stool $4 0"))
	b.want("a new one", b.comes("m"), "changed /a")
}

// Values that are read in another way are other values, and nobody's change.
func TestEntriesAreMadeAgain(t *testing.T) {
	b := newBench(t, goods("lamp $10 20; desk $20 5"))
	put := func(price string) {
		b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "notify_when": ["price below 9", "price falls"], `+strings.Replace(listed, `"price": "b"`, `"price": "`+price+`"`, 1)+`}`)
	}
	put("b")
	b.comes("m")
	b.show(goods("lamp $12 20; desk $20 5"))
	b.want("a price rises", b.comes("m"), "(changed /a)")
	put("i")
	b.want("the votes are taken for the price", b.comes("m"), "")
	b.show(goods("lamp $12 20; desk $20 4"))
	b.want("they are compared from then on", b.comes("m"), "changed /a")
}

func TestConditionsOnASite(t *testing.T) {
	b := newBench(t, map[string]string{"/": `<p>Start</p><a href="/a">a</a>`, "/a": "<p>A lamp</p>"})
	b.put("m", `{"site": "@/", "schedule": "every 1h", "notify_when": ["page has 'recall'"]}`)
	b.want("the first check", b.comes("m"), "initial /, initial /a")
	b.show(map[string]string{"/": `<p>Start</p><a href="/a">a</a> <a href="/b">b</a> <a href="/c">c</a>`, "/b": "<p>Recall of a lamp</p>", "/c": "<p>A chair</p>"})
	b.want("new pages", b.comes("m"), "(changed /), (new /c), new /b")
	b.show(map[string]string{"/a": "<p>A lamp</p><p>There is a <b>re</b>call.</p>", "/b": "", "/c": "<p>Two chairs</p>"})
	b.want("an old page", b.comes("m"), "(changed /c), changed /a")
	b.want("a page that is gone", b.comes("m"), "removed /b not_found")
	if m := b.monitor("m"); m.Failing != 0 || m.Pages != 3 {
		t.Errorf("%+v", m)
	}
}

// Where a text stands already, one more line with it is news. What was there from the
// beginning, or is read in another way now, was not added.
func TestWhatAPageAdds(t *testing.T) {
	jobs := func(jobs ...string) string {
		return "<h1>Jobs</h1><ul><li>" + strings.Join(jobs, "</li><li>") + "</li></ul>"
	}
	const engineers, cooks = "Engineer in Berlin, for at least two years and maybe more", "Cook in Berlin, for the whole of the summer and the autumn"
	b := newBench(t, map[string]string{"/": jobs(engineers, cooks) + `<a href="/a">a</a>`, "/a": "<p>Engineers wanted</p>"})
	put := func(more string) {
		b.put("m", `{"site": "@/", "schedule": "every 1h", "notify": ["`+chat+`"], "notify_when": ["page adds 'engineer'", "page removes 'cook'"]`+more+`}`)
	}
	put("")
	b.want("the first check", b.comes("m"), "initial /, initial /a")
	b.want("nothing was added", b.judged("m"), "page adds 'engineer'; page removes 'cook'")
	put(`, "page": {"exclude_lines": ["Jobs"]}`)
	b.want("read in another way", b.comes("m"), "")

	b.show(map[string]string{"/": jobs(cooks, engineers, "Driver") + `<a href="/a">a</a>`})
	b.want("one moved and another came", b.comes("m"), "(changed /)")
	b.show(map[string]string{"/": jobs(cooks, engineers, "Driver", "<b>Engineer</b> in Munich") + `<a href="/a">a</a> <a href="/b">b</a>`, "/b": "<p>An engineer</p>"})
	b.want("one more, and a new page", b.comes("m"), "changed /, new /b")
	b.want("nothing happens", b.comes("m"), "")
	b.tells()
	b.show(map[string]string{"/": jobs(engineers, "Driver", "<b>Engineer</b> in Munich") + `<a href="/a">a</a> <a href="/b">b</a>`})
	b.want("the other goes", b.comes("m"), "changed /")
	b.tells()
	b.want("in these words", b.reads(), "page removes 'cook'\n- - "+cooks+"\n  - "+engineers+"\n  - Driver")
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
