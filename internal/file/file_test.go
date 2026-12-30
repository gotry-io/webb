package file

import (
	"bytes"
	"encoding/json/jsontext"
	"fmt"
	"regexp"
	"strings"
	"testing"
)

const whole = `# The pages the team watches.
monitors:
  pricing: &usual
    urls:
      - https://example.com/pricing
    page:
      include: ["#price", '*[data-price]']
      timeout: 1m30s
      headers: {X-Day: 2026-12-01}
      full_page: false
    schedule: '*/15 9-17 * * 1-5'
    notify: [team]

  docs:
    <<: *usual
    site: "https://docs.example.com/guide" # and what is below it
    limit: 5_00
    concurrency: 0x10
    max_depth: -1
    schedule: daily at 9:00
    page: {}
`

func TestAFile(t *testing.T) {
	all, wrong := Read("monitors.yaml", []byte(whole))
	if wrong != nil || len(all) != 2 {
		t.Fatalf("%v, %v", all, wrong)
	}
	for i, want := range []string{
		`pricing {"urls":["https://example.com/pricing"],"page":{"include":["#price","*[data-price]"],"timeout":"1m30s","headers":{"X-Day":"2026-12-01"},"full_page":false},"schedule":"*/15 9-17 * * 1-5","notify":["team"]}`,
		`docs {"site":"https://docs.example.com/guide","limit":500,"concurrency":16,"max_depth":-1,"schedule":"daily at 9:00","page":{},"urls":["https://example.com/pricing"],"notify":["team"]}`,
	} {
		if got := all[i].Name + " " + string(all[i].Definition); got != want {
			t.Errorf("%s\nwant\n%s", got, want)
		}
	}
}

func TestMistakesInAFile(t *testing.T) {
	for text, want := range map[string]string{
		"":                                  "f.yaml: the file has no monitors",
		"# none yet\n":                      "f.yaml: the file has no monitors",
		"monitors:\n":                       "f.yaml: the file has no monitors",
		"monitors: {}\n":                    "f.yaml: the file has no monitors",
		"monitor:\n  a: {}\n":               `f.yaml:1: webb knows no "monitor" here; monitors stand under "monitors"`,
		"- a\n":                             "f.yaml:1: names are expected here, each with a colon behind it",
		"monitors: [a]\n":                   "f.yaml:1: names are expected here, each with a colon behind it",
		"monitors:\n  a: {}\n---\n":         "f.yaml:3: a second document begins here; a file has one",
		"monitors:\n  a: {}\n  b: {}\n  a:": `f.yaml:4: "a" is there twice`,
		"monitors:\n  '': {}\n":             "f.yaml:2: a monitor without a name",
		"monitors:\n  a:\n":                 "f.yaml:2: a: names are expected here, each with a colon behind it",
		"monitors:\n  a:\n    page: {include: .a,\n      include: .b}\n": `f.yaml:4: a: "include" is there twice`,
		"monitors:\n  a:\n    page:\n      include: #price\n":            "f.yaml:4: a: page.include: this option has no value; one that begins with # stands in quotation marks",
		"monitors:\n  a:\n    schedule: */15 * * * *\n":                  "f.yaml:3: did not find expected alphabetic or numeric character; a text that begins with * stands in quotation marks",
		"monitors:\n  a:\n\tschedule: daily\n":                           "f.yaml:3: found character that cannot start any token; lines are indented with spaces, and not with tabs",
		"monitors:\n  a: *b\n":                                           "f.yaml:2: unknown anchor 'b' referenced; a text that begins with * stands in quotation marks",
		"monitors:\n  a: &a\n    page: *a\n":                             "f.yaml:2: a: the file holds too much, or an alias of itself",
		"monitors:\n  a:\n    <<: [1]\n":                                 "f.yaml:3: a: names are expected here, each with a colon behind it",
		"monitors:\n  a:\n    limit: .inf\n":                             "f.yaml:3: a: limit: this is no number webb can read; a text stands in quotation marks",
		"monitors:\n  a:\n    limit: !!binary aGk=\n":                    "f.yaml:3: a: limit: webb does not know the tag !!binary",
		"monitors:\n  a:\n    ? [b]\n    : 1\n":                          "f.yaml:3: a: a name is expected here",
	} {
		all, wrong := Read("f.yaml", []byte(text))
		var said []string
		for _, w := range wrong {
			said = append(said, w.Error())
		}
		if strings.Join(said, "\n") != want {
			t.Errorf("%q: %v, %q, want %q", text, all, said, want)
		}
	}
	if _, wrong := Read("f.yaml", []byte("monitors:\n  a: {b: ~}\n  c: {d: ~}\n")); len(wrong) != 2 {
		t.Errorf("all mistakes are told: %v", wrong)
	}
}

func TestAFileThatGrows(t *testing.T) {
	text := "monitors:\n  a:\n    x0: &x0 [1, 1, 1, 1, 1, 1, 1, 1, 1, 1]\n"
	for i := range 9 {
		at := fmt.Sprintf("*x%d", i)
		text += fmt.Sprintf("    x%d: &x%d [%s]\n", i+1, i+1, strings.Repeat(at+", ", 9)+at)
	}
	if all, wrong := Read("f.yaml", []byte(text)); all != nil || len(wrong) != 1 || !strings.Contains(wrong[0].What, "too much") {
		t.Errorf("%v", wrong)
	}
}

