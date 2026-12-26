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
3. A page that differs is read a second time once the others were read, and counts as changed only if both reads agree ([ADR 0008](../adr/0008-a-change-is-confirmed.md)).
4. What changed is stored, in order, and sent.

| Status | Meaning |
|---|---|
| `same` | The page says what it said |
| `changed` | It says something else, and a second read agrees |
| `new` | The monitor did not hold the page |
| `removed` | The page is gone: `not_found` on two checks in a row |
| `error` | The page could not be read. What the monitor holds stays |

- **From the beginning:** the pages of a monitor's first check are `new`, and nobody is told of them. Neither is anybody of a page that is added to a list.
- **A page that loads in parts** is asked for with `wait_for`, which names an element it must hold. Without that element it is an `error` and never a change.
- **After failures:** a page that could not be read three times in a row is told of, once, and again when it can be read. From then on its checks [move apart](#schedules). So it is with a site whose start page cannot be read, the pages below it standing as they are.
- A check that is still running when the next is due takes its place.

### Of a site

- **A page that the crawl no longer finds** is read by its address: it may be gone, or only no longer be linked. It stays among the monitor's pages for as long as it is there.
- A page that leads to another one the site has is `removed`.
- A page that was removed and comes back is `new`.
- **The `limit`** is on the pages of a check. When a site has more, the check says how many it left out, and since webb cannot tell a new page from one that was left out before, nobody is told of new ones. The limit is to be raised then, or the sitemap to be watched by its [entries](extraction.md#entries).
- A broken link is listed as an `error`, and nobody is told of it.

## What is compared

- **Markdown**, by default: the content as the options of the page select it, line by line. White space, tracking parameters in links, and the order of attributes do not count.
- **Fields**, when there are rules for them: each [value](extraction.md#fields) on its own, so a price is compared as a price and nothing around it matters.
- **Entries**, when there is a rule for them: the [keys](extraction.md#entries) of a list, such as posts, releases or a sitemap's addresses. A change is an entry whose key the monitor has not held before, and it carries the new entries. One that leaves the list, or says something else under the same key, is no change.

A rule that finds nothing is an `error`, not a change.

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
- When the options that say how a page is read change, its next read is held without a change being told. When those change that say which pages belong to a site, the pages that no longer do are forgotten.
- For each destination the server keeps [the last change it was told of](notifications.md#what-is-still-to-be-told).
