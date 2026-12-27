package monitors

import (
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/failure"
)

// JSON on one line is compared value by value, and stays as it was served.
func TestJSON(t *testing.T) {
	b := newBench(t, map[string]string{"/v1.json": `{"plan":"pro","price":20,"seats":5,"regions":["eu","us"]}`})
	b.put("m", `{"urls": ["@/v1.json"], "schedule": "every 1h", "notify": ["`+chat+`"]}`)
	b.want("the first check", b.comes("m"), "initial /v1.json")
	b.show(map[string]string{"/v1.json": "{\"price\": 20, \"plan\": \"pro\",\n \"seats\": 5, \"regions\": [\"\\u0065u\", \"us\"]}\n"})
	b.want("written in another way", b.comes("m"), "")
	served := `{"seats":5,"plan":"pro","price":25,"regions":["eu","us"]}`
	b.show(map[string]string{"/v1.json": served})
	b.want("a price", b.comes("m"), "changed /v1.json")
	b.tells()
	b.want("in these words", b.reads(), "  {\n    \"plan\": \"pro\",\n-   \"price\": 20,\n+   \"price\": 25,\n    \"regions\": [\n      \"eu\",")
	c, err := b.store.Change(t.Context(), b.seen)
	if err != nil || string(c.Original) != served {
		t.Errorf("the response is kept as %q, %v", c.Original, err)
	}
	if !strings.Contains(string(c.After), `{\n  \"plan\": \"pro\",\n  \"price\": 25,`) {
		t.Errorf("a program gets %s", c.After)
	}
	b.show(map[string]string{"/v1.json": strings.Replace(served, `"eu","us"`, `"us","eu"`, 1)})
	b.want("a list in another order", b.comes("m"), "changed /v1.json")
}

// A file that is no page is known by its checksum, and whoever watches it is told so.
func TestFiles(t *testing.T) {
	b := newBench(t, map[string]string{"/fw.zip": "PK\x03\x04 one", "/bad.pdf": "%PDF-1.7 nothing", "/": `<a href="/fw">Firmware</a>`, "/fw": ">/fw.zip"})
	b.put("m", `{"urls": ["@/fw.zip"], "schedule": "every 12h", "notify": ["`+chat+`"]}`)
	b.want("the first check", b.comes("m"), "initial /fw.zip")
	warned := func() string {
		p, err := b.store.WatchedPage(t.Context(), "m", b.site+"/fw.zip")
		if err != nil {
			t.Fatal(err)
		}
		if p.Warnings != nil && p.Warnings[0].Code != failure.WarnUnsupportedType {
			t.Errorf("warned of %+v", p.Warnings)
		}
		return p.Warnings.String()
	}
	const warning = "webb cannot read a file of this type, and compares only its size and checksum"
	b.want("what is compared", warned(), warning)
	b.want("the same file", b.comes("m"), "")
	b.want("it is said each time", warned(), warning)
	b.show(map[string]string{"/fw.zip": "PK\x03\x04 two"})
	b.want("another one", b.comes("m"), "changed /fw.zip")
	b.tells()
	if got := b.reads(); !strings.Contains(got, "+ SHA-256: ") || strings.Contains(got, "+ Size: ") {
		t.Errorf("a person reads %s", got)
	}
	if c, err := b.store.Change(t.Context(), b.seen); err != nil || string(c.Original) != "PK\x03\x04 two" {
		t.Errorf("what is kept: %q, %v", c.Original, err)
	}
	b.show(map[string]string{"/fw.zip": "PK\x03\x04 three|PK\x03\x04 four|PK\x03\x04 five|PK\x03\x04 six"})
	b.want("one that is made for each request", b.comes("m"), "")

	b.put("n", `{"urls": ["@/bad.pdf"], "schedule": "every 1h"}`)
	b.comes("n")
	b.want("a document that is damaged", b.stands("n"), "/bad.pdf failed")
	b.put("r", `{"urls": ["@/fw.zip"], "schedule": "every 1h", "page": {"fields": {"a": "h1"}}}`)
	b.comes("r")
	b.want("rules for a file", b.stands("r"), "/fw.zip failed")
	b.put("s", `{"site": "@/", "schedule": "every 1h"}`)
	b.comes("s")
	b.want("a file of a site", b.stands("s"), "/ new, /fw failed")
}
