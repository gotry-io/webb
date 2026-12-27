package notify

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"maps"
	"net"
	"net/mail"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
)

// The kinds of destinations.
const (
	webhook  = "webhook"
	slack    = "slack"
	discord  = "discord"
	telegram = "telegram"
	ntfy     = "ntfy"
	gotify   = "gotify"
	apprise  = "apprise" // a server that hands messages on to other services
	email    = "email"
)

const (
	// MaxDestinations is how many destinations a monitor or a crawl has at most.
	MaxDestinations = 20
	maxAddress      = 4096
	// hidden stands for what is not shown of an address.
	hidden = "…"
	// prefix begins the names of the variables that hold destinations.
	prefix = "WEBB_NOTIFY_"
)

// A Destination is where a monitor's changes are sent (docs/design/notifications.md,
// Destinations). However it is printed, it shows none of its secrets.
type Destination struct {
	kind  string
	name  string   // that the server's environment gives it, empty for an address
	shown string   // the address without its secrets, or the name it was given
	who   string   // what makes it the same one when its address changes
	hide  []string // its secrets, the longest first

	url   *url.URL      // where a request goes
	key   []byte        // what a webhook is signed with
	chat  string        // Telegram's
	topic string        // ntfy's
	token string        // Gotify's, of an application there
	tag   string        // which of an Apprise server's services are told, empty for those without one
	login *url.Userinfo // of ntfy, an Apprise server or the mail server, nil for none
	host  string        // the mail server's, and
	port  string        // its port
	tls   bool          // from the start of the connection
	from  *mail.Address // of an email
	to    []*mail.Address
}

// Program reports whether the destination is a webhook, for a program: it is sent one
// change at a time, in order. Any other is a person's, who gets one message a check.
func (d Destination) Program() bool { return d.kind == webhook }

// Kind is what it is: webhook, slack, discord, telegram, ntfy, gotify, apprise or email.
func (d Destination) Kind() string { return d.kind }

// Shows reports whether it can show a picture. Slack's webhooks and Gotify take none but by
// an address that anyone can open.
func (d Destination) Shows() bool { return d.kind != webhook && d.kind != slack && d.kind != gotify }

// at is the address that is asked, of a mail server only its host and port.
func (d Destination) at() *url.URL {
	if d.kind == email {
		return &url.URL{Host: net.JoinHostPort(d.host, d.port)}
	}
	return d.url
}

// ID tells the destination from every other, for as long as it is the same one: that of a
// name is the name's, whichever address is behind it, and that of an address stays when
// only its password, token or signing secret changes. It is for keeping, not for showing.
func (d Destination) ID() string {
	sum := sha256.Sum256([]byte(d.who))
	return hex.EncodeToString(sum[:16])
}

// String is the destination without its secrets: its name, or its address with "…" in
// their place.
func (d Destination) String() string { return d.shown }

// GoString is String, so that no way of printing shows more.
func (d Destination) GoString() string { return d.shown }

// MarshalText is String, for JSON and logs.
func (d Destination) MarshalText() ([]byte, error) { return []byte(d.shown), nil }

// Named are the destinations the server's environment holds, by name.
type Named map[string]Destination

// FromEnvironment reads the destinations of an environment, given as os.Environ gives
// it: WEBB_NOTIFY_TEAM holds the address of the one named team.
func FromEnvironment(environ []string) (Named, error) {
	named := Named{}
	for _, entry := range environ {
		variable, text, _ := strings.Cut(entry, "=")
		name, ok := strings.CutPrefix(variable, prefix)
		if !ok {
			continue
		}
		if !variableName.MatchString(name) {
			return nil, wrong("%s: a destination's name has capital letters, digits and _ there, as in %sTEAM", variable, prefix)
		}
		d, err := parse(text)
		if err != nil {
			return nil, wrong("%s: %s", variable, err)
		}
		name = strings.ToLower(name)
		d.name, d.shown, d.who = name, name, name
		named[name] = d
	}
	return named, nil
}

// All are the destinations by name, in order.
func (n Named) All() []Destination {
	var out []Destination
	for _, name := range slices.Sorted(maps.Keys(n)) {
		out = append(out, n[name])
	}
	return out
}

var (
	variableName = regexp.MustCompile(`^[A-Z0-9_]+$`)
	plainName    = regexp.MustCompile(`^[a-z0-9_]+$`)
)

