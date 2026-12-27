package notify

import (
	"encoding/json/v2"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/gotry-io/webb/internal/failure"
)

const (
	bot    = "123456789:AAE-made_up-token-of-a-bot-1234567"
	signed = "whsec_MfKQ9r8GKYqrTwjUPD8ILPZIo2LaLaSw"
)

func at(t *testing.T, text string) Destination {
	t.Helper()
	d, err := Named{}.Read([]string{text})
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return d[0]
}

func TestDestinationsAreShownWithoutTheirSecrets(t *testing.T) {
	for _, c := range []struct{ text, kind, shown string }{
		{"https://example.com/hook/s3cret?key=s3cret#" + signed, "webhook", "https://example.com/…"},
		{"http://Hooks.Example.com:8080#" + signed, "webhook", "http://hooks.example.com:8080/…"},
		{"https://hooks.slack.com/services/T0/B0/s3cret", "slack", "https://hooks.slack.com/…"},
		{"https://discord.com/api/webhooks/123/s3cret_-x", "discord", "https://discord.com/…"},
		{"https://ptb.discord.com/api/v10/webhooks/123/s3cret?thread_id=5", "discord", "https://ptb.discord.com/…"},
		{"telegram://" + bot + "@-1001234567890", "telegram", "telegram://…@-1001234567890"},
		{"telegram://" + bot + "@example_channel", "telegram", "telegram://…@example_channel"},
		{"ntfy://ntfy.sh/s3cret-topic", "ntfy", "ntfy://ntfy.sh/…"},
		{"ntfy+http://me:s3cret@192.168.1.5:8080/alerts", "ntfy", "ntfy+http://192.168.1.5:8080/…"},
		{"gotify://Gotify.example.com/s3cret.token-of_it", "gotify", "gotify://gotify.example.com/…"},
		{"gotify+http://192.168.1.5:8080/below/s3cret", "gotify", "gotify+http://192.168.1.5:8080/…"},
		{"apprise+http://apprise:8000", "apprise", "apprise+http://apprise:8000/…"},
		{"apprise://me:s3cret@Apprise.example.com/s3cret-key?tag=phone,desk", "apprise", "apprise://apprise.example.com/…"},
		{"smtps://me%40example.com:s3cret@smtp.example.com/?to=you@example.com", "email", "smtps://…@smtp.example.com/?from=me@example.com&to=you@example.com"},
		{"smtps://me@example.com:s3cret@smtp.example.com/?to=you+webb@example.com,Me%20Too%20<too@example.com>", "email", "smtps://…@smtp.example.com/?from=me@example.com&to=you+webb@example.com,too@example.com"},
		{"smtp://relay.example.com:25/?from=webb@example.com&to=you@example.com", "email", "smtp://relay.example.com:25/?from=webb@example.com&to=you@example.com"},
	} {
		d := at(t, " "+c.text+"\n")
		if d.kind != c.kind || d.String() != c.shown {
			t.Errorf("%s is %s and shown as %s, want %s and %s", c.text, d.kind, d, c.kind, c.shown)
		}
		// However it is printed.
		text, err := json.Marshal(map[string]any{"to": d, "all": []Destination{d}})
		if err != nil {
			t.Fatal(err)
		}
		for _, printed := range []string{fmt.Sprintf("%v %+v %#v %s %q", d, d, d, d, d), fmt.Sprintf("%v %+v", &d, []Destination{d}), string(text)} {
			for _, secret := range []string{"s3cret", bot[10:], signed[6:]} {
				if strings.Contains(printed, secret) {
					t.Errorf("%s prints its secret: %s", c.shown, printed)
				}
			}
		}
		// What was shown is not taken for the address, unless it is the address.
		again, err := Named{}.Read([]string{d.String()})
		if strings.Contains(d.String(), "…") {
			if !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "as webb shows") {
				t.Errorf("%s was taken: %v", d, err)
			}
		} else if err != nil || again[0].String() != d.String() {
			t.Errorf("%s is not taken: %v", d, err)
		}
	}
}

