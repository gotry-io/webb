package changedetection

import (
	"cmp"
	"regexp"
	"strconv"
	"strings"
)

// proxies are those that the watches of a backup choose, under the names that webb knows
// them by. What their addresses are is not looked at.
type proxies struct {
	names map[string]string // by what changedetection.io calls each
	alike map[string]int    // how many there are of each name
	all   []way
}

type way struct {
	name string
	was  string // which one it was, or empty for none
}

func newProxies() *proxies { return &proxies{names: map[string]string{}, alike: map[string]int{}} }

var (
	// Those of its settings, and not of its file, have a number before their name.
	numbered = regexp.MustCompile(`^ui-\d+(.)`)
	strange  = regexp.MustCompile(`[^a-z0-9_]+`)
)

// add gives a proxy a name.
func (p *proxies) add(id string) string {
	if name, ok := p.names[id]; ok {
		return name
	}
	to := way{was: "of " + quoted(numbered.ReplaceAllString(id, "$1"))}
	switch {
	case id == direct:
		to = way{name: "direct"}
	case strings.ContainsAny(id, ":/@"):
		to.was = "that a watch had in the place of a name" // which may hold a password
	default:
		to.name = strings.Trim(strange.ReplaceAllString(strings.ToLower(numbered.ReplaceAllString(id, "$1")), "_"), "_")
	}
	to.name = cmp.Or(to.name[:min(len(to.name), maxName)], "other")
	p.alike[to.name]++
	if n := p.alike[to.name]; n > 1 {
		to.name += "_" + strconv.Itoa(n)
	}
	p.names[id] = to.name
	p.all = append(p.all, to)
	return to.name
}

// direct is what changedetection.io has for no proxy.
const direct = "no-proxy"

// proxied reports whether the pages that choose no proxy have one all the same.
func (b *Backup) proxied() bool { return b.requests.set("proxy") && b.requests.text("proxy") != direct }

func (w way) variable() string { return "WEBB_PROXY_" + strings.ToUpper(w.name) }

// about says what to put behind each name.
func (p *proxies) about() (out []string) {
	for _, one := range p.all {
		if one.was == "" {
			out = append(out, one.variable()+": direct, for the pages that changedetection.io reads without a proxy.")
			continue
		}
		out = append(out, one.variable()+": http://…, https://… or socks5://…, the address "+one.was+".")
	}
	return out
}