// Read reads a list of destinations, each a name or an address.
func (n Named) Read(list []string) ([]Destination, error) {
	if len(list) > MaxDestinations {
		return nil, wrong("notify holds %d destinations, and takes at most %d", len(list), MaxDestinations)
	}
	out := make([]Destination, 0, len(list))
	for i, text := range list {
		d, err := n.read(strings.TrimSpace(text))
		if err != nil {
			return nil, wrong("notify, number %d: %s", i+1, err)
		}
		if slices.ContainsFunc(out, func(o Destination) bool { return o.ID() == d.ID() }) {
			return nil, wrong("notify holds %s twice", d)
		}
		out = append(out, d)
	}
	return out, nil
}

// Shown is a destination as it was written, without what is secret in it.
func (n Named) Shown(text string) string {
	if to, err := n.Read([]string{text}); err == nil {
		return to[0].String()
	}
	if strings.Contains(text, ":") {
		return hidden
	}
	return text // a name, which is no secret
}

// Missing are the destinations that a list names and the server's environment
// holds no more. Nothing but their names is known of them.
func (n Named) Missing(list []string) (out []Destination) {
	for _, text := range list {
		if _, ok := n[text]; !ok && plainName.MatchString(text) {
			out = append(out, Destination{shown: text, who: text})
		}
	}
	return out
}

// Variable is the variable of the environment that holds the destination of a name.
func Variable(name string) string { return prefix + strings.ToUpper(name) }

func (n Named) read(text string) (Destination, error) {
	if !plainName.MatchString(text) {
		d, err := parse(text)
		if err != nil && err == errUnknown {
			err = errors.New("a destination is a name the server has, or an address; " + anyForm)
		}
		return d, err
	}
	if d, ok := n[text]; ok {
		return d, nil
	}
	// What was given may be a secret without its scheme, so it is not repeated.
	known := "none"
	if len(n) > 0 {
		known = strings.Join(slices.Sorted(maps.Keys(n)), ", ")
	}
	return Destination{}, errors.New("no destination has this name, which the server would find as " + prefix + "<NAME> in its environment; it has " + known)
}

func wrong(format string, args ...any) error {
	return failure.New(failure.InvalidRequest, format, args...)
}

// What each kind is written as. A mistake is answered with it, and never with a part of
// what was given.
const (
	anyForm = "an address begins with ntfy://, telegram://, gotify://, apprise://, smtps:// or smtp://, or with https:// for a program; those of Slack and Discord are given as these give them"

	webhookForm  = `the address of a program is written https://example.com/hook#whsec_…, where whsec_ and 24 to 64 random bytes in base64 are the secret its messages are signed with; "openssl rand -base64 32" makes some; people are reached another way, on a phone by ntfy://ntfy.sh/<topic>`
	slackForm    = "a Slack address is that of an incoming webhook, https://hooks.slack.com/services/…"
	discordForm  = "a Discord address is that of a webhook, https://discord.com/api/webhooks/…"
	telegramForm = "a Telegram chat is written telegram://<the bot's token>@<chat>, the chat as its number or as a public channel's name"
	ntfyForm     = "an ntfy topic is written ntfy://ntfy.sh/<topic>, or with a login ntfy://<user>:<password>@ntfy.example.com/<topic>"
	gotifyForm   = "an application of a Gotify server is written gotify://gotify.example.com/<token>, with its token; gotify+http:// is for a server without TLS"
	appriseForm  = "an Apprise server is written apprise://apprise.example.com/<key>, or with a tag and a login apprise://<user>:<password>@apprise.example.com/<key>?tag=<tag>; without a key it sends where its own environment says; apprise+http:// is for a server without TLS"
	emailForm    = "email is written smtps://<user>:<password>@smtp.example.com/?from=webb@example.com&to=me@example.com"
)

// errUnknown is the mistake of a text that begins as no address does.
var errUnknown = errors.New(anyForm)

// byScheme are the forms by how an address begins, those that no address has being guesses.
var byScheme = map[string]string{
	"http": webhookForm, "https": webhookForm, "slack": slackForm, "discord": discordForm, "telegram": telegramForm, "tgram": telegramForm,
	"ntfy": ntfyForm, "ntfy+http": ntfyForm, "ntfys": ntfyForm, "gotify": gotifyForm, "gotify+http": gotifyForm, "gotifys": gotifyForm,
	"apprise": appriseForm, "apprise+http": appriseForm, "apprises": appriseForm, "smtp": emailForm, "smtps": emailForm,
	"mailto": emailForm, "mailtos": emailForm,
}