func TestMistakesInDestinations(t *testing.T) {
	for text, want := range map[string]string{
		"":                                                                 "https://",
		"s3cret":                                                           "WEBB_NOTIFY_",
		"slack://s3cret/B0":                                                "https://hooks.slack.com/services/",
		"example.com/s3cret":                                               "https://",
		"https://me:s3cret@example.com/hook":                               "login",
		"https:///s3cret":                                                  "https://",
		"https://exa mple.com/s3cret":                                      "https://",
		"https://example.com/%zz/s3cret":                                   "https://",
		"https://example.com/hook#s3cret":                                  "whsec_",
		"https://example.com/s3cret":                                       "on a phone by ntfy://ntfy.sh/",
		"https://ntfy.sh/s3cret":                                           "ntfy://ntfy.sh/<topic>",
		"ntfys://ntfy.example.com/s3cret":                                  "ntfy://ntfy.sh/<topic>",
		"tgram://s3cret/-100123":                                           "telegram://<",
		"s3cret@example.com":                                               "smtps://",
		"mailto:s3cret@example.com":                                        "smtps://",
		"mailtos://me:s3cret@example.com":                                  "smtps://",
		"the s3cret one":                                                   "a name the server has",
		"https://example.com/hook#whsec_c2hvcnQ":                           "24 to 64",
		"http://hooks.slack.com/services/T/B/s3cret":                       "https://hooks.slack.com/services/",
		"https://hooks.slack.com/triggers/s3cret":                          "https://hooks.slack.com/services/",
		"https://discord.com/channels/s3cret":                              "https://discord.com/api/webhooks/",
		"https://discord.com/api/webhooks/1/s3cret/slack":                  "https://discord.com/api/webhooks/",
		"telegram://" + bot:                                                "telegram://<",
		"telegram://s3cret@-100123":                                        "telegram://<",
		"telegram://" + bot + "@-100/s3cret":                               "telegram://<",
		"telegram://" + bot + "@a b":                                       "telegram://<",
		"ntfy://ntfy.sh":                                                   "ntfy://",
		"ntfy://ntfy.sh/a/s3cret":                                          "ntfy://",
		"ntfy://ntfy.sh/s3cret?priority=5":                                 "ntfy://",
		"gotify://gotify.example.com":                                      "gotify://",
		"gotify://gotify.example.com/s3cret/":                              "gotify://",
		"gotify://me:s3cret@gotify.example.com/token":                      "gotify://",
		"gotifys://gotify.example.com/s3cret":                              "gotify://",
		"apprise+http://apprise:8000/notify/s3cret":                        "apprise://",
		"apprises://apprise.example.com/s3cret":                            "apprise://",
		"apprise://apprise.example.com/s3cret?tags=a":                      "apprise://",
		"apprise://apprise.example.com/?tag=s3cret":                        "key",
		"smtp://me:s3cret@smtp.example.com/?to=you@example.com":            "from",
		"smtp://me@example.com:s3cret@smtp.example.com":                    "to",
		"smtp://smtp.example.com/?from=a@b.c&to=s3cret":                    "to",
		"smtp://smtp.example.com/?from=a@b.c&to=a@b.c&tls=s3cret":          "from",
		"smtp://smtp.example.com/?from=a@b.c&to=a@b.c%0d%0aBcc:s3cret@b.c": "to",
		"smtp://me@example.com@smtp.example.com/?to=a@b.c&from=a@b.c":      "password",
		"https://example.com/" + strings.Repeat("s3cret", 1000):            "long",
	} {
		_, err := Named{}.Read([]string{text})
		if !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v; want invalid_request that says %q", text, err, want)
		}
		if err != nil && (strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), bot[10:])) {
			t.Errorf("a mistake shows the secret: %v", err)
		}
	}
}

