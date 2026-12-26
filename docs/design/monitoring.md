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
3. A page that differs is read a second time, and counts as changed only if both reads agree ([ADR 0008](../adr/0008-a-change-is-confirmed.md)).
4. What changed is stored, in order, and sent.

| Status | Meaning |
|---|---|
| `same` | The page says what it said |
| `changed` | It says something else, and a second read agrees |
| `new` | A crawl found a page it did not hold. Pages of the first check are `new` and are not sent |
| `removed` | The page is gone (`not_found`) on two checks in a row, or two crawls in a row did not find it |
| `error` | The page could not be read. What the monitor holds stays |

A check that is still running when the next is due takes its place, and the next one is listed as `skipped`.

## What is compared

- **Markdown**, by default: the content as the options of the page select it, line by line. White space, tracking parameters in links, and the order of attributes do not count.
- **Fields**, when there are rules for them: each [value](extraction.md#fields) on its own, so a price is compared as a price and nothing around it matters.
- **Entries**, when there is a rule for them: the [keys](extraction.md#entries) of a list, such as posts, releases or a sitemap's addresses. A change is an entry whose key the monitor has not held before, and it carries the new entries. One that leaves the list, or says something else under the same key, is no change.

A rule that finds nothing is an `error`, not a change.

Changing a monitor's options is not a change of its pages. Pages are compared from the next read on.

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

- A monitor's checks do not overlap, and four monitors are checked at a time. Their pages are read under the same bounds as those of [crawls](crawling.md#on-a-server).
- A page that differs is read again once the check has gone through the others, or after twenty such pages, so that the two reads lie as far apart as they can without holding the check up.
- What a check finds is stored page by page, each change together with what is to be sent about it. A check that the server's end interrupted is made again at the next start, and finds only what it had not stored.
- A page of a site is missing when a crawl that was not cut short by its limit did not find it.
- When the options that say what is read of a page change, its next read is held without a change being told.
