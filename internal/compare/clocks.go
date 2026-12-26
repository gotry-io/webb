package compare

import (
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
}

// same says whether later, read so much later, is the moment m was. Pages round down or
// to the nearest unit, but time only goes one way.
func (m moment) same(later moment, passed time.Duration) bool {
	if (m.distance < 0) != (later.distance < 0) || later.distance > m.distance {
		return false
	}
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
		}
	}
	names := make([]string, 0, len(units))
	for name := range units {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int { return len(b) - len(a) }) // the longest first
	one := `(?:\d{1,3}|an?|one|une?|una|uno|uma?|eine[mr]?|een) ?(?:` + strings.Join(names, "|") + `)`
	some := `(` + one + `(?:,? (?:(?:and|und|et|y|e|en) )?` + one + `)*)`
	amount = regexp.MustCompile(`(?i)(\d+|\pL+?) ?(` + strings.Join(names, "|") + `)(?:\PL|$)`)
	past = regexp.MustCompile(`(?i)(?:vor|il y a|hace|há) ` + some + `|` + some + ` ?(?:ago|geleden|fa|atrás|前|전)|just now|yesterday`)
	coming = regexp.MustCompile(`(?i)(?:(?:ends|ending|expires|expiring|closes|closing|starts|starting|begins|endet) in|noch|剩余|剩餘|还剩|還剩|あと|残り) ?` + some + `|` + some + ` (?:left|remaining)`)
}

var amount, past, coming *regexp.Regexp

// What a line holds that may name a moment, in lower case: looking for it first is what
// keeps a page of 10 MB fast.
var pastMarks = []string{"ago", "vor ", "il y a", "hace ", "há ", " fa", "geleden", "atrás", "前", "전", "just now", "yesterday"}
var comingMarks = []string{" in ", "noch ", "剩", "あと", "残り", " left", " remaining"}

// clocked is the length of the longest line that clocks are looked for in.
const clocked = 10_000

// withoutClocks puts a mark in the place of what changes in a line by itself.
func withoutClocks(said string) (string, []moment) {
	if len(said) > clocked {
		return said, nil
	}
	lower := strings.ToLower(said)
	holds := func(marks []string) bool {
		return slices.ContainsFunc(marks, func(m string) bool { return strings.Contains(lower, m) })
	}
	if holds([]string{"©", "(c)", "copyright"}) {
		said = year.ReplaceAllString(said, "\x00")
	}
	var moments []moment
	if holds(pastMarks) {
		said, moments = momentsOf(said, past, -1)
	}
	if holds(comingMarks) {
		var more []moment
		said, more = momentsOf(said, coming, 1)
		moments = append(moments, more...)
	}
	return said, moments
}

var year = regexp.MustCompile(`\b(?:19|20)\d\d\b`)

func momentsOf(said string, named *regexp.Regexp, sign time.Duration) (string, []moment) {
	var moments []moment
	var out strings.Builder
	at := 0
	for _, m := range named.FindAllStringSubmatchIndex(said, -1) {
		before, _ := utf8.DecodeLastRuneInString(said[:m[0]])
		after, _ := utf8.DecodeRuneInString(said[m[1]:])
		first, _ := utf8.DecodeRuneInString(said[m[0]:])
		last, _ := utf8.DecodeLastRuneInString(said[:m[1]])
		// Only whole words count, and "12月5日前" is a date: before December 5.
		if joined(before, first) || joined(last, after) || before == '月' {
			continue
		}
		found := moment{unit: 5 * time.Minute} // just now
		switch {
		case m[2] >= 0:
			found = distance(said[m[2]:m[3]])
		case m[4] >= 0:
			found = distance(said[m[4]:m[5]])
		case strings.EqualFold(said[m[0]:m[1]], "yesterday"):
			found = moment{day, day}
		}
		found.distance *= sign
		if found.distance == 0 {
			found.distance = -1
		}
		moments = append(moments, found)
		out.WriteString(said[at:m[0]])
		out.WriteByte(0)
		at = m[1]
	}
	if at == 0 {
		return said, nil
	}
	return out.String() + said[at:], moments
}

// joined says whether two characters that stand together belong to one word.
func joined(a, b rune) bool { return kindOf(a) == 'w' && kindOf(b) == 'w' }

// distance adds up an amount such as "2 days, 3 hours".
func distance(text string) (m moment) {
	for _, part := range amount.FindAllStringSubmatch(text, -1) {
		n, err := strconv.Atoi(part[1])
		if err != nil {
			n = 1 // an hour
		}
		m.unit = units[strings.ToLower(part[2])]
		m.distance += time.Duration(n) * m.unit
	}
	return m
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
	told := false
	for _, word := range words(lower[at[1]:]) {
		first, _ := utf8.DecodeRuneInString(word)
		if !unicode.IsLetter(first) && !unicode.IsDigit(first) {
			continue
		}
		if _, isUnit := units[word]; !isUnit && !timeWords[word] && !timeForm.MatchString(word) {
			return "", false
		}
		told = true
	}
	return lower[:at[1]], told
}

// ownStamp takes the time out of the line that says when the page was last updated. A
// page has one such line; where several differ, they speak of what the page lists, and a
// new time there is news.
func ownStamp(lines []line, t table) {
	var found []int
	var begins string
	for i, l := range lines {
		words, ok := stamp(plain(l.text))
		if !ok {
			continue
		}
		if len(found) > 0 && plain(l.text) != plain(lines[found[0]].text) {
			return
		}
		found, begins = append(found, i), words
	}
	for _, i := range found {
		lines[i].key, lines[i].moments = t.number(begins+"\x00"), nil
	}
}

// sameMoments says whether two lines of one key name the same moments, now read so much
// later than held.
func sameMoments(held, now line, passed time.Duration) bool {
	return slices.EqualFunc(held.moments, now.moments, func(a, b moment) bool { return a.same(b, passed) }) || held.text == now.text
}
