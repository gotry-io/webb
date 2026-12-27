package monitors

import (
	"context"
	"encoding/json/v2"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/failure"
	"github.com/gotry-io/webb/internal/model"
)

// thinking gives a bench a language model to which nothing matters that says "quote".
func thinking(b *bench) *model.Fake {
	m := &model.Fake{}
	m.Verdict = func(c model.Change, about string, summarize bool) *model.Verdict {
		v := &model.Verdict{Name: model.FakeName, Use: model.Use{Input: 50, Output: 5}}
		if about != "" {
			v.Matters, v.Reason = new(!strings.Contains(c.Text, "quote")), "It is about "+about+"."
		}
		if summarize {
			v.Summary = "Something changed."
		}
		return v
	}
	b.crawler.Model = m
	return m
}

// verdicts are what the changes after the last number say a model said, in order.
func (b *bench) verdicts(after int64) string {
	b.t.Helper()
	changes, err := b.store.Changes(b.t.Context(), "m", nil, after, 1<<20)
	if err != nil {
		b.t.Fatal(err)
	}
	var out []string
	for _, c := range changes {
		said := "nothing"
		if c.Model != nil {
			var v model.Verdict
			if err := json.Unmarshal(c.Model, &v); err != nil {
				b.t.Fatal(err)
			}
			said = strings.Join(v.Lines(), " ")
		}
		if c.HeldBack {
			said = "(" + said + ")"
		}
		out = append(out, said)
	}
	return strings.Join(out, "; ")
}

func TestWhatMatters(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "<p>$20</p>", "/b": "<p>$20</p><p>A month.</p>"})
	m := thinking(b)
	b.put("m", `{"urls": ["@/a", "@/b"], "schedule": "every 1h", "notify": ["`+chat+`"], "notify_about": "prices", "notify_summary": true}`)
	b.want("the first check", b.comes("m"), "initial /a, initial /b")
	b.want("nothing happened", b.comes("m"), "")
	if told := m.Told(); len(told) != 0 {
		t.Errorf("without a change the model was told %q", told)
	}

	seen := b.seen
	b.show(map[string]string{"/a": "<p>$20</p><p>A new quote.</p>"})
	b.want("what does not matter is recorded", b.comes("m"), "(changed /a)")
	b.want("nobody is told", b.tells(), "")
	b.want("why", b.verdicts(seen), "(Summary by a-model: Something changed. It does not matter, says a-model: It is about prices.)")
	if told := m.Told(); len(told) != 1 || !strings.Contains(told[0], "+ A new quote.") {
		t.Errorf("the model was told %q", told)
	}

	b.show(map[string]string{"/b": "<p>$25</p><p>A month.</p>"})
	b.want("what matters", b.comes("m"), "changed /b")
	b.want("is told", b.tells(), "chat.example: changed /b")
	b.want("in these words", b.reads(), "Summary by a-model: Something changed.\nIt matters, says a-model: It is about prices.\n- $20\n+ $25\n  A month.")
	if told := m.Told(); told[len(told)-1] != "- $20\n+ $25\nunchanged: A month." {
		t.Errorf("the model was told %q", told[len(told)-1])
	}
	if c := b.last.Changes[0]; !strings.Contains(string(c.Model), `"matters":true`) {
		t.Errorf("a program would be told %s", c.Model)
	}

	// Whatever is no change of what a page says is told without asking.
	before := len(m.Told())
	b.show(map[string]string{"/a": ""})
	b.comes("m")
	b.want("a page that is gone", b.comes("m"), "removed /a not_found")
	b.want("is told", b.tells(), "chat.example: removed /a")
	if len(m.Told()) != before {
		t.Errorf("the model was told %q", m.Told()[before:])
	}
}

