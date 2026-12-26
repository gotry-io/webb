# Monitoring

A monitor repeats a scrape or a crawl on a schedule and tells what changed. It is what v2 describes as a [monitor](https://docs.firecrawl.dev/features/monitoring), with what follows made precise.

## A check

1. The monitor's targets are read: each of a page target's addresses, or the pages a crawl target finds.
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

A check that is still running when the next is due makes that one `skipped_overlap`.

## What is compared

- **Markdown**, by default: the content as `scrapeOptions` selects it, line by line. White space, tracking parameters in links, and the order of attributes do not count.
- **Fields**, when `formats` asks for them: each [value](extraction.md#fields) on its own, so a price is compared as a price and nothing around it matters.
- **Entries**, when `formats` asks for them: the [keys](extraction.md#entries) of a list, such as posts, releases or a sitemap's addresses. A change is an entry whose key the monitor has not held before, and it carries the new entries. One that leaves the list, or says something else under the same key, is no change.

A rule that finds nothing is an `error`, not a change.

Changing a monitor's options is not a change of its pages. Pages are compared from the next read on.

## Schedules

- `cron` with five fields, or `text` such as `every 30 minutes` or `daily at 9:00`, in a `timezone`. The shortest interval is one minute.
- Checks due at the same moment are spread over the interval by the monitor's identity.
- After three failures in a row, a page's checks move apart, up to a day, and return to the schedule with the first success.

## Telling a program

- **Webhook:** `monitor.page` for each change, and `monitor.check.completed`. Deliveries of a monitor arrive in order. One that is not answered with 2xx within 10 seconds is tried again with growing pauses for three days, and those after it wait. Each carries a signature: HMAC-SHA256 of the body with the monitor's secret.
- **Reading along:** all changes have a number that only grows. A program asks for those after the last it has seen, and misses none.

## Telling a person

Email, Slack, Telegram, Discord, ntfy or any webhook. A message holds the page, the time and the difference itself, shortened when long. One check sends one message, however many pages changed.

A monitor also says, once, that a page cannot be read any more, with the reason, and that it can be read again.

## History

What a page said is stored for each change, as the original response and as the content compared, for the monitor's `retentionDays`: 30 by default, or without end. The state a monitor compares with is always kept.
