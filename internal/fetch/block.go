package fetch

import (
	"bufio"
	"io"
	"maps"
	"net/netip"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/gotry-io/webb/internal/address"
	"github.com/gotry-io/webb/internal/failure"
)

// The hosts that a page in Chromium is kept from (docs/design/reading.md, Keeping hosts out).

const (
	byList   = "WEBB_BLOCK_" // begins the names of the variables that hold where lists are
	trackers = "trackers"    // the list that webb brings
	maxList  = 64 << 20      // bytes of a list
)

// tracking are the hosts of the list trackers, each with those below it: what measures a page's
// visitors, shows them advertisements, records its errors or offers a chat. A host is here when
// nothing that a page says comes from it. So there are none of consent platforms, which some
// pages wait for, none that tell a page which variant to show, and none of video players.
var tracking = hostsOf(`
	google-analytics.com analytics.google.com googletagmanager.com hotjar.com hotjar.io clarity.ms fullstory.com
	mouseflow.com crazyegg.com luckyorange.com heapanalytics.com heap-api.com mixpanel.com mxpnl.com segment.io
	cdn.segment.com api.amplitude.com api2.amplitude.com cdn.amplitude.com plausible.io matomo.cloud
	static.cloudflareinsights.com scorecardresearch.com quantserve.com chartbeat.com chartbeat.net parsely.com
	omtrdc.net demdex.net hm.baidu.com cnzz.com mc.yandex.ru hs-analytics.net
	nr-data.net js-agent.newrelic.com sentry.io sentry-cdn.com bugsnag.com datadoghq-browser-agent.com
	browser-intake-datadoghq.com browser-intake-datadoghq.eu
	doubleclick.net googlesyndication.com googleadservices.com adnxs.com criteo.com criteo.net taboola.com
	outbrain.com amazon-adsystem.com pubmatic.com rubiconproject.com openx.net casalemedia.com
	connect.facebook.net ads-twitter.com analytics.twitter.com analytics.tiktok.com snap.licdn.com
	px.ads.linkedin.com bat.bing.com pixel.wp.com
	widget.intercom.io js.intercomcdn.com js.driftt.com client.crisp.chat embed.tawk.to cdn.livechatinc.com
	static.zdassets.com js.usemessages.com js.qualified.com
`)

func hostsOf(text string) map[string]bool {
	all := map[string]bool{}
	for host := range strings.FieldsSeq(text) {
		all[host] = true
	}
	return all
}

// Lists are the lists of hosts that the environment names.
type Lists map[string]*List

// A List is a file with hosts. It is read when a page first asks for it, and again once it has
// changed: such lists are brought up to date every few days.
type List struct {
	variable, file string

	mu    sync.Mutex
	at    time.Time       // of the file when it was read
	hosts map[string]bool // and those below them, false for ones that may be asked all the same
}

// ListsFrom finds the lists of an environment, given as os.Environ gives it: WEBB_BLOCK_ADS
// holds the file of the one named ads.
func ListsFrom(environ []string) (Lists, error) {
	all := Lists{}
	for _, entry := range environ {
		variable, file, _ := strings.Cut(entry, "=")
		name, ok := strings.CutPrefix(variable, byList)
		if !ok {
			continue
		}
		if !variableName.MatchString(name) {
			return nil, failure.New(failure.InvalidRequest, "%s: a list's name has capital letters, digits and _ there, as in %sADS", variable, byList)
		}
		if name = strings.ToLower(name); name == trackers {
			return nil, failure.New(failure.InvalidRequest, "%s: %s is the name of webb's own list", variable, trackers)
		}
		if file == "" {
			return nil, failure.New(failure.InvalidRequest, "%s: this takes the file of a list", variable)
		}
		all[name] = &List{variable: variable, file: file}
	}
	return all, nil
}

