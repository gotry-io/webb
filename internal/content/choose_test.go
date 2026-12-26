package content

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/gotry-io/webb/internal/failure"
)

const status = "# Status\n\n**Last updated:** [today](https://example.com/log)\n\n## Regions\n\n| Region | State |\n| --- | --- |\n| Frankfurt | up |\n| Dublin | slow |\n\n" +
	"- 12 people are looking\n- Frankfurt is new\n\n![](map.png)\n\n```sh\nping frankfurt\n\n\ntrace dublin\n```\n\nBye"

func TestLinesAreChosen(t *testing.T) {
	for name, test := range map[string]struct {
		include, exclude []string
		want             string
	}{
		"left out":           {nil, []string{"last updated: today", `/^\d+ people/`}, strings.NewReplacer("**Last updated:** [today](https://example.com/log)\n\n", "", "- 12 people are looking\n", "").Replace(status)},
		"none of them":       {nil, []string{"London"}, status},
		"only these":         {[]string{"/frankfurt/i"}, nil, "| Frankfurt | up |\n\n- Frankfurt is new\n\n```sh\nping frankfurt\n```"},
		"these but those":    {[]string{"frankfurt", `/^(Region|Status)\b/`}, []string{"is new", "ping"}, "# Status\n\n| Region | State |\n| --- | --- |\n| Frankfurt | up |"},
		"nothing there":      {[]string{"London"}, nil, ""},
		"all that is said":   {nil, []string{"/./"}, ""}, // a picture without a word is no answer
		"a block, left out":  {nil, []string{"ping", "trace"}, strings.Replace(status, "```sh\nping frankfurt\n\n\ntrace dublin\n```\n\n", "", 1)},
		"a part of a block":  {nil, []string{"trace"}, strings.Replace(status, "\n\n\ntrace dublin", "", 1)},
		"the end of a block": {nil, []string{"ping"}, strings.Replace(status, "ping frankfurt\n\n\n", "", 1)},
	} {
		c, err := ChooseLines(test.include, test.exclude)
		if err != nil {
			t.Fatal(err)
		}
		got, _, err := c.Of(t.Context(), status)
		if err != nil || got != test.want {
			t.Errorf("%s: %v\n%s\nwant\n%s", name, err, got, test.want)
		}
	}
}

// A page that never had a word has lost none.
func TestPicturesAreNotLeftOut(t *testing.T) {
	c, err := ChooseLines(nil, []string{"/./"})
	if err != nil {
		t.Fatal(err)
	}
	if got, _, err := c.Of(t.Context(), "![](a.png)\n\n![](b.png)"); err != nil || got != "![](a.png)\n\n![](b.png)" {
		t.Errorf("%v: %q", err, got)
	}
}

func TestWhatFindsWhichLines(t *testing.T) {
	c, err := ChooseLines([]string{"London", "/dublin|frankfurt/i"}, []string{"Frankfurt"})
	if err != nil {
		t.Fatal(err)
	}
	_, got, err := c.Of(t.Context(), status+"\n\nFrankfurt "+strings.Repeat("ß", 500))
	want := []Found{
		{Option: "include_lines", Text: "London"},
		{Option: "include_lines", Text: "/dublin|frankfurt/i", Found: 6, First: []string{"Frankfurt up", "Dublin slow", "Frankfurt is new"}},
		{Option: "exclude_lines", Text: "Frankfurt", Found: 4, First: []string{"Frankfurt up", "Frankfurt is new", "ping frankfurt"}},
	}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%v: %+v, want %+v", err, got, want)
	}
	if _, got, _ := c.Of(t.Context(), "Frankfurt "+strings.Repeat("ß", 500)); got[2].First[0] != "Frankfurt "+strings.Repeat("ß", 189)+"…" {
		t.Errorf("a long line is shown as %q", got[2].First[0])
	}
}

func TestLinesThatCannotBeChosen(t *testing.T) {
	if c, err := ChooseLines(nil, nil); c != nil || err != nil {
		t.Errorf("none is %v, %v", c, err)
	}
	for text, want := range map[string]string{
		"":           `exclude_lines: "": it is empty`,
		"/(/":        `exclude_lines: "/(/": /(/ is no regular expression`,
		`\d+ people`: "exclude_lines: ",
	} {
		if _, err := ChooseLines(nil, []string{text}); !failure.Is(err, failure.InvalidRequest) || !strings.HasPrefix(err.Error(), "invalid_request: "+want) {
			t.Errorf("%q: %v, want one with %s", text, err, want)
		}
	}
	many := make([]string, 51)
	for i := range many {
		many[i] = "a"
	}
	if _, err := ChooseLines(many, many); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "at most 100") {
		t.Errorf("too many: %v", err)
	}
}

func TestChoosingLinesEndsWithItsTime(t *testing.T) {
	c, err := ChooseLines(nil, []string{"/(a?){1000}b/"})
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{"one line": strings.Repeat("a", 5<<20), "many lines": strings.Repeat(strings.Repeat("a", 1000)+"\n", 5<<10)} {
		ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
		start := time.Now()
		_, _, err := c.Of(ctx, text)
		cancel()
		if took := time.Since(start); !failure.Is(err, failure.Timeout) || took > 10*time.Second {
			t.Errorf("%s: %v after %v, want a timeout", name, err, took)
		}
	}
}