// What meets a condition is told, whatever a model would say.
func TestWhatMattersBesideConditions(t *testing.T) {
	b := newBench(t, product("$100", "Sold out"))
	m := thinking(b)
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "notify": ["`+chat+`"], "page": {"fields": {"price": ".price", "stock": ".stock"}},
		"notify_when": ["price falls by 5%"], "notify_about": "the stock", "notify_summary": true}`)
	b.comes("m")

	seen := b.seen
	b.show(product("$50", "no quote"))
	b.want("it meets the condition", b.comes("m"), "changed /a")
	b.want("it is summarized and not judged", b.verdicts(seen), "Summary by a-model: Something changed.")
	seen = b.seen
	b.show(product("$51", "a quote"))
	b.want("it does not, and does not matter", b.comes("m"), "(changed /a)")
	b.want("it was judged", b.verdicts(seen), "(Summary by a-model: Something changed. It does not matter, says a-model: It is about the stock.)")
	b.show(product("$52", "a quote"))
	b.want("it does not, and matters", b.comes("m"), "changed /a")

	before := len(m.Told())
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "page": {"fields": {"price": ".price", "stock": ".stock"}}, "notify_when": ["price falls by 5%"], "notify_summary": true}`)
	b.show(product("$53", "a quote"))
	b.want("without a judgment the condition alone counts", b.comes("m"), "(changed /a)")
	if len(m.Told()) != before {
		t.Error("a change that is held back by a condition was summarized")
	}
}

// Entries that meet no condition are what a model is to judge, so it is shown them, and so
// is whoever is told.
func TestEntriesThatMatter(t *testing.T) {
	b := newBench(t, map[string]string{"/a": `<p class="post">One</p>`})
	m := thinking(b)
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "notify": ["`+chat+`"], "page": {"entries": {"selector": ".post", "fields": {"title": {}}}},
		"notify_when": ["title has 'Sale'"], "notify_about": "news of the company"}`)
	b.comes("m")
	b.show(map[string]string{"/a": `<p class="post">We moved</p><p class="post">One</p>`})
	b.want("an entry that meets no condition", b.comes("m"), "changed /a")
	b.tells()
	b.want("is told in full", b.reads(), "It matters, says a-model: It is about news of the company.\n+ We moved")
	if told := m.Told(); len(told) != 1 || told[0] != "+ We moved" {
		t.Errorf("the model was told %q", told)
	}
	b.show(map[string]string{"/a": `<p class="post">Sale</p><p class="post">We merged</p><p class="post">We moved</p><p class="post">One</p>`})
	b.want("one that meets a condition, and one that does not", b.comes("m"), "changed /a")
	b.tells()
	b.want("both are told", b.reads(), "title has 'Sale'\n+ Sale\n+ We merged")
	if told := m.Told(); len(told) != 1 {
		t.Errorf("the model was asked again: %q", told)
	}
}

func TestANewPageThatMatters(t *testing.T) {
	b := newBench(t, map[string]string{"/robots.txt": "404", "/": `<h1>Home</h1><a href="/a">A</a>`, "/a": "<h1>One</h1>"})
	m := thinking(b)
	b.put("m", `{"site": "@/", "schedule": "every 1h", "page": {"fields": {"of": "h1"}, "formats": ["markdown"]}, "notify_about": "news"}`)
	b.comes("m")
	b.show(map[string]string{"/b": "<h1>Prices</h1><p>They fall.</p>", "/a": `<h1>One</h1><p>More.</p><a href="/b">B</a>`})
	b.want("a page that is new", b.comes("m"), "changed /a, new /b")
	if told := strings.Join(m.Told(), "|"); !strings.Contains(told, "of: Prices\n\n# Prices\n\nThey fall.") {
		t.Errorf("the model was told %q", told)
	}
}

// Whatever keeps a model from judging, the change is told.
func TestWhatIsInDoubtIsTold(t *testing.T) {
	for name, test := range map[string]struct {
		set  func(b *bench, m *model.Fake)
		page string
		says string
	}{
		"it does not answer": {func(_ *bench, m *model.Fake) {
			m.Verdict = func(model.Change, string, bool) *model.Verdict {
				return &model.Verdict{Name: "a-model", Error: failure.New(failure.Model, "the language model gave no answer: it is out of reach")}
			}
		}, "two", "Not read by a language model: the language model gave no answer: it is out of reach"},
		"there is none any more": {func(b *bench, _ *model.Fake) { b.crawler.Model = nil }, "two",
			"Not read by a language model: this server has no language model any more"},
	} {
		b := newBench(t, map[string]string{"/a": "one"})
		m := thinking(b)
		b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "notify": ["`+chat+`"], "notify_about": "prices"}`)
		b.comes("m")
		test.set(b, m)
		b.show(map[string]string{"/a": test.page})
		b.want(name, b.comes("m"), "changed /a")
		b.want(name, b.tells(), "chat.example: changed /a")
		if got := b.reads(); !strings.HasPrefix(got, test.says+"\n") {
			t.Errorf("%s: it is told %q, want %q first", name, got, test.says)
		}
	}
}

