package monitors

import (
	"fmt"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/content"
)

func hotel(price string, looking int, about string) map[string]string {
	return map[string]string{"/a": fmt.Sprintf("<h1>Hotel</h1><p>%s a night</p><p>%d people are looking</p><p>%s</p>", price, looking, about)}
}

// A line that its user leaves out is never told, nor shown beside what is.
func TestLinesThatDoNotCount(t *testing.T) {
	b := newBench(t, hotel("$90", 3, "A garden"))
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "notify": ["`+chat+`"], "page": {"exclude_lines": ["/^\\d+ people/"]}}`)
	b.want("the first check", b.comes("m"), "initial /a")
	b.show(hotel("$90", 12, "A garden"))
	b.want("only such a line changed", b.comes("m"), "")
	b.want("the page is the same", b.stands("m"), "/a same")
	if p, err := b.store.WatchedPage(t.Context(), "m", b.site+"/a"); err != nil || p.Aside != nil {
		t.Errorf("it is listed as set aside: %s, %v", p.Aside, err)
	}
	b.show(hotel("$80", 1, "A garden"))
	b.want("another changed too", b.comes("m"), "changed /a")
	b.tells()
	b.want("in these words", b.reads(), "Hotel\n- $90 a night\n+ $80 a night\n  A garden")

	b.show(hotel("$80", 5, "A garden"))
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "notify": ["`+chat+`"]}`)
	b.want("all lines again, of which one changed since", b.comes("m"), "changed /a")
	b.tells()
	b.want("in these words", b.reads(), "Hotel\n  $80 a night\n- 1 people are looking\n+ 5 people are looking\n  A garden")
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "page": {"exclude_lines": ["Garden", "people"]}}`)
	b.want("another option is no change", b.comes("m"), "")
	b.show(map[string]string{"/a": "<p>5 people</p>"})
	b.want("nothing is left of the page", b.comes("m"), "")
	b.want("which is a failure", b.stands("m"), "/a failed")
}

// Where nothing has what is waited for, the page says so, and the first line is news.
func TestOnlyLinesThatCount(t *testing.T) {
	jobs := func(jobs ...string) map[string]string {
		return map[string]string{"/a": "<h1>Jobs</h1><ul><li>" + strings.Join(jobs, "</li><li>") + "</li></ul>"}
	}
	b := newBench(t, jobs("Cook"))
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "notify": ["`+chat+`"], "page": {"include_lines": ["engineer"]}}`)
	b.want("the first check", b.comes("m"), "initial /a")
	if p, err := b.store.WatchedPage(t.Context(), "m", b.site+"/a"); err != nil || p.Warnings.String() != "no line of the page has what include_lines names" {
		t.Errorf("it is warned of %q, %v", p.Warnings.String(), err)
	}
	b.show(jobs("Cook", "Driver"))
	b.want("others do not count", b.comes("m"), "")
	b.show(jobs("Cook", "Engineer", "Driver"))
	b.want("the first comes", b.comes("m"), "changed /a")
	b.tells()
	b.want("in these words", b.reads(), "+ - Engineer")
	b.show(jobs("Cook"))
	b.want("the last goes", b.comes("m"), "changed /a")
	b.tells()
	b.want("in these words", b.reads(), "- - Engineer")
}

func TestReadingWhichLinesCount(t *testing.T) {
	b := newBench(t, hotel("$90", 3, "A garden"))
	r, err := b.Read(t.Context(), []byte(strings.ReplaceAll(`{"urls": ["@/a"], "schedule": "every 1h", "page": {"exclude_lines": ["people", "pool"]}}`, "@", b.site)))
	if err != nil {
		t.Fatal(err)
	}
	want := []content.Found{{Option: "exclude_lines", Text: "people", Found: 1, First: []string{"3 people are looking"}}, {Option: "exclude_lines", Text: "pool"}}
	if fmt.Sprint(r.Lines) != fmt.Sprint(want) || r.Content.Markdown != "# Hotel\n\n$90 a night\n\nA garden" {
		t.Errorf("%+v, %q", r.Lines, r.Content.Markdown)
	}
}

// JSON comes on one line, and its lines are chosen as they are compared.
func TestLinesOfJSON(t *testing.T) {
	b := newBench(t, map[string]string{"/v1.json": `{"price":20,"served_at":"10:00","id":1}`})
	b.put("m", `{"urls": ["@/v1.json"], "schedule": "every 1h", "page": {"exclude_lines": ["\"served_at\""]}}`)
	b.comes("m")
	b.show(map[string]string{"/v1.json": `{"price":20,"served_at":"11:00","id":1}`})
	b.want("when it was served", b.comes("m"), "")
	b.show(map[string]string{"/v1.json": `{"price":25,"served_at":"12:00","id":1}`})
	b.want("the price", b.comes("m"), "changed /v1.json")
}

func TestLinesOfAFile(t *testing.T) {
	b := newBench(t, map[string]string{"/fw.zip": "PK\x03\x04 one"})
	b.put("m", `{"urls": ["@/fw.zip"], "schedule": "every 12h", "page": {"include_lines": ["one"]}}`)
	b.comes("m")
	b.want("there are none to take", b.stands("m"), "/fw.zip failed")
}

// A page of which all but the frame was taken goes on to be read so, also where no line of
// what it calls its main content counts.
func TestLinesOfAWholePage(t *testing.T) {
	page := func(main string) map[string]string {
		return map[string]string{"/a": main + "</main><div><p>" + strings.Repeat("What a plan costs. ", 60) + "</p></div><main hidden>"}
	}
	b := newBench(t, page("Pro"))
	b.put("m", `{"urls": ["@/a"], "schedule": "every 1h", "page": {"include_lines": ["costs"]}}`)
	b.want("the first check", b.comes("m"), "initial /a")
	b.show(page(strings.Repeat("Pro ", 200)))
	b.want("its main content counts now", b.comes("m"), "")
	if p, err := b.store.WatchedPage(t.Context(), "m", b.site+"/a"); err != nil || p.Warnings.String() != "" || !p.Whole {
		t.Errorf("it is warned of %q, and read whole: %t, %v", p.Warnings.String(), p.Whole, err)
	}
}
