package compare

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestPlain(t *testing.T) {
	for text, want := range map[string]string{
		"  Pro \t costs\u00a0 $20": "Pro costs $20",
		"Pro ":                     "Pro",
		"so\u00adft\u200b":         "soft",
		"12. Twelfth":              "1. Twelfth",
		"12.5 GB":                  "12.5 GB",
		"[Buy](https://example.com/buy?utm_source=home&plan=pro&gclid=1#now)": "[Buy](https://example.com/buy?plan=pro#now)",
		"[Buy](https://example.com/buy?fbclid=x)":                             "[Buy](https://example.com/buy)",
		"Is 1 = 1? Yes, a=b": "Is 1 = 1? Yes, a=b",
		"![A \\[b\\]](https://i0.example.com/a.png?w=1) ![](//i1.example.com/b.png)": "![A \\[b\\]](/a.png?w=1) ![](/b.png)",
		"[![](https://i0.example.com/a.png)](https://example.com/a.png)":             "[![](/a.png)](https://example.com/a.png)",
	} {
		if got := plain(text); got != want {
			t.Errorf("plain(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestWords(t *testing.T) {
	for text, want := range map[string]string{
		"Pro costs $1,299.50.": "Pro| |costs| |$|1,299.50|.",
		"v2.1, now":            "v2.1|,| |now",
		"每月 20元":               "每|月| |20|元",
		"at 16:42:21: 3":       "at| |16:42:21|:| |3",
		"naïve café":           "naïve| |café",
		"[A](https://e.org/a-b?x=A1.b-2&y[]=%203#c-d)": "[|A|]|(|https|:|/|/|e|.|org|/|a|-|b|?|x|=|A1.b-2|&|y|[|]|=|%203|#|c|-|d|)",
		"1+1=2.5 or-so? a=b-c":                         "1|+|1|=|2.5| |or|-|so|?| |a|=|b|-|c",
		"":                                             "",
	} {
		if got := strings.Join(words(text), "|"); got != want {
			t.Errorf("words(%q) = %s, want %s", text, got, want)
		}
	}
}

func FuzzLines(f *testing.F) {
	f.Add("# A\n\n- b  \n\t- c\n\n\n1. d?utm_a=1")
	f.Add("a\xff.\xfe1\r\n\u200b\n b,1,")
	f.Fuzz(func(t *testing.T, text string) {
		names := table{}
		once := names.lines(text)
		again := names.lines(join(once))
		if !slices.Equal(keys(once), keys(again)) {
			t.Fatalf("%q is taken apart into %q, and joined again into %q", text, join(once), join(again))
		}
		for _, l := range once {
			if got := strings.Join(words(l.text), ""); got != l.text {
				t.Fatalf("the words of %q are %q together", l.text, got)
			}
		}
	})
}

func TestMoments(t *testing.T) {
	hour := time.Hour
	for _, c := range []struct {
		was, is string
		passed  time.Duration
		same    bool
	}{
		{"Posted 3 hours ago by Ann", "Posted 5 hours ago by Ann", 2 * hour, true},
		{"Posted 3 hours ago by Ann", "Posted 5 hours ago by Bob", 2 * hour, false},
		{"Last incident: 94 days ago", "Last incident: 2 minutes ago", day, false},
		{"Last incident: 3 hours ago", "Last incident: 4 hours ago", 5 * day, false},
		{"59 minutes ago", "an hour ago", 10 * time.Minute, true},
		{"just now", "12 minutes ago", 10 * time.Minute, true},
		{"2 hours ago2hEurope", "4 hours ago4hEurope", 2 * hour, false},
		{"2 hours ago2h", "4 hours ago4h", 2 * hour, true},
		{"2 hours ago2h", "10 minutes ago10m", 2 * hour, false},
		{"2 hours ago3h", "2 hours ago4h", hour, false}, // not the same twice
		{"yesterday", "3 days ago", 2 * day, true},
		{"1 day, 23 hours ago", "2 days, 1 hour ago", 2 * hour, true},
		{"11 months ago", "1 year ago", 20 * day, true},
		{"2 months ago", "1 month ago", day, false},
		{"vor 3 Tagen", "vor einer Woche", 4 * day, true},
		{"il y a 2 heures", "il y a 3 heures", hour, true},
		{"hace 2 días", "hace 4 días", 2 * day, true},
		{"há 2 dias", "há 4 dias", 2 * day, true},
		{"2 giorni fa", "4 giorni fa", 2 * day, true},
		{"2 dagen geleden", "4 dagen geleden", 2 * day, true},
		{"发布于 3 小时前", "发布于 5 小时前", 2 * hour, true},
		{"3日前", "5日前", 2 * day, true},
		{"3시간 전", "5시간 전", 2 * hour, true},
		{"请于12月5日前提交", "请于12月7日前提交", 2 * day, false}, // by December 5
		{"Offer ends in 6 days", "Offer ends in 4 days", 2 * day, true},
		{"Offer ends in 2 days", "Offer ends in 6 days", 2 * day, false}, // it was extended
		{"Offer ends in 6 days", "Offer ends in 1 hour", 2 * day, false},
		{"noch 3 Tage", "noch 2 Tage", day, true},
		{"5 days left", "4 days left", day, true},
		{"还剩 5 天", "还剩 4 天", day, true},
		{"Ships in 5 days", "Ships in 3 days", 2 * day, false}, // a promise, not a clock
		{"08 days: 06 hrs: 53 min: 01 sec", "07 days: 08 hrs: 21 min: 47 sec", 22*hour + 31*time.Minute + 30*time.Second, true},
		{"08 days: 06 hrs: 53 min: 01 sec", "10 days: 08 hrs: 21 min: 47 sec", 22*hour + 31*time.Minute, false}, // it was extended
		{"Ends in 6 days 13:47:24", "Ends in 5 days 10:47:20", 27 * hour, true},
		{"Ends in 6 days 13:47:24", "Ends in 13:47:20", 6 * day, true},
		{"Ends in 6 days 13:47:24", "Ends in 9 days 13:47:24", day, false},
		{"Ends in 3 days, 12:30 PM", "Ends in 1 day, 12:30 PM", 2*day - 5*hour, true}, // a time of day
		{"vor 3 Tagen, 12:30:05", "vor 5 Tagen, 12:30:05", 2*day - 5*hour, true},
		{"**3 天 05:12:09**", "**2 天 23:12:15**", 6 * hour, true},
		{"- 2d 4h 13m", "- 1d 22h 12m", 6 * hour, true},
		{"2d 4h 13m", "2d 10h 13m", 6 * hour, true},               // how long something has been up
		{"4 hours 30 minutes", "3 hours 30 minutes", day, false},  // how long something takes
		{"4 hours 30 minutes", "5 hours 30 minutes", day, false},  //
		{"30 days", "23 days", 7 * day, false},                    // of a trial
		{"2 days 4 hours", "1 day 22 hours", 6 * hour, false},     // too coarse to tell
		{"5s 10s", "4s 9s", time.Second, false},                   // lengths to choose from
		{"Runs for 2h 13m", "Runs for 1h 13m", hour, false},       // words of its own say what it is
		{"vor 13:47:24", "vor 12:47:24", hour, false},             // o'clock
		{"Open from 13:47:24", "Open from 12:47:24", hour, false}, //
		{"Fifteen saws ago 3", "Fifteen saws ago 4", hour, false},
		{"© 2025 Example", "© 2026 Example", day, true},
		{"© 2020–2025, Example Inc.", "© 2020–2026, Example Inc.", day, true},
		{"Terms · Privacy · Copyright © 2025 Example", "Terms · Privacy · Copyright © 2026 Example", day, true},
		{"Copyright (c) 2025 Example", "Copyright (c) 2026 Example", day, true},
		{"© Example Inc. 2025. All rights reserved.", "© Example Inc. 2026. All rights reserved.", day, true},
		{"2025 © Example", "2026 © Example", day, true},
		{"(c) These prices hold until 31 December 2026", "(c) These prices hold until 31 December 2028", day, false},
		{"The copyright directive applies from 2026", "The copyright directive applies from 2028", day, false},
		{"© 2026 Example. Prices hold until 2026", "© 2026 Example. Prices hold until 2028", day, false},
		{"Founded 2025", "Founded 2026", day, false},
	} {
		names := table{}
		was, is := names.lines(c.was)[0], names.lines(c.is)[0]
		if got := was.key == is.key && sameMoments(was, is, c.passed); got != c.same {
			t.Errorf("%q and, %v later, %q: the same is %t, want %t (%v, %v)", c.was, c.passed, c.is, got, c.same, was.moments, is.moments)
		}
	}
}

func TestStamps(t *testing.T) {
	for _, line := range []string{
		"Last updated: December 19, 2026 05:35:01", "*Last updated on 19 Dec 2026*", "Updated 3 hours ago", "Last modified 2026-12-19T13:43:50Z",
		"Page generated at 13:43 CET", "Updated yesterday", "Zuletzt aktualisiert: 19. Dezember 2026", "Dernière mise à jour : 19 décembre 2026",
		"Última actualización: 19 de diciembre de 2026", "最近更新时间： 2026.12.19 13:43:50", "最終更新日：2026年12月19日", "마지막 업데이트: 2026년 12월 19일",
	} {
		if _, ok := stamp(plain(line)); !ok {
			t.Errorf("%q says only when the page was updated", line)
		}
	}
	for _, line := range []string{
		"Updated: 1.2", "Updated: 7", "Updated: 1.2.3", "Updated: 7 at 1:1 odds", "Updated 5 prices", "Last updated models: 3", "Updated", "Effective date: March 1, 2026", "Last updated December 19: Pro costs $25", "Update your browser by March 1, 2027",
	} {
		if _, ok := stamp(plain(line)); ok {
			t.Errorf("%q says more than when the page was updated", line)
		}
	}
	for _, line := range []string{"Updated: 19.12.2026", "Updated 2026.12.19", "Updated 20261219", "Aktualisiert: 19.12. 13:43", "Updated 5:35pm", "更新日：12月19日"} {
		if _, ok := stamp(plain(line)); !ok {
			t.Errorf("%q says when the page was updated", line)
		}
	}
	names := table{}
	one, two := names.lines("# Terms\n\nLast updated: December 1, 2026\n\nText"), names.lines("# Terms\n\nLast updated: December 9, 2026\n\nText")
	if ownStamps(names, one, two); !slices.Equal(keys(one), keys(two)) {
		t.Error("a page's own stamp makes a difference")
	}
	// The text of most pages stands together. What says when it was updated may stand beside it
	// twice, by two programs that do not say the same.
	text := strings.Repeat("\n\nWhat is agreed here holds for all who use the service, in every country.", 20)
	for name, page := range map[string]string{
		"both below the text":      "# Terms" + text + "\n\nLast updated on %s\n\nWas this page helpful?\n\nLast updated on %s\n\nNext: Privacy",
		"both above it":            "# Terms\n\nUpdated: %s\n\nLast updated: %s" + text,
		"the text between the two": "Feedback\n\n# Terms\n\nLast Updated: %s" + text + "\n\nLast updated: %s 11:50:05\n\nWas this page helpful to you?\n\n- [Privacy](https://example.com/privacy)",
	} {
		say := func(first, second string) []line { return names.lines(fmt.Sprintf(page, first, second)) }
		for _, days := range [][2]string{{"December 9, 2026", "December 1, 2026"}, {"December 2, 2026", "December 9, 2026"}, {"December 9, 2026", "December 9, 2026"}} {
			held, now := say("December 2, 2026", "December 1, 2026"), say(days[0], days[1])
			if ownStamps(names, held, now); !slices.Equal(keys(held), keys(now)) {
				t.Errorf("%s: %v makes a difference", name, days)
			}
		}
	}
	// What one text says of a stamp holds for the other: a line that both have is the same.
	held, now := names.lines("Terms\n\nUpdated December 1, 2026"), names.lines("Terms\n\nUpdated December 1, 2026\n\nPrivacy\n\nUpdated December 2, 2026")
	if ownStamps(names, held, now); held[1].key != now[1].key {
		t.Error("the same line has two keys")
	}
	one = names.lines("Terms\n\nUpdated December 1, 2026\n\nPrivacy\n\nUpdated December 2, 2026")
	two = names.lines("Terms\n\nUpdated December 1, 2026\n\nPrivacy\n\nUpdated December 9, 2026")
	if ownStamps(names, one, two); slices.Equal(keys(one), keys(two)) {
		t.Error("the stamp of one of the documents a page lists makes no difference")
	}
}