// A difference that leaves something out could hide what matters.
func TestAModelIsToldWhatItDoesNotSee(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	m := thinking(b)
	cut := false
	m.Verdict = func(c model.Change, _ string, _ bool) *model.Verdict {
		cut = c.Cut
		return &model.Verdict{Name: "a-model", Error: failure.New(failure.TooLarge, "it is too long")}
	}
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "notify_about": "prices"}`)
	b.comes("m")
	b.show(map[string]string{"/a": strings.Repeat("<p>A line that is new.</p><p>Another.</p>", 400)})
	if b.want("a long change", b.comes("m"), "changed /a"); !cut {
		t.Error("the model is not told that it does not see all of the change")
	}
}

// A slow model holds up a check for so long and no longer.
func TestAModelThatTakesItsTime(t *testing.T) {
	pages, later := map[string]string{}, map[string]string{}
	var urls []string
	for _, name := range strings.Split("abcdefgh", "") {
		pages["/"+name], later["/"+name] = "one", "two"
		urls = append(urls, `"@/`+name+`"`)
	}
	b := newBench(t, pages)
	m := thinking(b)
	m.Verdict = func(model.Change, string, bool) *model.Verdict {
		b.now.Advance(2 * time.Minute)
		return &model.Verdict{Name: "a-model", Matters: new(false)}
	}
	b.put("m", `{"urls": [`+strings.Join(urls, ", ")+`], "schedule": "every 1h", "notify_about": "prices"}`)
	b.comes("m")
	seen := b.seen
	b.show(later)
	b.comes("m")
	const late = "Not read by a language model: the language model has taken the 10 minutes it has for a check"
	if got := b.verdicts(seen); strings.Count(got, "It does not matter") != 5 || strings.Count(got, late) != 3 {
		t.Errorf("%s", got)
	}
}

// A check that is interrupted while a model thinks is made again.
func TestAJudgmentThatIsInterrupted(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	m := thinking(b)
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "notify_about": "prices"}`)
	b.comes("m")
	b.show(map[string]string{"/a": "two"})
	b.now.Advance(time.Hour)
	ctx, cancel := context.WithCancel(t.Context())
	m.Verdict = func(model.Change, string, bool) *model.Verdict { cancel(); return nil }
	b.check(ctx, b.monitor("m"))
	b.want("nothing is recorded", b.found("m"), "")
	thinking(b)
	b.want("the change is still there", b.comes("m"), "changed /a")
}

func TestAMonitorAndNoModel(t *testing.T) {
	b := newBench(t, map[string]string{"/a": "one"})
	for option, want := range map[string]string{
		`"notify_about": "prices"`:                            "WEBB_MODEL_URL",
		`"notify_summary": true`:                              "WEBB_MODEL_URL",
		`"notify_about": " "`:                                 "notify_about",
		`"notify_about": "` + strings.Repeat("ä", 1001) + `"`: "notify_about: say in at most 1000 characters",
	} {
		definition := []byte(strings.ReplaceAll(`{"urls": ["@/a"], "schedule": "every 1h", `+option+`}`, "@", b.site))
		if _, err := b.Try(t.Context(), "m", definition); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%.40s: %v, want one about %s", option, err, want)
		}
	}
}