func TestDestinationsByName(t *testing.T) {
	named, err := FromEnvironment([]string{"HOME=/root", "WEBB_TOKEN=s3cret", "WEBB_NOTIFY_TEAM=https://hooks.slack.com/services/T0/B0/s3cret", "WEBB_NOTIFY_ON_CALL=ntfy://ntfy.sh/s3cret"})
	if err != nil {
		t.Fatal(err)
	}
	list, err := named.Read([]string{"team", " on_call ", "https://example.com/hook#" + signed})
	if err != nil || len(list) != 3 {
		t.Fatalf("%v, %v", list, err)
	}
	for i, want := range []struct {
		kind, shown string
		program     bool
	}{{"slack", "team", false}, {"ntfy", "on_call", false}, {"webhook", "https://example.com/…", true}} {
		if d := list[i]; d.kind != want.kind || d.String() != want.shown || d.Program() != want.program {
			t.Errorf("number %d is %s %s, for a program %t; want %+v", i+1, d.kind, d, d.Program(), want)
		}
	}
	if all := named.All(); len(all) != 2 || all[0].String() != "on_call" || all[0].Kind() != "ntfy" || all[1].String() != "team" || all[1].Kind() != "slack" {
		t.Errorf("all are %v", all)
	}
	// Neither what was asked for, which may be a secret, nor any other variable.
	for _, text := range []string{"token", "s3cret_topic"} {
		if _, err := named.Read([]string{"team", text}); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "number 2") || !strings.Contains(err.Error(), "on_call, team") || strings.Contains(err.Error(), text) {
			t.Errorf("a name nobody gave: %v", err)
		}
	}
	if _, err := named.Read([]string{"team", "on_call", "team"}); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), "twice") {
		t.Errorf("a name given twice: %v", err)
	}
	if _, err := named.Read(slices.Repeat([]string{"team"}, MaxDestinations+1)); !failure.Is(err, failure.InvalidRequest) {
		t.Errorf("too many: %v", err)
	}
	for _, wrong := range []string{"WEBB_NOTIFY_TEAM=s3cret", "WEBB_NOTIFY_TEAM=", "WEBB_NOTIFY_TEAM=s3cret@example.com", "WEBB_NOTIFY_TEAM=slack://s3cret", "WEBB_NOTIFY_=https://example.com/s3cret", "WEBB_NOTIFY_Team=https://example.com/s3cret"} {
		name, _, _ := strings.Cut(wrong, "=")
		if _, err := FromEnvironment([]string{wrong}); !failure.Is(err, failure.InvalidRequest) || !strings.Contains(err.Error(), name) || strings.Contains(err.Error(), "s3cret") || strings.Contains(err.Error(), "a name the server has") {
			t.Errorf("%s: %v", wrong, err)
		}
	}
}

// What is still to be sent finds its destination again after a monitor was written anew.
func TestADestinationIsTheSameWithANewSecret(t *testing.T) {
	other := "whsec_" + strings.Repeat("QUJD", 8)
	groups := [][]string{
		{"https://example.com/hook#" + signed, "https://EXAMPLE.com:443/hook#" + other},
		{"https://example.com/other#" + signed},
		{"telegram://" + bot + "@-100123", "telegram://" + bot + "x@-100123"},
		{"telegram://" + bot + "@-100124"},
		{"ntfy://ntfy.sh/a", "ntfy://:tk_s3cret@ntfy.sh/a"},
		{"ntfy://ntfy.sh/b"},
		{"apprise://apprise.example.com/a", "apprise://me:s3cret@apprise.example.com:443/a"},
		{"apprise://apprise.example.com/a?tag=desk"},
		{"apprise://apprise.example.com"},
		{"gotify://gotify.example.com/a"},
		{"gotify://gotify.example.com/b"},
		{"smtps://a@b.c:one1@d.e/?to=a@b.c", "smtps://a@b.c:two2@d.e/?to=a@b.c"},
		{"smtps://a@b.c:one1@d.e/?to=b@b.c"},
	}
	seen := map[string]int{}
	for i, group := range groups {
		for _, text := range group {
			id := at(t, text).ID()
			if before, ok := seen[id]; ok && before != i || !ok && text != group[0] || strings.Contains(text, id) {
				t.Errorf("%s has the ID %s", text, id)
			}
			seen[id] = i
		}
	}
	a, _ := FromEnvironment([]string{"WEBB_NOTIFY_TEAM=ntfy://ntfy.sh/a"})
	b, _ := FromEnvironment([]string{"WEBB_NOTIFY_TEAM=https://hooks.slack.com/services/T0/B0/s3cret", "WEBB_NOTIFY_OPS=ntfy://ntfy.sh/a"})
	if a["team"].ID() != b["team"].ID() {
		t.Errorf("a name is another destination with another address")
	}
	if a["team"].ID() == b["ops"].ID() || a["team"].ID() == at(t, "ntfy://ntfy.sh/a").ID() {
		t.Errorf("two destinations are one because they lead to one address")
	}
}