// now is what the file holds.
func (l *List) now() (map[string]bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	failed := func(err error) error {
		return failure.New(failure.InvalidRequest, "block: the list that %s names cannot be read: %w", l.variable, err)
	}
	info, err := os.Stat(l.file)
	if err != nil {
		return nil, failed(err)
	}
	if l.hosts != nil && info.ModTime().Equal(l.at) {
		return l.hosts, nil
	}
	f, err := os.Open(l.file)
	if err != nil {
		return nil, failed(err)
	}
	defer f.Close()
	hosts, err := parseList(io.LimitReader(f, maxList))
	switch {
	case err != nil:
		return nil, failed(err)
	case info.Size() > maxList:
		return nil, failure.New(failure.InvalidRequest, "block: the list that %s names is larger than %d MB", l.variable, maxList>>20)
	case len(hosts) == 0:
		return nil, failure.New(failure.InvalidRequest, "block: the list that %s names is no list of hosts: it names no host, as ||ads.example.com^ or 0.0.0.0 ads.example.com does", l.variable)
	}
	l.hosts, l.at = hosts, info.ModTime()
	return hosts, nil
}

var hostName = regexp.MustCompile(`^([a-z0-9_-]+\.)+[a-z0-9-]*[a-z][a-z0-9-]*$`)

// IsHostName reports whether a text is the name of a host with a domain, in small letters.
func IsHostName(text string) bool { return len(text) < 254 && hostName.MatchString(text) }

// IsListName reports whether a text can be the name of a list, and is no host.
func IsListName(text string) bool { return proxyName.MatchString(text) }

// parseList takes the hosts from a list for advertisement blockers, from a hosts file, or from
// one with a host in each line. Rules about anything but a whole host are passed over: a part of
// an address cannot be seen from outside an https connection.
func parseList(r io.Reader) (map[string]bool, error) {
	hosts := map[string]bool{}
	lines := bufio.NewScanner(r)
	lines.Buffer(nil, 1<<20)
	for lines.Scan() {
		line, _, _ := strings.Cut(strings.ToLower(lines.Text()), " #")
		words := strings.Fields(line)
		if len(words) == 0 {
			continue
		}
		if ip, err := netip.ParseAddr(words[0]); err == nil && (ip.IsUnspecified() || ip.IsLoopback()) {
			for _, host := range words[1:] {
				if IsHostName(host) {
					hosts[host] = true
				}
			}
			continue
		}
		if len(words) > 1 {
			continue
		}
		rule, may := strings.CutPrefix(words[0], "@@")
		if host, ok := strings.CutPrefix(rule, "||"); ok {
			host, options, _ := strings.Cut(host, "^")
			switch options {
			case "", "$third-party", "$3p", "$all", "$important":
				if IsHostName(host) {
					hosts[host] = !may
				}
			}
		} else if !may && IsHostName(rule) {
			hosts[rule] = true
		}
	}
	return hosts, lines.Err()
}

// has reports whether a list keeps a host out: by the nearest name above it that is in the list.
func has(list map[string]bool, host string) bool {
	for {
		if out, ok := list[host]; ok {
			return out
		}
		_, above, ok := strings.Cut(host, ".")
		if !ok {
			return false
		}
		host = above
	}
}

// Out tells the hosts that a page is kept from, by the names that its options give of hosts
// and of lists, nil when there are none. A list is about other sites than the page's own.
func (c *Client) Out(block []string, page *url.URL) (func(host string) bool, error) {
	if len(block) == 0 {
		return nil, nil
	}
	named, own := map[string]bool{}, page.Hostname()
	var lists []map[string]bool
	for _, name := range block {
		name = strings.ToLower(name)
		switch list, ok := c.lists[name]; {
		case IsHostName(name):
			if named[name] = true; has(named, own) {
				return nil, failure.New(failure.InvalidRequest, "block: %s is the page's own host, or above it", name)
			}
		case name == trackers:
			lists = append(lists, tracking)
		case !ok:
			known := append(slices.Collect(maps.Keys(c.lists)), trackers)
			slices.Sort(known)
			return nil, failure.New(failure.InvalidRequest, "block: there is no list %s; it has %s, and another would stand as %s<NAME> in the environment", name, strings.Join(known, ", "), byList)
		default:
			hosts, err := list.now()
			if err != nil {
				return nil, err
			}
			lists = append(lists, hosts)
		}
	}
	site := address.Site(own)
	return func(host string) bool {
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		if has(named, host) {
			return true
		}
		return address.Site(host) != site && slices.ContainsFunc(lists, func(l map[string]bool) bool { return has(l, host) })
	}, nil
}
