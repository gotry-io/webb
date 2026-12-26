package changedetection

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// destinations are the addresses of a backup under the names that stand for them.
type destinations struct {
	at    map[string]int // where each address is among all
	alike map[string]int // how many there are of each kind
	all   []destination
}

type destination struct {
	name    string
	kind    kind
	scheme  string   // of its address
	origins []string // where the address stood
}

// A kind is one of webb's destinations, or none.
type kind struct {
	name string // of the destination
	is   string // what belongs behind the name
}

var (
	webhook = kind{"webhook", "https://…#whsec_…, a program's address with the secret its messages are signed with; what is sent is webb's"}
	slack   = kind{"slack", "https://hooks.slack.com/services/…, the address of a Slack webhook"}
	discord = kind{"discord", "https://discord.com/api/webhooks/…, the address of a Discord webhook"}
	mail    = kind{"email", "smtps://user:password@smtp.example.com/?to=…, the mail server and who receives the message"}
	chat    = kind{"telegram", "telegram://token@chat, of the bot and the chat"}
	push    = kind{"ntfy", "ntfy://ntfy.sh/topic"}
	gotify  = kind{"gotify", "gotify://gotify.example.com/token, with the token of an application there"}
	apprise = kind{"apprise", "apprise://apprise.example.com/key, an Apprise server and the key it has for where to send"}
	// byApprise are the services that an Apprise server writes to in webb's place.
	byApprise = kind{"", "apprise://apprise.example.com/%[1]s, an Apprise server that has the old address under the key %[1]s"}
)

// kinds are those of the addresses that Apprise has, by their scheme.
var kinds = map[string]kind{
	"slack": slack, "discord": discord, "tgram": chat, "telegram": chat, "ntfy": push, "ntfys": push, "gotify": gotify, "gotifys": gotify, "apprise": apprise, "apprises": apprise, "mailto": mail, "mailtos": mail,
	"json": webhook, "jsons": webhook, "xml": webhook, "xmls": webhook, "form": webhook, "forms": webhook,
	"get": webhook, "gets": webhook, "post": webhook, "posts": webhook, "put": webhook, "puts": webhook, "delete": webhook, "deletes": webhook,
}

func newDestinations() *destinations {
	return &destinations{at: map[string]int{}, alike: map[string]int{}}
}

var (
	scheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9]{0,30}://`)
	native = regexp.MustCompile(`^(?i)https://(?:hooks\.(slack)\.com|(?:[a-z]+\.)?(discord)(?:app)?\.com)/`)
)

// add gives an address a name, and remembers where it stood.
func (t *destinations) add(address, origin string) string {
	if i, ok := t.at[address]; ok {
		if d := &t.all[i]; !slices.Contains(d.origins, origin) {
			d.origins = append(d.origins, origin)
		}
		return t.all[i].name
	}
	to := destination{origins: []string{origin}}
	if found := scheme.FindString(address); found != "" {
		to.scheme = strings.ToLower(strings.TrimSuffix(found, "://"))
	}
	to.kind = kinds[to.scheme]
	if found := native.FindStringSubmatch(address); found != nil {
		to.kind = kinds[strings.ToLower(found[1]+found[2])]
	}
	name := to.kind.name
	if name == "" && to.scheme != "" && to.scheme != "http" && to.scheme != "https" {
		to.kind, name = byApprise, to.scheme
	}
	name = cmp.Or(name, "other")
	t.alike[name]++
	to.name = name
	if n := t.alike[name]; n > 1 {
		to.name += "_" + strconv.Itoa(n)
	}
	t.at[address] = len(t.all)
	t.all = append(t.all, to)
	return to.name
}

// variable is what the server's environment calls a destination.
func (d *destination) variable() string { return "WEBB_NOTIFY_" + strings.ToUpper(d.name) }

func (t *destinations) names() []string {
	var out []string
	for i := range t.all {
		out = append(out, t.all[i].variable())
	}
	return out
}

// about says what to put behind each name.
func (t *destinations) about() []string {
	var out []string
	bridged := false
	for i := range t.all {
		d := &t.all[i]
		was := d.scheme + "://…"
		if d.scheme == "" {
			was = "an address without a kind"
		}
		from := strings.Join(d.origins[:min(3, len(d.origins))], ", ")
		if more := len(d.origins) - 3; more > 0 {
			from += fmt.Sprintf(" and %d more", more)
		}
		is := "webb has no such destination. Put another behind this name, or take it out of the monitors"
		switch d.kind {
		case kind{}:
		case byApprise:
			is, bridged = fmt.Sprintf(d.kind.is, d.name), true
		default:
			is = d.kind.is
		}
		out = append(out, fmt.Sprintf("%s: %s. It was %s, %s.", d.variable(), is, was, from))
	}
	if bridged {
		out = append(out, "An Apprise server is a program that you run beside webb, and that writes to the services changedetection.io did. It takes the old addresses as they are: https://github.com/gotry-io/webb/blob/main/docs/recipes/watching.md#to-any-other-service")
	}
	return out
}

// sends is how a group sends messages for its watches: add, replace or fallback, and empty
// or off when it sends none.
func sends(group options) string {
	if group.is("notification_muted", false) || len(group.list("notification_urls")) == 0 {
		return ""
	}
	mode, ok := group["notification_group_mode"].(string)
	if !ok {
		return "fallback" // as it was before there were others
	}
	return mode
}

func (d *draft) notify() {
	application := d.backup.application
	if application.is("all_muted", false) {
		return // said for all of them
	}
	if d.is("notification_muted", false) {
		d.say("notification_muted", "it tells nobody, and what it finds is in webb changes. For messages, write notify")
		return
	}
	add := func(o options, origin string) {
		for _, address := range o.list("notification_urls") {
			if name := d.to.add(address, origin); !slices.Contains(d.Notify, name) {
				d.Notify = append(d.Notify, name)
			}
		}
	}
	of := func(group options) string { return "of the group " + said(group.text("title")) }
	replaced, others := false, false
	for _, group := range d.groups {
		switch sends(group) {
		case "replace":
			replaced = true
			fallthrough
		case "add":
			others = true
			add(group, of(group))
		}
	}
	if replaced {
		return
	}
	if len(d.list("notification_urls")) > 0 {
		add(d.options, "of a watch")
		return
	}
	for _, group := range d.groups {
		if sends(group) == "fallback" {
			add(group, of(group))
			return
		}
	}
	if !others {
		add(application, "of the main settings")
	}
}
