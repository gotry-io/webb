# Monitoring

A monitor reads pages on a schedule and tells what changed. What it reads is asked for as in a [crawl](api.md#reading-many-pages), with the same options: `urls` for the pages named, or `url` for a site.

```json
{
  "name": "pricing",
  "urls": ["https://example.com/pricing"],
  "page": {"include": [".plans"]},
  "schedule": "every 30m"
}
```

## A check

1. The pages named are read, or those a crawl of the site finds.
2. Each page is compared with what the monitor holds of it.
3. A page that differs is read a second time once the others were read. It counts as changed only in what both reads say ([ADR 0008](../adr/0008-a-change-is-confirmed.md)).
4. What changed is stored, in order, and sent.

| Status | Meaning |
|---|---|
| `same` | The page says what it said, but for [what does not count](#what-does-not-count) |
| `changed` | It says something else, and a second read agrees |
| `new` | The monitor did not hold the page |
| `removed` | The page is gone: `not_found` on two checks in a row |
| `error` | The page could not be read. What the monitor holds stays |

- **From the beginning:** the pages of a monitor's first check are `new`, and nobody is told of them. Neither is anybody of a page that is added to a list.
- **A page that loads in parts** is asked for with `wait_for`, which names an element it must hold. Without that element it is an `error` and never a change.
- **After failures:** a page that could not be read three times in a row is told of, once, and again when it can be read. From then on its checks [move apart](#schedules). So it is with a site whose start page cannot be read, the pages below it standing as they are.
- **An outage of webb's own** is no failure of the pages. When a site does not answer, and no other one did in the last minute, webb connects to the last three others that answered. If none lets it in, the pages are an `error` that says so, and the failure does not count. This holds for up to a day after the last answer, and not for a server that has read only one site, which cannot tell.
- A check that is still running when the next is due takes its place.

### Of a site

- **A page that the crawl no longer finds** is read by its address: it may be gone, or only no longer be linked. It stays among the monitor's pages for as long as it is there.
- A page that leads to another one the site has is `removed`.
- A page that was removed and comes back is `new`.
- **The `limit`** is on the pages of a check. When a site has more, the check says how many it left out, and since webb cannot tell a new page from one that was left out before, nobody is told of new ones. The limit is to be raised then, or the sitemap to be watched by its [entries](extraction.md#entries).
- A broken link is listed as an `error`, and nobody is told of it.

## What is compared

- **Markdown**, by default: the content as the options of the page select it, line by line.
- **Fields**, when there are rules for them: each [value](extraction.md#fields) on its own, so a price is compared as a price and nothing around it matters.
- **Entries**, when there is a rule for them: the [keys](extraction.md#entries) of a list, such as posts, releases or a sitemap's addresses. A change is an entry whose key the monitor has not held before, and it carries the new entries. One that leaves the list, or says something else under the same key, is no change.

With rules, what they give is compared and nothing else, unless `formats` names `markdown` beside them. A monitor takes no other format: what a page looked like at a change is there as [the response itself](#history).

A rule that finds nothing is an `error`, not a change.

A page is compared with what it said when it was last told of, or read for the first time, and not with the last read. So a change that comes in small steps is not lost.

A page is read the same way on every check. One with scripts is read [both ways](reading.md#two-ways-to-read) each time, where a crawl would learn to leave Chromium out: what the scripts add would seem to go and to come back. When Chromium fails, the plain answer can still show that the page says the same. If it differs, the page is an `error`. For pages known to be whole without their scripts, `"browser": "never"` is faster.

### What does not count

A message about nothing teaches its reader to ignore the next one, and a change that is not told is worse still. So webb leaves out only what a general rule gives a reason for, and tells everything else. What it left out is listed with the page, under `set_aside`:

| `reason` | What differs |
|---|---|
| `unstable` | The two reads disagree about it: a counter, a test with variants, a block that did not load, a random choice. The page is taken to say what two of three say, the two reads and what is held |
| `waiting` | What is new here comes and goes: within 7 days the page has twice stopped saying it, or two reads each had something of their own in this place. It is told once it has stayed for a day, and `since` says from when |
| `order` | A line stands elsewhere and says the same there: below the same headings, in the same table or list |
| `clock` | The line names the same moment as before: "3 hours ago", and two hours later "5 hours ago" |

- **Order counts where it says something.** `$20` below another plan is a change. So is a short line that no longer follows the same words, an item of a numbered list in another place, and a line of code.
- **Clocks are read by the moment they name.** "Last incident: 2 minutes ago" after "94 days ago" is a new incident. Times to come are read in the same way, such as "ends in 2 days". The time in the one line that says when the page was updated does not count, nor the year of a copyright. webb knows such words in English, German, French, Spanish, Portuguese, Italian, Dutch, Chinese, Japanese and Korean, and tells the others as a change.
- **Not listed** are white space, characters that are not seen, the numbers of a list's items, and tracking parameters in links.
- **A number that grows slowly,** such as the stars of a repository, is a change, since both reads agree on it. `exclude` leaves it out, or [fields](extraction.md#fields) name what matters.

Of values, what comes and goes and what names the same moment is left out in the same way, and an entry that only one of the two reads has waits for the next check.

### The difference

```json
{
  "parts": [
    {
      "under": ["Pricing", "Pro"],
      "lines": [
        {"op": "removed", "text": "$20 a month", "words": [{"text": "$"}, {"text": "20", "changed": true}, {"text": " a month"}]},
        {"op": "added", "text": "$25 a month", "words": [{"text": "$"}, {"text": "25", "changed": true}, {"text": " a month"}]},
        {"op": "same", "text": "Unlimited projects"}
      ]
    }
  ],
  "added": 1,
  "removed": 1
}
```

- **`parts`** are the places in the Markdown that changed, with the headings they stand under and up to two lines around them. A line that took the place of one much like it comes right behind it, and `words` mark what differs.
- **`fields`** are the values that changed, with `name`, `old` and `new`. **`entries`** are the new ones, with `key` and `fields`.
- **`added` and `removed`** count the lines, all of them. A difference holds at most 300 lines and about 60 KB, and `cut` says how many changes it leaves out. A long line or value is shortened around what changed, with `…` and a `cut` of its own. The whole is in the page's content before and after.

People get the same as text, and `… and 12 more changes` at its end where it is shortened:

```text
Pricing > Pro
- $20 a month
+ $25 a month
  Unlimited projects
```

The difference is a shortest one (Myers, 1986), as `diff` shows it, found with a bound on the work, so that a page of 10 MB takes seconds at most. Where two texts have too little in common for that, a stretch is told as replaced whole: more than needed, and never less.

## Schedules

A `schedule` is written in one of these forms, and read in the monitor's `timezone`, a name such as `Europe/Berlin`. Without one it is in UTC. webb brings the names along, for machines that do not know them.

| Written | Due |
|---|---|
| `every 30m`, `every 2h`, `every 1h30m` | after each such interval, from a minute to 30 days (`720h`) |
| `daily at 9:00` | every day at this time, written from `0:00` to `23:59` |
| `weekdays at 9:00` | Monday to Friday |
| `mondays at 9:00`, and so for each day of the week | on this day |
| `0 9 1 * *` | as a cron expression says: minute, hour, day of the month, month, day of the week |

Anything else is refused, with the form that was probably meant.

- **Cron fields** hold `*`, numbers, ranges (`9-17`), steps (`*/15`, `9-17/2`) and lists of these with commas. Months and days of the week may be written as `jan` and `mon`, and Sunday is 0 or 7. When both the day of the month and the day of the week are given, either is enough, as POSIX has it. `31` leaves out the months that have none. An expression that never comes, such as 31 February, is refused.
- **When the clocks change,** a time that is skipped is due the moment they have moved on, and one that comes twice is due the first time. An expression for every hour (`*/15 * * * *`) goes by the time that passes instead: it is due in both of the hours that look the same, and nothing is made up for the one that is missing. So is `every`, always.
- **Spreading:** checks due at the same moment are moved apart by the monitor's identity, always by the same amount, so that a restart changes nothing. Those of `every 30m` are spread over the 30 minutes. A time of day is kept to the minute: `daily at 9:00` is due at some second of 9:00.
- **After failures:** from the third failure in a row on, a page's checks move apart: to twice the interval, then four times, and so on, up to a day. They stay at times of the schedule, and return to all of them with the first success.

The forms are few on purpose. When the clocks change, webb does what the `cron` of Linux systems does: a daily job that was skipped runs right after, and one whose time comes twice runs once. That is what a person means by "daily". Some libraries, such as the one Kubernetes uses, leave the skipped one out.

## Telling a program

- **Webhook:** one [signed](notifications.md#webhooks) delivery for each change. Those of a monitor arrive in order: one that is not answered with 2xx is tried again with [growing pauses](notifications.md#an-attempt) for three days, and those after it wait.
- **Reading along:** all changes have a number that only grows. A program asks for those after the last it has seen, and misses none.

## Telling a person

By email, Slack, Telegram, Discord or ntfy. One check sends one [message](notifications.md#messages), however many pages changed. It holds the pages, the time and the differences themselves, shortened when long.

A monitor also says, once, that a page cannot be read any more, with the reason, and that it can be read again.

[notifications.md](notifications.md) says how a destination is named and what each gets.

## History

What a page said is stored with each change, as the response the site served and as the content compared, for as long as the monitor's `keep_days` says. What the monitor compares with is always kept.

## On a server

- Ten monitors are checked at a time, and one never twice at once. Their pages are read under the same bound as those of [crawls](crawling.md#on-a-server).
- Second reads, and those of pages that were not found, are part of the check's crawl: they keep its spacing, its headers and what it knows of `robots.txt`.
- What a check finds is stored page by page, a page's state together with what changed. A check that the server's end interrupted is made again at the next start, and finds only what was not stored.
- When the options that say how a page is read change, or a browser is there that was not, its next read is held without a change being told. When those change that say which pages belong to a site, the pages that no longer do are forgotten.
- For each destination the server keeps [the last change it was told of](notifications.md#what-is-still-to-be-told).
