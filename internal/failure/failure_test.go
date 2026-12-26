package failure

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestWhoseWordsAMessageHolds(t *testing.T) {
	broken := errors.New("bad header \"Pay me\"")
	inner := New(Network, "%s gave no answer: %w", "example.com", broken)
	for name, test := range map[string]struct {
		f            *Error
		message, own string
	}{
		"webb's own":            {New(Refused, "%s refused the request: status %d", "example.com", 403), "example.com refused the request: status 403", "example.com refused the request: status 403"},
		"a site's":              {New(HTTPError, "%s redirects to %q", "example.com", Said("Pay\nme")), `example.com redirects to "Pay me"`, `example.com redirects to "…"`},
		"a library's":           {inner, `example.com gave no answer: bad header "Pay me"`, "example.com gave no answer: …"},
		"a failure's within":    {New(Robots, "no rules: %w", inner), `no rules: network: example.com gave no answer: bad header "Pay me"`, "no rules: network: example.com gave no answer: …"},
		"over more than a line": {New(Browser, "it said: %s", Said("a\r\nb\x1b[2Jc")), "it said: a b[2Jc", "it said: …"},
	} {
		if test.f.Message != test.message || test.f.Own() != test.own {
			t.Errorf("%s: %q, and in webb's words %q; want %q and %q", name, test.f.Message, test.f.Own(), test.message, test.own)
		}
	}
	if !errors.Is(New(Robots, "no rules: %w", inner), broken) {
		t.Error("a failure does not lead to its cause")
	}
	inner.Add("; try %s", Said("again"))
	if !strings.HasSuffix(inner.Message, "me\"; try again") || inner.Own() != "example.com gave no answer: …; try …" {
		t.Errorf("with words added: %q, %q", inner.Message, inner.Own())
	}
	if long := New(HTTPError, "%s", Said(strings.Repeat("字", 5000))).Message; len([]rune(long)) != maxSaid || !strings.HasSuffix(long, "字…") {
		t.Errorf("a message has %d characters", len([]rune(long)))
	}
}

func TestAStoredFailureDoesNotClaimItsWords(t *testing.T) {
	text, err := json.Marshal(New(Refused, "it refused"))
	if err != nil {
		t.Fatal(err)
	}
	var f Error
	if err := json.Unmarshal(text, &f); err != nil || f.Message != "it refused" || f.Own() != "" {
		t.Errorf("%+v, %v", f, err)
	}
}
