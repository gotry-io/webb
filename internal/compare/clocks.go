package compare

import (
	"encoding/json/jsontext"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Some lines change by themselves as time goes by: "3 hours ago", "ends in 2 days", when
// the page was last updated, the year of a copyright. What is recognized here is taken
// out of a line's key and so makes no difference. The languages are those of most pages.
// What another one says is told as a change.

// A moment is a point in time a line names by its distance from now. Two lines that name
// the same moment say the same; an incident "2 minutes ago" is another one than that of
// "94 days ago".
type moment struct {
	distance time.Duration // negative for the past
	unit     time.Duration // the smallest one it is told in
	alone    bool          // no word says whether it is past or to come
}

// same says whether later, read so much later, is the moment m was. Pages round down or
// to the nearest unit, but time only goes one way.
func (m moment) same(later moment, passed time.Duration) bool {
	if m.alone && later.alone {
		m.alone = false
		since, laterSince := m, later
		since.distance, laterSince.distance = -m.distance, -later.distance
		return m.same(later, passed) || since.same(laterSince, passed)
	}
	if (m.distance < 0) != (later.distance < 0) || later.distance > m.distance {
		return false
	}
	// A page may have been written some seconds before it is said to be read.
	m.unit, later.unit = max(m.unit, time.Minute), max(later.unit, time.Minute)
	from, to := m.about()
	laterFrom, laterTo := later.about()
	return from-passed < laterTo && laterFrom < to-passed
}

func (m moment) about() (from, to time.Duration) {
	if m.distance < 0 {
		return m.distance - m.unit, m.distance + m.unit/2
	}
	return m.distance - m.unit/2, m.distance + m.unit
}

const day = 24 * time.Hour

// units are the names of units of time in English, German, French, Spanish, Portuguese,
// Italian, Dutch, Chinese, Japanese and Korean.
var units = map[string]time.Duration{}

// longestUnit is the length of the longest of these names.
var longestUnit int

func init() {
	for unit, names := range map[time.Duration]string{
		time.Second: "s sec secs second seconds sekunde sekunden seconde secondes segundo segundos secondo secondi seconden 秒 秒钟 秒鐘 초",
		time.Minute: "m min mins minute minutes minuten minuto minutos minuti minuut 分 分钟 分鐘 분",
		time.Hour:   "h hr hrs hour hours stunde stunden std heure heures hora horas ora ore uur 小时 小時 時間 시간",
		day:         "d day days tag tage tagen jour jours día días dia dias giorno giorni dag dagen 天 日 일",
		7 * day:     "w wk wks week weeks woche wochen semaine semaines semana semanas settimana settimane weken 周 週 週間 주",
		30 * day:    "mo mos month months monat monate monaten mois mes meses mês mese mesi maand maanden 个月 個月 か月 ヶ月 カ月 ヵ月 개월",
		365 * day:   "y yr yrs year years jahr jahre jahren an ans année années año años ano anos anno anni jaar 年 년",
	} {
		for name := range strings.FieldsSeq(names) {
			units[name] = unit
			longestUnit = max(longestUnit, len(name))
		}
	}
}

// What stands around an amount of time that names a moment, in lower case.
var (
	one          = []string{"a", "an", "one", "un", "une", "una", "uno", "um", "uma", "eine", "einem", "einer", "een"}
	beforePast   = []string{"vor", "il y a", "hace", "há"}
	afterPast    = []string{"ago", "geleden", "fa", "atrás", "前", "전"}
	beforeComing = []string{"ends in", "ending in", "expires in", "expiring in", "closes in", "closing in", "starts in", "starting in", "begins in", "endet in", "noch", "剩余", "剩餘", "还剩", "還剩", "あと", "残り"}
	afterComing  = []string{"left", "remaining"}
	between      = []string{", and ", ", ", ": ", " : ", ":", " and ", " und ", " et ", " y ", " e ", " en ", " ", ""}
	inWords      = map[string]moment{"just now": {distance: -1, unit: 5 * time.Minute}, "yesterday": {distance: -day, unit: day}}
)

// clocked is the length of the longest line that clocks are looked for in.
const clocked = 10_000

// notice is a copyright's with its years: "© 2020–2026", "2026 ©", "Copyright (c) 2026",
// "© Example Inc. 2026". The sign is there for nothing else, and the
// word and "(c)" are, so the years have to stand right behind these.
var notice = regexp.MustCompile(`(?i)(?:(?:©[^\pN\n]{0,80}?|copyright[\s:,]*(?:©|\(c\))?[\s:,]*)` + years + `|` + years + `\s*©)`)

const years = `\b(?:19|20)\d\d\b(?:\s*[-–—,]\s*(?:19|20)\d\d\b)*`

var yearly = regexp.MustCompile(years)

// withoutClocks puts a mark in the place of what changes in a line by itself.
func withoutClocks(said string) (string, []moment) {
	if len(said) > clocked {
		return said, nil
	}
	lower := strings.ToLower(said)
	if strings.Contains(lower, "©") || strings.Contains(lower, "copyright") {
		said = notice.ReplaceAllStringFunc(said, func(n string) string { return yearly.ReplaceAllString(n, "\x00") })
		lower = strings.ToLower(said)
	}
	var found []moment
	var out strings.Builder
	written := 0
	put := func(from, to int, m moment) {
		out.WriteString(lower[written:from])
		out.WriteByte(0)
		found, written = append(found, m), to
	}
	for at := 0; at < len(lower); at++ {
		// An amount begins with a figure or with "a" or "one", and what else names a moment
		// with "j" or "y". Looking at nothing else keeps a page of 10 MB fast.
		if c := lower[at]; c < '0' || c > '9' && c != 'a' && c != 'o' && c != 'u' && c != 'e' && c != 'j' && c != 'y' || !starts(lower, at) {
			continue
		}
		// A clock behind an amount runs down with it. Behind one that is past it is a time of day.
		if a, end, ok := amountAt(lower, at, true); ok {
			from, to, sign := momentAround(lower, at, end, a)
			if sign <= 0 && a.clock {
				if a, end, ok = amountAt(lower, at, false); ok {
					from, to, sign = momentAround(lower, at, end, a)
				} else {
					sign = 0
				}
			}
			switch {
			case sign != 0 && from >= written:
				a.distance *= sign
				put(from, to, a.moment)
				end = to
			case sign == 0 && !strings.ContainsFunc(lower[:at], says):
				if b, all, _ := amountAt(lower, at, true); b.exact() && !strings.ContainsFunc(lower[all:], says) {
					b.alone = true
					put(at, all, b.moment)
					end = all
				}
			}
			at = max(at, end-1)
			continue
		}
		for name, m := range inWords {
			if strings.HasPrefix(lower[at:], name) && ends(lower, at+len(name)) {
				put(at, at+len(name), m)
				at += len(name) - 1
				break
			}
		}
	}
	if len(found) == 0 {
		return said, nil
	}
	return out.String() + lower[written:], found
}

// starts and ends say whether a word may begin at a place in a text, and end there.
func starts(text string, at int) bool {
	before, _ := utf8.DecodeLastRuneInString(text[:at])
	first, _ := utf8.DecodeRuneInString(text[at:])
	return at == 0 || kindOf(first) != ' ' && !(kindOf(before) == 'w' && kindOf(first) == 'w')
}

func ends(text string, at int) bool {
	last, _ := utf8.DecodeLastRuneInString(text[:at])
	after, _ := utf8.DecodeRuneInString(text[at:])
	return at == len(text) || !(kindOf(last) == 'w' && kindOf(after) == 'w')
}

func says(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// An amount is one of time, in one unit or several.
type amount struct {
	moment
	units int  // in how many
	falls bool // each is smaller than the one before
	clock bool // it ends in one, such as 05:12:09
}

// exact says whether an amount is told so exactly that another one can be known for the same
// moment by itself, whatever it is of: how long something takes does not grow or fall by the
// minute as time goes by.
func (a amount) exact() bool { return a.falls && a.units > 1 && a.unit <= time.Minute }

// clock is what is left of the last day, in hours, minutes and seconds.
var clock = regexp.MustCompile(`^(\d{1,2}):([0-5]\d):([0-5]\d)(?:[^\d:]|$)`)

// amountAt reads an amount such as "2 days, 3 hours" at a place in a text, and with clocks
// also "2 days 05:12:09" and "05:12:09".
func amountAt(text string, at int, clocks bool) (m amount, end int, ok bool) {
	m.falls = true
	for {
		if c := clock.FindStringSubmatch(text[at:min(len(text), at+9)]); clocks && c != nil {
			for i, unit := range []time.Duration{time.Hour, time.Minute, time.Second} {
				n, _ := strconv.Atoi(c[i+1])
				m.distance += time.Duration(n) * unit
			}
			m.unit, m.units, m.clock = time.Second, m.units+3, true
			return m, at + len(c[1]) + len(":00:00"), true
		}
		n, next := numberAt(text, at)
		if n < 0 {
			return m, end, ok
		}
		next += len(text[next:]) - len(strings.TrimPrefix(text[next:], " "))
		size := 0
		for try := min(longestUnit, len(text)-next); try > 0 && size == 0; try-- {
			if unit, is := units[text[next:next+try]]; is && ends(text, next+try) || is && text[next+try-1] >= utf8.RuneSelf {
				size = try
				m.falls = m.falls && (m.units == 0 || unit < m.unit)
				m.unit, m.units = unit, m.units+1
			}
		}
		if size == 0 {
			return m, end, ok
		}
		m.distance += time.Duration(n) * m.unit
		end, ok = next+size, true
		for _, b := range between {
			if strings.HasPrefix(text[end:], b) {
				if n, _ := numberAt(text, end+len(b)); n >= 0 {
					at = end + len(b)
					break
				}
			}
		}
		if at < end {
			return m, end, ok
		}
	}
}

// numberAt reads a number of up to three digits, or "a", at a place in a text.
func numberAt(text string, at int) (n, end int) {
	for end = at; end < len(text) && text[end] >= '0' && text[end] <= '9'; end++ {
		n = n*10 + int(text[end]-'0')
		if end-at == 3 {
			return -1, 0
		}
	}
	if end > at {
		return n, end
	}
	for _, w := range one {
		if strings.HasPrefix(text[at:], w+" ") {
			return 1, at + len(w)
		}
	}
	return -1, 0
}

// momentAround finds what makes a moment of the amount at a place in a text, and whether
// it is past (-1) or to come (1). "12月5日前" is none, but means before December 5.
func momentAround(text string, from, to int, m amount) (int, int, time.Duration) {
	before, after := strings.TrimSuffix(text[:from], " "), strings.TrimPrefix(text[to:], " ")
	if strings.HasSuffix(before, "月") {
		return 0, 0, 0
	}
	for _, side := range []struct {
		before, after []string
		sign          time.Duration
	}{{beforePast, afterPast, -1}, {beforeComing, afterComing, 1}} {
		for _, w := range side.before {
			if strings.HasSuffix(before, w) && starts(text, len(before)-len(w)) {
				return len(before) - len(w), to, side.sign
			}
		}
		for _, w := range side.after {
			if !strings.HasPrefix(after, w) {
				continue
			}
			end := len(text) - len(after) + len(w)
			// "2 hours ago2h" says it to those who hear the page and to those who see it.
			if again, short, ok := amountAt(text, end, false); ok && again == m {
				end = short
			}
			if ends(text, end) {
				return from, end, side.sign
			}
		}
	}
	return 0, 0, 0
}

// updated begins a line that says when its page was last updated.
var updated = regexp.MustCompile(`(?i)^[^\pL\pN]*(last (?:updated|modified)|last update|updated|page (?:updated|generated)|generated|(?:zuletzt |letzte )?aktualisier(?:t|ung)|(?:dernière )?mise à jour|mis à jour|(?:última )?actualización|actualizado|(?:última )?atualização|atualizado|(?:ultimo )?aggiornamento|aggiornato|(?:laatst )?bijgewerkt|(?:最后|最近|上次|最後)?更新(?:时间|時間|日期|日時|日)?|最終更新日?時?|(?:마지막|최종|최근) (?:업데이트|수정일?))`)

// updateMarks are parts of what updated matches, in lower case.
var updateMarks = []string{"update", "modified", "generated", "aktualisier", "à jour", "actualiza", "atualiza", "aggiorna", "bijgewerkt", "更新", "업데이트", "수정"}

// timeWords are the words a date or a time is written with, besides units.
var timeWords = map[string]bool{}

func init() {
	for word := range strings.FieldsSeq(`
		january february march april may june july august september october november december
		jan feb mar apr jun jul aug sep sept oct nov dec
		januar februar märz mai juni juli oktober dezember jän mär okt dez
		janvier février mars avril juin juillet août septembre octobre novembre décembre
		enero febrero marzo abril mayo junio julio agosto septiembre octubre noviembre diciembre
		janeiro fevereiro março maio junho julho setembro outubro novembro dezembro
		gennaio febbraio aprile maggio giugno luglio settembre ottobre dicembre
		januari februari maart mei augustus
		monday tuesday wednesday thursday friday saturday sunday mon tue wed thu fri sat sun
		montag dienstag mittwoch donnerstag freitag samstag sonntag
		lundi mardi mercredi jeudi vendredi samedi dimanche
		lunes martes miércoles jueves viernes sábado domingo
		utc gmt cet cest eet eest wet west bst ist jst kst hkt sgt est edt cst cdt mst mdt pst pdt aest aedt msk
		am pm a p m z t at on of the de del le el um uhr à às las alle il op om h
		ago vor hace há fa geleden atrás just now today yesterday heute gestern aujourd hui hier hoy ayer hoje ontem oggi ieri vandaag gisteren
		年 月 日 时 時 分 秒 点 點 天 前 上 下 午 星 期 周 一 二 三 四 五 六 今 昨 年 월 일 시 분 초 오전 오후 전`) {
		timeWords[word] = true
	}
}

// fullDate is what says a date by itself. "1.2" and "1.2.3" are rather versions.
var fullDate = regexp.MustCompile(`^(?:\d{8}|\d{1,2}\.\d{1,2}\.\d{4}|\d{4}\.\d{1,2}\.\d{1,2}|\d\d\.\d\d\.\d\d|.*\pL.*)$`)

var timeForm = regexp.MustCompile(`^(?:\d{1,8}(?:st|nd|rd|th|t\d*|z|h\d*|am|pm|년|월|일|시|분|초)?|\d{1,4}(?:\.\d{1,4}){1,2})$`)

// stamp is what begins a line that says when its page was last updated and nothing else.
func stamp(said string) (string, bool) {
	if len(said) > 160 {
		return "", false
	}
	lower := strings.ToLower(said)
	if !slices.ContainsFunc(updateMarks, func(m string) bool { return strings.Contains(lower, m) }) {
		return "", false
	}
	at := updated.FindStringIndex(lower)
	if at == nil {
		return "", false
	}
	var told []string
	for _, word := range words(strings.ReplaceAll(lower[at[1]:], ":", " ")) {
		first, _ := utf8.DecodeRuneInString(word)
		if !unicode.IsLetter(first) && !unicode.IsDigit(first) {
			continue
		}
		if _, isUnit := units[word]; !isUnit && !timeWords[word] && !timeForm.MatchString(word) {
			return "", false
		}
		told = append(told, word)
	}
	return lower[:at[1]], len(told) > 1 || len(told) == 1 && fullDate.MatchString(told[0])
}

// ownStamps takes the time out of the lines that say when the page was last updated, in all
// of its texts or in none: a line has one key, whichever of them it is in.
func ownStamps(t table, texts ...[]line) {
	found := make([][]int, len(texts))
	for i, lines := range texts {
		var own bool
		if found[i], own = stamps(lines); !own {
			return
		}
	}
	for i, lines := range texts {
		for _, at := range found[i] {
			l := &lines[at]
			begins, _ := stamp(plain(l.text))
			l.said, l.moments = begins+"\x00", nil
			l.key = t.number(tight(l.said))
		}
	}
}

// elsewhere is how much of a page's text, one part in so many, may stand apart from the rest
// that stands together.
const elsewhere = 10

// stamps finds the lines that say when something was last updated, and says whether that is
// the page. A page has one such line, or the same one again. Several that differ speak of what
// the page lists, and a new time there is news. But two may be the page's own, one of the text
// and one of what is around it: then the text stands together, above both, below both or
// between them, while each of two things in a list has its own.
func stamps(lines []line) (found []int, own bool) {
	differ := false
	for i, l := range lines {
		if _, ok := stamp(plain(l.text)); ok {
			found = append(found, i)
			differ = differ || plain(l.text) != plain(lines[found[0]].text)
		}
	}
	if !differ {
		return found, true
	}
	if len(found) != 2 || depthOf(lines[found[0]]) > 0 || depthOf(lines[found[1]]) > 0 {
		return found, false
	}
	all, most, part, at := 0, 0, 0, 0
	for i, l := range lines {
		if at < len(found) && i == found[at] {
			part, at = 0, at+1
			continue
		}
		n := letters(target.ReplaceAllString(l.said, "]"))
		all, part = all+n, part+n
		most = max(most, part)
	}
	return found, (all-most)*elsewhere <= all
}

// sameMoments says whether two lines of one key name the same moments, now read so much
// later than held.
func sameMoments(held, now line, passed time.Duration) bool {
	return slices.EqualFunc(held.moments, now.moments, func(a, b moment) bool { return a.same(b, passed) }) || held.text == now.text
}

// fewestAges is how many things have to be older by the days that have passed. A single "7 days"
// that is "14 days" a week later may be how long something takes.
const fewestAges = 3

// ages takes out of the stretches that differ the lines that say how old the things of a list
// are, in days and with no word that says so, as in "13d", where they grew by as many days as
// have passed. It gives their places in both texts.
func ages(held, now []line, hunks []hunk, passed time.Duration) (rest []hunk, aged [][2]int) {
	for _, h := range hunks {
		was, is := inDays(held[h.a0:h.a1]), inDays(now[h.b0:h.b1])
		if len(was) != len(is) {
			continue
		}
		for n, age := range was {
			grown := is[n].days - age.days
			if grown > 0 && (grown-passed).Abs() < day {
				aged = append(aged, [2]int{h.a0 + age.at, h.b0 + is[n].at})
			}
		}
	}
	if len(aged) < fewestAges {
		return hunks, nil
	}
	add := func(h hunk) {
		if h.a0 < h.a1 || h.b0 < h.b1 {
			rest = append(rest, h)
		}
	}
	next := aged
	for _, h := range hunks {
		for ; len(next) > 0 && next[0][0] < h.a1; next = next[1:] {
			i, k := next[0][0], next[0][1]
			add(hunk{h.a0, i, h.b0, k})
			h.a0, h.b0 = i+1, k+1
		}
		add(h)
	}
	return rest, aged
}

// An age is a line that is a number of days and nothing else.
type age struct {
	at   int
	days time.Duration
}

func inDays(lines []line) (out []age) {
	for i, l := range lines {
		from := strings.IndexFunc(l.said, unicode.IsDigit)
		if from < 0 || len(l.said) > 40 || strings.ContainsFunc(l.said[:from], says) {
			continue
		}
		lower := strings.ToLower(l.said)
		if a, end, ok := amountAt(lower, from, false); ok && a.units == 1 && a.unit == day && !strings.ContainsFunc(lower[end:], says) {
			out = append(out, age{i, a.distance})
		}
	}
	return out
}

// sameTime says whether two values are texts that name the same moments, and say the same
// of them in other words than before.
func sameTime(held, now jsontext.Value, passed time.Duration) bool {
	if held.Kind() != '"' || now.Kind() != '"' {
		return false
	}
	was, is := ValueText(held), ValueText(now)
	a, heldMoments := withoutClocks(was)
	b, nowMoments := withoutClocks(is)
	return was != is && a == b && len(heldMoments) > 0 &&
		sameMoments(line{text: was, moments: heldMoments}, line{text: is, moments: nowMoments}, passed)
}
