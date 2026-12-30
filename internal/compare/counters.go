package compare

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// A counter is a line in which whole numbers grow and nothing else changes, such as
// "1,903 stars". A new number is a change, and one that comes by the hour is soon a message
// that nobody reads. The same goes for a line whose words stay and whose links lead to
// another address with each version of a site. So a line that was told for that alone
// often enough lately is told at most once a day.

// often is how many times such a line is told at once, within the time that is remembered.
const often = 3

// currencies are the codes of those that prices on the web are in.
const currencies = "USD|EUR|GBP|JPY|CNY|RMB|KRW|INR|BRL|CAD|AUD|NZD|CHF|SEK|NOK|DKK|PLN|CZK|HUF|HKD|TWD|SGD|MXN|TRY|ZAR|RUB|UAH|ILS|AED|THB|VND|IDR|MYR|PHP"

var (
	// wholeNumber is one as counters write it: "1903", "1,903", "1.903" and "45.1k".
	wholeNumber = regexp.MustCompile(`^(?:(\d+)|(\d{1,3}(?:[.,]\d{3})+)|(\d+(?:[.,]\d+)?)([kKmM]))$`)
	// money is in a line about it. When it grows, it matters.
	money = regexp.MustCompile(`\p{Sc}|\d\s*(?:[元円원]|zł|Kč|kr\b)|\b(?:` + currencies + `)\b`)
	// target is where a link leads to, or an address that is written out.
	target = regexp.MustCompile(`\]\([^)]*\)|https?://[^\s<>"]+`)
	// leadsTo is its address alone, without the title that may follow.
	leadsTo = regexp.MustCompile(`\]\([^)\s]*`)
)

// again says how a line differs from the one it took the place of, as counts or leads, when
// it is in a way that may go on like that, and what such a line is known by.
func (j *judge) again(held, now int) (id uint64, how state) {
	switch was, is := j.held[held], j.now[now]; {
	case j.grew(was, is):
		return digest(2, tight(uncounted(context(j.now, now, is.said)))), counts
	case readdressed(was, is):
		return digest(5, tight(unaddressed(context(j.now, now, is.said)))), leads
	}
	return 0, news
}

// readdressed says whether two lines have the same words, and lead to other addresses.
func readdressed(held, now line) bool {
	said := unaddressed(now.said)
	return held.said != now.said && tight(unaddressed(held.said)) == tight(said) && strings.ContainsFunc(said, func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r)
	})
}

// unaddressed is a text without the addresses of its links and pictures.
func unaddressed(text string) string { return leadsTo.ReplaceAllString(text, "](") }

// counted reads a whole number.
func counted(word string) (float64, bool) {
	m := wholeNumber.FindStringSubmatch(word)
	switch {
	case m == nil:
		return 0, false
	case m[3] == "":
		n, err := strconv.ParseFloat(strings.NewReplacer(",", "", ".", "").Replace(word), 64)
		return n, err == nil
	}
	n, err := strconv.ParseFloat(strings.Replace(m[3], ",", ".", 1), 64)
	return n * map[string]float64{"k": 1e3, "m": 1e6}[strings.ToLower(m[4])], err == nil
}

// grew says whether a line differs from the one it took the place of only in whole numbers
// that grew.
func (j *judge) grew(held, now line) bool {
	// A link that leads to the next number leads elsewhere.
	if !slices.Equal(target.FindAllString(held.said, -1), target.FindAllString(now.said, -1)) {
		return false
	}
	if money.MatchString(target.ReplaceAllString(now.text, "]")) || !sameMoments(held, now, j.passed) {
		return false
	}
	names := table{}
	was, is := words(held.said), words(now.said)
	differ := diff(names.words(was), names.words(is))
	for _, h := range differ {
		if h.a1-h.a0 != 1 || h.b1-h.b0 != 1 {
			return false
		}
		before, ok := counted(was[h.a0])
		after, also := counted(is[h.b0])
		if !ok || !also || after <= before || isShare(is, h.b0) {
			return false
		}
	}
	return len(differ) > 0
}

// isShare says whether the number at a place among the words of a line is a percentage, as
// in "20%", "20 %" and "%20".
func isShare(said []string, at int) bool {
	sign := func(word string) bool { return word == "%" || word == "％" }
	after := said[at+1:]
	if len(after) > 1 && strings.TrimSpace(after[0]) == "" {
		after = after[1:]
	}
	return len(after) > 0 && sign(after[0]) || at > 0 && sign(said[at-1])
}

// uncounted is a text with the same number in the place of each whole one.
func uncounted(text string) string {
	said := words(text)
	for i, w := range said {
		if _, ok := counted(w); ok {
			said[i] = "0"
		}
	}
	return strings.Join(said, "")
}

// telling is what the last times a line was told are remembered by, the latest as 1.
func telling(id uint64, n int) uint64 { return digest(id, "told "+strconv.Itoa(n)) }

// rests says whether a line was told often lately, and less than a day ago.
func (m *mind) rests(id uint64) bool {
	last, first := m.Seen[telling(id, 1)], m.Seen[telling(id, often)]
	return first != 0 && m.fresh(first) && m.fresh(last) && !m.stood(last)
}

func (m *mind) tells(id uint64) {
	if m.Seen[telling(id, 1)] == m.now {
		return // for another line that says the same
	}
	for n := often; n > 1; n-- {
		if at, ok := m.Seen[telling(id, n-1)]; ok {
			m.Seen[telling(id, n)] = at
		}
	}
	m.Seen[telling(id, 1)] = m.now
}