// parse reads an address. Its mistakes show nothing of it.
func parse(text string) (Destination, error) {
	var none Destination
	text = strings.TrimSpace(text)
	if len(text) > maxAddress {
		return none, errors.New("the address is too long")
	}
	if strings.Contains(text, hidden) {
		return none, errors.New("this is an address as webb shows it, with … for its secrets; give the address itself, or a name")
	}
	u, err := url.Parse(text)
	if err != nil || u.Host == "" {
		u = &url.URL{} // whose scheme is none
	}
	switch u.Scheme {
	case "http", "https":
		return parseWeb(u)
	case "telegram":
		return parseTelegram(u)
	case "ntfy", "ntfy+http":
		return parseNtfy(u)
	case "gotify", "gotify+http":
		return parseGotify(u)
	case "apprise", "apprise+http":
		return parseApprise(u)
	case "smtp", "smtps":
		return parseEmail(u)
	}
	scheme, _, _ := strings.Cut(strings.ToLower(text), "://")
	if form := byScheme[scheme]; form != "" {
		return none, errors.New(form)
	}
	if _, err := mail.ParseAddress(strings.TrimPrefix(text, "mailto:")); err == nil {
		return none, errors.New(emailForm)
	}
	return none, errUnknown
}

// site is the address of a host alone, in the form requests name it by.
func site(scheme, host string) (*url.URL, bool) {
	u, err := address.Parse(scheme + "://" + host + "/")
	return u, err == nil
}

// hosted is where a service runs that its user may run: with TLS, unless the scheme ends in
// +http.
func hosted(u *url.URL) (*url.URL, bool) {
	if strings.HasSuffix(u.Scheme, "+http") {
		return site("http", u.Host)
	}
	return site("https", u.Host)
}

// secrets orders texts to hide, leaving out what is too short to be told from other text.
func secrets(texts ...string) []string {
	texts = slices.DeleteFunc(texts, func(s string) bool { return len(s) < 4 })
	slices.SortFunc(texts, func(a, b string) int { return len(b) - len(a) })
	return slices.Compact(texts)
}

// within are the parts of a web address that can hold a secret: its path and its query,
// whole and in pieces.
func within(u *url.URL) []string {
	pieces := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return strings.ContainsRune("/?&=", r) })
	}
	all := []string{u.EscapedPath(), u.Path, u.RawQuery}
	for _, s := range slices.Clone(all) {
		all = append(all, pieces(s)...)
	}
	return secrets(all...)
}

var (
	slackHosts   = []string{"hooks.slack.com", "hooks.slack-gov.com"}
	discordHosts = []string{"discord.com", "ptb.discord.com", "canary.discord.com", "discordapp.com"}
	discordPath  = regexp.MustCompile(`^/api(/v\d+)?/webhooks/\d+/[\w-]+$`)
)

func parseWeb(u *url.URL) (Destination, error) {
	var none Destination
	if u.User != nil {
		return none, errors.New("the address of a webhook holds a login, which webb does not send; what it sends is signed instead")
	}
	host, ok := site(u.Scheme, u.Host)
	if !ok {
		return none, errors.New(webhookForm)
	}
	fragment := u.Fragment
	u.Host, u.Fragment, u.RawFragment = host.Host, "", ""
	d := Destination{kind: webhook, url: u, who: u.String(), hide: within(u), shown: u.Scheme + "://" + u.Host + "/" + hidden}
	switch name := u.Hostname(); {
	case slices.Contains(slackHosts, name):
		if u.Scheme != "https" || !strings.HasPrefix(u.Path, "/services/") {
			return none, errors.New(slackForm)
		}
		d.kind = slack
	case slices.Contains(discordHosts, name):
		if u.Scheme != "https" || !discordPath.MatchString(u.Path) {
			return none, errors.New(discordForm)
		}
		d.kind = discord
	default:
		encoded, ok := strings.CutPrefix(fragment, "whsec_")
		key, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(encoded, "="))
		if !ok || err != nil || len(key) < 24 || len(key) > 64 {
			if name == "ntfy.sh" {
				return none, errors.New(ntfyForm)
			}
			return none, errors.New(webhookForm)
		}
		d.key, d.hide = key, secrets(append(d.hide, strings.TrimRight(encoded, "="))...)
	}
	return d, nil
}

var (
	botToken = regexp.MustCompile(`^\d+:[\w-]{20,}$`)
	chatName = regexp.MustCompile(`^(-?\d+|[A-Za-z]\w{3,31})$`)
)

func parseTelegram(u *url.URL) (Destination, error) {
	half, _ := u.User.Password()
	token := u.User.Username() + ":" + half
	if !botToken.MatchString(token) || !chatName.MatchString(u.Host) || strings.Trim(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
		return Destination{}, errors.New(telegramForm)
	}
	chat := u.Host
	if c := chat[0]; c != '-' && (c < '0' || c > '9') {
		chat = "@" + chat
	}
	return Destination{
		kind: telegram, chat: chat, who: "telegram://" + u.User.Username() + "@" + chat, hide: secrets(token, half),
		shown: "telegram://" + hidden + "@" + u.Host,
		url:   &url.URL{Scheme: "https", Host: "api.telegram.org", Path: "/bot" + token + "/sendMessage"},
	}, nil
}

