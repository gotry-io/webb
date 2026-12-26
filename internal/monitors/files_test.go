package monitors

import (
	"strings"
	"testing"
)

// JSON on one line is compared value by value, and stays as it was served.
func TestJSON(t *testing.T) {
	b := newBench(t, map[string]string{"/v1.json": `{"plan":"pro","price":20,"seats":5,"regions":["eu","us"]}`})
	b.put("m", `{"urls": ["@/v1.json"], "schedule": "every 1h", "notify": ["`+chat+`"]}`)
	b.want("the first check", b.comes("m"), "new /v1.json*")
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