func TestWhereAMistakeStands(t *testing.T) {
	const text = `monitors:
  a:
    urls:
      - https://example.com/a
      - https://intranet.example.com/b
    page:
      timeout: 1s
      headers:
        X-Key: "30s"
    limt: 5
    notify_when:
      - price falls
      - price fals
    schedule: often
`
	all, wrong := Read("f.yaml", []byte(text))
	if wrong != nil {
		t.Fatal(wrong)
	}
	for what, line := range map[string]int{
		`webb has no option "limt"`:                                           10,
		`webb has no option "page.headers.X-Key.b"`:                           9,
		`timeout: 1s is not between 5s and 5m`:                                7,
		`page.timeout: this option takes a duration such as "30s"`:            7,
		`urls.1: this option takes a text`:                                    5,
		`notify_when: "price fals": "fals" is none of falls`:                  13,
		`notify_when: at most 20 conditions`:                                  11,
		`"https://intranet.example.com/b" is an address of a private network`: 5,
		`intranet.example.com is not a public address`:                        5,
		`schedule: "often" is no schedule`:                                    14,
		`the name of a monitor is at most 100 letters`:                        2,
		`site: this names a site, and urls name pages`:                        2,
		`"" is nothing`: 2,
		`page.headers.X-Key: … stands for a value that webb does not show; write "itself"`: 9,
	} {
		if got := all[0].Mistake(what); got.Line != line || got.Error() != fmt.Sprintf("f.yaml:%d: a: %s", line, what) {
			t.Errorf("%s, want line %d", got, line)
		}
	}
}

func TestWhatIsWrittenIsRead(t *testing.T) {
	definition := jsontext.Value(`{"urls":["https://example.com/pricing"],"page":{"include":["#price","*","a: b","- c","yes","null","1.0","2026-12-01","","  x ","é\t\u0007","two\n\nlines\n"],"headers":{"404":"…"},"fields":{},"wait":"0s"},"limit":5,"ratio":1.5,"deep":true,"none":null}`)
	var out bytes.Buffer
	err := Write(&out, []string{"what is left out"}, []Shown{{Name: "a", Definition: definition, About: []string{"checked", "it says\nmonitors: \u2028b"}}, {Name: "1.5", Definition: jsontext.Value(`{}`)}})
	if err != nil {
		t.Fatal(err)
	}
	all, wrong := Read("f.yaml", out.Bytes())
	if wrong != nil || len(all) != 2 || all[1].Name != "1.5" {
		t.Fatalf("%v, %v\n%s", all, wrong, out.String())
	}
	want := jsontext.Value(strings.Replace(string(definition), `,"none":null`, "", 1))
	got := all[0].Definition
	if err := want.Canonicalize(); err != nil {
		t.Fatal(err)
	}
	if err := got.Canonicalize(); err != nil || !bytes.Equal(got, want) {
		t.Errorf("%s\nwant\n%s\nin\n%s", got, want, out.String())
	}
	if !strings.HasPrefix(out.String(), "# what is left out\nmonitors:\n  # checked\n  # it says monitors: b\n  a:\n    urls:\n") {
		t.Errorf("%s", out.String())
	}
}

func TestAMonitorThatIsOutStandsInComments(t *testing.T) {
	of := func(selector string) jsontext.Value {
		text, _ := jsontext.AppendQuote(nil, selector)
		return jsontext.Value(`{"urls":["https://example.com/"],"page":{"include":[` + string(text) + `]}}`)
	}
	var out bytes.Buffer
	err := Write(&out, []string{"above", "", "below"}, []Shown{{Name: "a", Definition: of("p"), About: []string{"not watched"}, Out: true}, {Name: "b", Definition: of("two\n\nlines\n"), Out: true}, {Name: "c", Definition: of("p")}})
	if err != nil {
		t.Fatal(err)
	}
	if want := "# above\n#\n# below\nmonitors:\n  # not watched\n  #a:\n  #  urls:\n  #  - https://example.com/\n  #  page:\n  #    include:\n  #    - p\n\n"; !strings.HasPrefix(out.String(), want) {
		t.Errorf("%s\nwant\n%s", out.String(), want)
	}
	all, wrong := Read("f.yaml", out.Bytes())
	if wrong != nil || len(all) != 1 || all[0].Name != "c" {
		t.Errorf("%v, %v, want c alone\n%s", all, wrong, out.String())
	}
	all, wrong = Read("f.yaml", regexp.MustCompile(`(?m)^  #([^ ]|  )`).ReplaceAll(out.Bytes(), []byte("  $1")))
	if wrong != nil || len(all) != 3 || string(all[1].Definition) != string(of("two\n\nlines\n")) {
		t.Errorf("%v, %v, want all three once the marks are gone\n%s", all, wrong, out.String())
	}
}

// Whatever a file holds, reading it comes to an end.
func FuzzRead(f *testing.F) {
	for _, text := range []string{"", whole, "monitors:\n  a: &a\n    page: *a\n", "monitors:\n  a:\n    limit: .inf\n"} {
		f.Add([]byte(text))
	}
	f.Fuzz(func(_ *testing.T, text []byte) { Read("fuzz.yaml", text) })
}