var topicName = regexp.MustCompile(`^[\w-]{1,64}$`)

func parseNtfy(u *url.URL) (Destination, error) {
	host, ok := hosted(u)
	topic := strings.Trim(u.Path, "/")
	if !ok || !topicName.MatchString(topic) || u.RawQuery != "" || u.Fragment != "" {
		return Destination{}, errors.New(ntfyForm)
	}
	password, _ := u.User.Password()
	return Destination{
		kind: ntfy, url: host, topic: topic, login: u.User, who: "ntfy " + host.String() + topic, hide: secrets(topic, password),
		shown: u.Scheme + "://" + host.Host + "/" + hidden,
	}, nil
}

var (
	appToken = regexp.MustCompile(`^[\w.-]+$`)
	storeKey = regexp.MustCompile(`^[\w-]{0,128}$`)
)

func parseGotify(u *url.URL) (Destination, error) {
	host, ok := hosted(u)
	below, token := path.Split(u.Path) // it may stand below a path of its host
	if !ok || !appToken.MatchString(token) || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return Destination{}, errors.New(gotifyForm)
	}
	return Destination{
		kind: gotify, url: host.JoinPath(below, "message"), token: token, who: "gotify " + host.String() + u.Path, hide: secrets(token),
		shown: u.Scheme + "://" + host.Host + "/" + hidden,
	}, nil
}

func parseApprise(u *url.URL) (Destination, error) {
	host, ok := hosted(u)
	key := strings.TrimPrefix(u.Path, "/")
	query, err := url.ParseQuery(u.RawQuery)
	tag := query.Get("tag")
	query.Del("tag")
	if !ok || err != nil || !storeKey.MatchString(key) || tag != "" && key == "" || len(query) > 0 || u.Fragment != "" {
		return Destination{}, errors.New(appriseForm)
	}
	password, _ := u.User.Password()
	return Destination{
		kind: apprise, url: host.JoinPath("notify/" + key), tag: tag, login: u.User, who: "apprise " + host.String() + key + " " + tag, hide: secrets(key, password),
		shown: u.Scheme + "://" + host.Host + "/" + hidden,
	}, nil
}

func parseEmail(u *url.URL) (Destination, error) {
	var none Destination
	host, ok := site("https", u.Host)
	// A + stands for itself in an email address, and for a space in a query.
	query, err := url.ParseQuery(strings.ReplaceAll(u.RawQuery, "+", "%2B"))
	if !ok || err != nil || strings.Trim(u.Path, "/") != "" || u.Fragment != "" {
		return none, errors.New(emailForm)
	}
	for option := range query {
		if option != "from" && option != "to" {
			return none, errors.New("an address for email takes from and to and nothing else: " + emailForm)
		}
	}
	d := Destination{kind: email, host: host.Hostname(), port: u.Port(), tls: u.Scheme == "smtps", login: u.User}
	if d.port == "" {
		d.port = map[bool]string{true: "465", false: "587"}[d.tls]
	}
	if u.User != nil {
		password, _ := u.User.Password()
		if password == "" {
			return none, errors.New("the address holds a user name and no password: " + emailForm)
		}
		d.hide = secrets(password)
	}
	from := query.Get("from")
	if from == "" {
		from = u.User.Username()
	}
	if d.from, err = mail.ParseAddress(from); err != nil {
		return none, errors.New("there is no email address in from, nor as the user name: " + emailForm)
	}
	if d.to, err = mail.ParseAddressList(strings.Join(query["to"], ",")); err != nil {
		return none, errors.New("to holds no list of email addresses: " + emailForm)
	}
	var to []string
	for _, a := range d.to {
		to = append(to, a.Address)
	}
	d.who = "smtp://" + d.host + "/?to=" + strings.Join(to, ",")
	d.shown = u.Scheme + "://"
	if d.login != nil {
		d.shown += hidden + "@"
	}
	d.shown += strings.ToLower(u.Host) + "/?from=" + d.from.Address + "&to=" + strings.Join(to, ",")
	for _, text := range append(to, d.from.Address) {
		if !utf8.ValidString(text) || strings.ContainsFunc(text, func(r rune) bool { return r <= ' ' || r == 0x7f }) {
			return none, errors.New("an email address holds a character that none can hold")
		}
	}
	return d, nil
}
