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

- `schedule` is a phrase such as `every 30m` or `daily at 9:00`, or a cron expression with five fields, in a `timezone`. The shortest interval is one minute.
- Checks due at the same moment are spread over the interval by the monitor's identity.
- After three failures in a row, a page's checks move apart, up to a day, and return to the schedule with the first success.

## Telling a program

- **Webhook:** one delivery for each change, and one for each check that ended. Those of a monitor arrive in order. One that is not answered with 2xx within 10 seconds is tried again with growing pauses for three days, and those after it wait. Each carries a signature: HMAC-SHA256 of the body with the monitor's secret.
- **Reading along:** all changes have a number that only grows. A program asks for those after the last it has seen, and misses none.

## Telling a person

Email, Slack, Telegram, Discord, ntfy or any webhook. A message holds the page, the time and the difference itself, shortened when long. One check sends one message, however many pages changed.

A monitor also says, once, that a page cannot be read any more, with the reason, and that it can be read again.

## History

What a page said is stored with each change, as the response the site served and as the content compared, for as long as the monitor's `keep_days` says. What the monitor compares with is always kept.

## On a server

- A monitor's checks do not overlap, and four monitors are checked at a time. Their pages are read under the same bounds as those of [crawls](crawling.md#on-a-server).
- A page that differs is read again once the check has gone through the others, or after twenty such pages, so that the two reads lie as far apart as they can without holding the check up.
- What a check finds is stored page by page, each change together with what is to be sent about it. A check that the server's end interrupted is made again at the next start, and finds only what it had not stored.
- A page of a site is missing when a crawl that was not cut short by its limit did not find it.
- When the options that say what is read of a page change, its next read is held without a change being told.
