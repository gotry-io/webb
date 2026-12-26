package changedetection

import (
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// names are those taken, in lower case, each with the highest number that was put behind it.
type names map[string]int

var foreign = regexp.MustCompile(`[^A-Za-z0-9._]+`)

const maxName = 60 // of the 100 characters a name may have, a number behind it aside

// named is a text as the name of a monitor.
func named(text string) string {
	name := strings.ToLower(strings.Trim(foreign.ReplaceAllString(text, "-"), "-._"))
	return strings.TrimRight(name[:min(len(name), maxName)], "-._")
}

// legible reports whether half of a text and more is in letters a name may have.
func legible(text string) bool {
	kept, all := 0, 0
	for _, r := range text {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
			kept++
			all++
		case r > ' ':
			all++
		}
	}
	return kept > 1 && kept*2 >= all
}

// of is the name of a watch: from the title its user gave it, or else its address. The
// same watches in the same order have the same names.
func (n names) of(w *watch) string {
	name := ""
	if title := w.text("title"); legible(title) {
		name = named(title)
	} else {
		name = ofAddress(w.text("url"))
	}
	if name == "" {
		name = "watch-" + named(w.id[:min(len(w.id), 8)])
	}
	free, i := name, max(n[name], 1)
	for n[free] > 0 {
		i++
		free = name + "-" + strconv.Itoa(i)
	}
	n[name], n[free] = i, max(n[free], 1)
	return free
}

// ofAddress is an address as a name: its host and its path. What may hold a secret is not
// in it.
func ofAddress(text string) string {
	if len(text) >= 7 && strings.EqualFold(text[:7], "source:") {
		text = text[7:]
	}
	u, err := url.Parse(text)
	if err != nil {
		return ""
	}
	return named(strings.TrimPrefix(u.Hostname(), "www.") + u.EscapedPath())
}
