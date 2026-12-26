package compare

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A counter is a line in which whole numbers grow and nothing else changes, such as
// "1,903 stars". A new number is a change, and one that comes by the hour is soon a message
// that nobody reads. So a line that was told for that alone often enough lately is told at
// most once a day.

// often is how many times a counter is told at once, within the time that is remembered.
const often = 3

var (
	// wholeNumber is one as counters write it: "1903", "1,903", "1.903" and "45.1k".
	wholeNumber = regexp.MustCompile(`^(?:(\d+)|(\d{1,3}(?:[.,]\d{3})+)|(\d+(?:[.,]\d+)?)([kKmM]))$`)
	// amount is in a line about money, or about a share of something. When these grow, it
	// matters.
	amount = regexp.MustCompile(`[\p{Sc}%％]|\d\s*(?:[元円원]|zł|Kč|kr\b)|\b(?:USD|EUR|GBP|JPY|CNY|RMB|KRW|INR|BRL|CAD|AUD|NZD|CHF|SEK|NOK|DKK|PLN|CZK|HUF|HKD|TWD|SGD|MXN|TRY|ZAR|RUB|UAH|ILS|AED|THB|VND|IDR|MYR|PHP)\b`)
	// target is where a link leads to.
	target = regexp.MustCompile(`\]\([^)]*\)`)
)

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
	if amount.MatchString(target.ReplaceAllString(now.text, "]")) || !sameMoments(held, now, j.passed) {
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
		if !ok || !also || after <= before {
			return false
		}
	}
	return len(differ) > 0
}

// counter is what one of the lines there now is known by, whatever its numbers are.
func (j *judge) counter(at int) uint64 {
	return digest(2, uncounted(context(j.now, at, j.now[at].said)))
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

// telling is what the last times a counter was told are remembered by, the latest as 1.
func telling(id uint64, n int) uint64 { return digest(id, "told "+strconv.Itoa(n)) }

// rests says whether a counter was told often lately, and less than a day ago.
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
