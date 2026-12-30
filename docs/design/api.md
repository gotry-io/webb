# The HTTP API

One API for everything webb does, designed for it ([ADR 0004](../adr/0004-one-api-of-its-own.md)). Requests and answers are JSON.

## Reaching it

`webb serve` listens on `127.0.0.1:9322`, which spells "webb" on a phone's keypad.

- With a token (`WEBB_TOKEN`, of at least 16 characters), every request but `GET /health` needs `Authorization: Bearer <token>`.
- The [feed](#a-feed) also takes HTTP Basic with a token of its own, `WEBB_FEED_TOKEN`, since [readers know no other login](notifications.md#its-login).
- Without `WEBB_TOKEN`, the server listens on loopback only and answers only requests whose `Host` is a loopback name, so that no web page can reach it through a name of its own.
- A request a browser sends for another site's page is refused, with a token or without.
- AI assistants ask at `/mcp`, under the same rules. That is a [protocol of its own](mcp.md#by-address) and no operation of this API.

## Operations

| Operation | Route |
|---|---|
| Read a page | `POST /v1/scrape` |
| List a site's addresses | `POST /v1/map` |
| Start a crawl | `POST /v1/crawls` |
| List the crawls | `GET /v1/crawls` |
| See how far a crawl is | `GET /v1/crawls/{id}` |
| Take its pages | `GET /v1/crawls/{id}/pages` |
| Cancel it | `POST /v1/crawls/{id}/cancel` |
| Write, see or delete a monitor | `PUT`, `GET` and `DELETE /v1/monitors/{name}` |
| List the monitors | `GET /v1/monitors` |
| Try a monitor without writing it | `POST /v1/monitors/{name}/try` |
| Check now, pause, resume | `POST /v1/monitors/{name}/check`, `/pause` and `/resume` |
| See what a monitor holds of its pages | `GET /v1/monitors/{name}/pages` |
| See its checks | `GET /v1/monitors/{name}/checks` |
| Take the changes, of all monitors or one | `GET /v1/changes` |
| Subscribe to them, of all monitors or one | `GET /v1/changes.atom` |
| Take one change whole | `GET /v1/changes/{id}`, `/v1/changes/{id}/original`, `/v1/changes/{id}/screenshots/{which}` |
| Give the server a login, see or delete it | `PUT`, `GET` and `DELETE /v1/sessions/{name}` |
| List the logins it holds | `GET /v1/sessions` |
| List the destinations monitors can name | `GET /v1/destinations` |
| Send one a test message | `POST /v1/destinations/{name}/test` |
| This API in [OpenAPI](openapi.md) | `GET /v1/openapi.json` |
| Health | `GET /health`, which says `{"status": "ok"}` while the server runs |

## Conventions

- Names are in `snake_case`, and options have the names they have on the [command line](cli.md#options): `include_paths` is `--include-paths`.
- An option that is left out has its default, and so has one that is `null`, as many clients write it for what they leave out. One that webb does not know, or that cannot work with the others, is refused by name, with the one that was probably meant: `page.formats` for a `formats` that stands beside `page`.
- A duration is a string with its unit: `"500ms"`, `"30s"`, `"5m"`, `"1h30m"`. A time is in UTC, as RFC 3339 writes it.
- An answer holds what there is. A member with nothing to say is left out, and so is a mark such as `held_back` that is not true. `null` stands where a value was asked for by name and the page has none, as in `fields`.
- The number of what an answer has a list of elsewhere ends in `_count`, as `page_count`: `pages` is a list of pages wherever it stands.
- A list that is too long for one answer comes in parts: `next_cursor` leads to the next one, given as `?cursor=`. What a cursor looks like is webb's own affair: a program hands it back as it came, and begins without one.
- `/v1` changes [by addition](release.md#what-stays-as-it-is): an answer may get members, and a set of values such as the codes may get values, that a client does not know yet.
- A request's body is at most 4 MB. Of those over 64 KB, the server receives 8 at a time, and the others wait.

## Reading a page

```bash
curl http://127.0.0.1:9322/v1/scrape -d '{"url": "https://example.com/pricing", "formats": ["markdown", "links"]}'
```

```json
{
  "url": "https://example.com/pricing",
  "final_url": "https://example.com/en/pricing",
  "status": 200,
  "content_type": "text/html; charset=utf-8",
  "read_at": "2026-12-01T08:00:00Z",
  "title": "Pricing",
  "language": "en",
  "markdown": "# Pricing\n\n…",
  "links": [{"url": "https://example.com/en/contact", "text": "Contact"}]
}
```

With rules, it gives the values a program needs instead of a text to read ([extraction.md](extraction.md)):

```bash
curl http://127.0.0.1:9322/v1/scrape -d '{
  "url": "https://example.com/blog",
  "fields": {"newest": "time@datetime"},
  "entries": {"selector": ".post", "key": "url", "fields": {"title": "h2", "url": "a@href"}}
}'
```

```json
{
  "url": "https://example.com/blog",
  "status": 200,
  "title": "Blog",
  "fields": {"newest": "2026-12-01"},
  "entries": [
    {"title": "What is new", "url": "https://example.com/blog/new"},
    {"title": "Hello", "url": "https://example.com/blog/hello"}
  ]
}
```

For a [shop's product](products.md) no rule is needed: `{"url": "https://shop.example.com/lamp", "product": true}` gives

```json
{
  "url": "https://shop.example.com/lamp",
  "status": 200,
  "title": "Desk lamp Arc | Shop",
  "product": {"name": "Desk lamp Arc", "price": 64, "currency": "EUR", "availability": "in stock"}
}
```

With [a language model of yours](language-models.md), it answers a question about the page, and says under `model` who did:

```bash
curl http://127.0.0.1:9322/v1/scrape -d '{"url": "https://example.com/pricing", "ask": "Which plan has single sign-on, and what does it cost?", "summary": true}'
```

```json
{
  "url": "https://example.com/pricing",
  "status": 200,
  "title": "Pricing",
  "model": {
    "name": "claude-opus-5-6",
    "answer": {"plan": "Enterprise", "price": null},
    "summary": "Example sells three plans, from $0 to $25 a month; Enterprise is priced on request. Each has a trial of 14 days.",
    "input_tokens": 1911, "output_tokens": 94
  }
}
```

| Option | Default | Meaning |
|---|---|---|
| `url` | | The page's address. Without a scheme it is taken for one with `https`, or with `http` when its host is an IP address or a name of a private network such as `localhost`, as browsers do |
| `formats` | `["markdown"]`, or none beside `product`, `fields`, `entries`, `ask` and `summary` | What to give of the page: `markdown`, `html`, `raw`, `links`, `screenshot` ([formats](reading.md#formats)) |
| `product` | `false` | Take the name, price, currency and availability of [the page's product](products.md), as shops say them for machines |
| `fields` | | Values to take from the page, each a name with [its rule](extraction.md#fields): `{"price": ".price", "buy": "a.buy@href", "version": "h1 /v([\\d.]+)/"}` |
| `entries` | | A list to take from the page: [what an entry is, and its fields](extraction.md#entries). `{}` takes what a feed, a sitemap or an `llms.txt` lists |
| `ask` | | A question about the page for [your language model](language-models.md#a-page-once): in words, or an object with a `prompt`, a JSON `schema` of the answer, or both |
| `summary` | `false` | Have your language model summarize the page |
| `content` | `"main"` | The page's [main content](reading.md#main-content), or `"all"` of it |
| `include`, `exclude` | | CSS selectors of the elements to take, and of those to leave out, also of a [screenshot](screenshots.md#taking-one) |
| `include_lines`, `exclude_lines` | | The only [lines](reading.md#lines) of the Markdown to take, and those to leave out: a text, or a [pattern](extraction.md#texts-and-patterns) between slashes, as in `["Last updated", "/\\d+ people/"]` |
| `browser` | `"auto"` | Whether to read [in Chromium](reading.md#two-ways-to-read): as the page needs it, `"always"` or `"never"` |
| `identity` | `"webb"` | Under which name to ask: webb's, [the browser's own](refusals.md#the-browsers-own-name), or with `"auto"` that one when webb is refused |
| `actions` | | In Chromium, what to do before the page is read: [click, go through tabs, fill, select, press, scroll and wait](actions.md), one after the other |
| `wait_for` | | In Chromium, wait for an element that matches this selector |
| `wait` | `"0s"` | In Chromium, wait this long once the page is ready, up to `"1m"` and less than `timeout` |
| `mobile` | `false` | In Chromium, show the page as a phone does |
| `viewport` | | The size of Chromium's window, as in `{"width": 1280, "height": 800}` |
| `full_page` | `false` | Take the [screenshot](screenshots.md#taking-one) of the whole page, up to 20,000 pixels high, and not of the window |
| `block` | | In Chromium, keep these [hosts](reading.md#keeping-hosts-out) out of the page, each with those below it, or those of a list: `"trackers"`, which webb brings, or one that the server's environment names |
| `consent_banners` | `false` | Read the page with its [consent banner](consent.md), which is left out of it otherwise |
| `addresses` | `"all"` | Which [addresses the Markdown has](reading.md#addresses-in-the-markdown): `"all"`, `"links"` for those of links and none of images, or `"none"`. What links and images say stays |
| `inline_images` | `false` | Keep in the Markdown the images whose data the page itself holds |
| `pdf_pages` | all | Read only these [pages](documents.md#its-pages) of a PDF, counted from 1: `"12"`, `"3-12"`, or `"300-"` for all from one on |
| `body` | | What to send with the request, which it makes [a POST](reading.md#forms-and-search-apis): a form's fields, as in `q=lamp&sort=price`, or JSON. Only for what may be sent again and again, such as a search, and never an order or a message: a monitor sends it with every check |
| `method` | | `"POST"` without a `body`. A request with one is a POST, and one that names neither a GET |
| `headers` | | Headers to send with the page's request |
| `session` | | Read the page as the user of this [session](sessions.md) |
| `proxy` | | Read the page through the [proxy](reading.md#proxies) that the server's environment holds under this name, or through [the first of a list](refusals.md#several-ways-out) that is let in, as in `["direct", "berlin"]` |
| `languages` | | The languages to ask for, the best first, as in `["de-DE", "en"]` |
| `insecure` | `false` | Take the site's certificate as it is |
| `timeout` | `"1m"` | Give up after this time: `"1s"` to `"5m"`. A language model has [its own time](language-models.md#bounds) |

| Field | Contents |
|---|---|
| `url`, `final_url` | The address asked for, and the one the page was read from after redirects |
| `status`, `content_type` | Of the page's answer |
| `read_at` | When it was read |
| `session` | The [session](sessions.md#whose-page-it-is) it was read with, whose user's page it is |
| `title`, `description`, `language`, `author`, `site_name`, `image`, `canonical_url` | What the page says about itself, if it does |
| `published`, `modified` | When the page says it was, in the page's own writing |
| `page_count` | How many pages a PDF has, also when `pdf_pages` had only [some of them](documents.md#its-pages) read |
| `markdown`, `html`, `raw`, `links`, `screenshot` | The formats asked for, each there even when it is empty. A screenshot is a PNG as a `data:` address |
| `product` | The page's [product](products.md): its `name`, `price`, `price_to`, `currency` and `availability`, as far as the page says them |
| `fields` | The values asked for, by name. One that the page does not have is `null` |
| `entries` | The list asked for, in the page's order, each entry with its fields |
| `model` | What a language model made of the page: its `name`, the `answer` to `ask`, the `summary`, `cut` when it was given the beginning of the page only, and the `input_tokens` and `output_tokens` it used |
| `ways` | Of a list in `proxy`, [those that were tried](refusals.md#several-ways-out), each with its name as `proxy`, and what went wrong as `code`, `message`, `status` and `retry_at`. By the last the page was read, and it has none of these |
| `identity` | `browser` when the page was read under [the browser's own name](refusals.md#the-browsers-own-name) |
| `consent_banner` | The [consent banner](consent.md) that was left out, as a CSS selector |
| `blocked` | The hosts that the page asked for and `block` [kept out](reading.md#keeping-hosts-out), in alphabetical order |
| `warnings` | [What a reader should know](reading.md#warnings), such as that a part may be missing: each with a `code` for programs and a `message` for people |

## Listing a site's addresses

`POST /v1/map` takes `url` and

- [which addresses belong](crawling.md#which-addresses-belong), as a crawl does: `scope`, `external_links`, `include_paths`, `exclude_paths`, `match_full_url`, `sitemap`, `ignore_query`;
- `search`, words of which an address, or what a link to it says, holds at least one;
- `limit`, 5,000 unless said otherwise, and `timeout`, a minute unless said otherwise and at most five.

It answers `{"links": [{"url": "…", "text": "…"}], "left": 0}`, with [what a link to each says](reading.md#links), and the start page with its title. `left` is how many more addresses were found than the limit allows.

## Reading many pages

A crawl follows a site from `url`, or reads the pages listed in `urls`, at most 10,000.

```json
{
  "url": "https://docs.example.com/guide",
  "limit": 500,
  "exclude_paths": ["/archive/"],
  "page": {"formats": ["markdown", "links"]}
}
```

| Option | Default | Meaning |
|---|---|---|
| `scope` | `"path"` | The start address and what is below it; `"host"`, everything on its host; `"domain"`, on its domain's other hosts too |
| `external_links` | `false` | Also read the pages of other sites that these link to |
| `include_paths`, `exclude_paths` | | Regular expressions of the paths to take, and of those to leave out: at most 1,000 together, [and not too long ones](extraction.md#texts-and-patterns) |
| `match_full_url` | `false` | Compare these with the whole address |
| `sitemap` | `"include"` | Use the sitemap beside the links, `"only"` it, or `"skip"` it |
| `ignore_query` | `false` | Take addresses that differ in their query for one page |
| `ignore_robots` | `false` | Do not follow `robots.txt`, on a site you are responsible for |
| `limit` | `100` | Read at most so many pages, up to 100,000 |
| `max_depth` | `-1`: any | Follow links so many steps from the start |
| `delay` | `"0s"` | Wait between pages, up to `"1h"` |
| `concurrency` | `4` | Read so many pages at a time, up to 50 |
| `page` | | The options of each page, as in [reading a page](#reading-a-page) without `url` |
| `notify` | | [Where](notifications.md) to say that [the crawl has ended](crawling.md#its-end) |

[crawling.md](crawling.md) says what each does. With `urls`, only the last four apply.

### A crawl

Starting one answers 201 with the crawl, and so does each question after it:

```json
{
  "id": "01990a2e-7c1b-7d3a-9a53-0c4e8a7f1b20",
  "url": "https://docs.example.com/guide",
  "state": "running",
  "read": 120, "failed": 2, "disallowed": 1, "left": 214,
  "created_at": "2026-12-01T08:00:00Z"
}
```

- `state` is `running`, `completed`, `failed` or `cancelled`. A crawl that waits for its turn is `running`. A failed one says why in `error`.
- `read` counts its pages, `failed` those that could not be read, and `disallowed` those that `robots.txt` asks not to read.
- `left` counts the pages it has found and not read. While it runs they are still to come, as far as `limit` allows. When it has ended, they are those that the limit or its cancelling left out.
- `ended_at` says when it ended. `expires_at` is 24 hours later, when it is deleted with its pages.
- `?wait=30s`, up to a minute, has the server answer when the crawl has ended, or as it stands after that time.
- `undelivered` lists the destinations in `notify` that could not be told of its end, each with `to`, the `error` with the code `undelivered`, and `next_try_at` unless it is not tried again.
- A cancelled crawl keeps what it has read. Cancelling one that has ended answers 409.

`GET /v1/crawls` gives the crawls the server holds under `crawls`, the newest first, 100 at a time.

### Its pages

```json
{
  "pages": [
    {"url": "https://docs.example.com/guide", "final_url": "https://docs.example.com/guide", "status": 200, "markdown": "…"},
    {"url": "https://docs.example.com/guide/old", "read_at": "2026-12-01T08:00:02Z", "error": {"code": "not_found", "message": "the page does not exist: status 404", "status": 404}}
  ],
  "next_cursor": "512"
}
```

- The list holds every page in the order they were read: as `POST /v1/scrape` answers it, or with the `error` that kept it from being read.
- One answer holds up to 10 MB. `next_cursor` is there as long as the crawl runs or more pages are left, so a program that asks until there is none has read all of them. An answer without pages means that no others have been read yet.
- `?wait=30s`, up to a minute, has the server answer when there is another page or the crawl has ended, or without pages after that time. So a program takes each page soon after it was read, and asks no more often than there are any.

## Monitoring

[monitoring.md](monitoring.md) says how a monitor works. It is known by a name its user gives it: letters, digits, `-`, `_` and `.`, at most 100 of them. Writing it whole makes it, or replaces what it was told and keeps what it holds, so a program or a file can write the same monitor again and again.

```bash
curl -X PUT http://127.0.0.1:9322/v1/monitors/pricing -d '{
  "urls": ["https://example.com/pricing"],
  "page": {"include": [".plans"]},
  "schedule": "every 30m",
  "notify": ["team"]
}'
```

It takes the options of a [crawl](#reading-many-pages), but for `url`, and:

| Option | Default | Meaning |
|---|---|---|
| `site` | | The address of a site whose pages webb finds, as a crawl does from its `url` |
| `schedule` | | [When](monitoring.md#schedules) to check |
| `timezone` | `"UTC"` | The time zone the schedule's times of day are in, as in `"Europe/Berlin"` |
| `notify` | | [Where](notifications.md) to send changes |
| `notify_when` | | [Conditions](monitoring.md#conditions), at most 20. A change has to meet one of them to be sent. Of a [list](monitoring.md#entries-of-a-list) new entries alone are told without them |
| `notify_about` | | [In plain words](language-models.md#a-monitor), up to 1,000 characters, which changes matter. Your language model judges each that meets no condition, and one that does not matter is recorded and not sent |
| `notify_summary` | `false` | Have your language model summarize each change |
| `notify_screenshot` | `false` | Have each change of a text or a value [shown on a picture of the page](screenshots.md#beside-a-change-of-what-a-page-says), which its message has too |
| `keep_days` | `30` | How long the history is kept, up to 3,650 days, and [500 MB](monitoring.md#history) |

It names one of `site` and `urls`. Everywhere else a `url` alone is one page or where a crawl starts, and a monitor that took it for a site would watch all that is below a page somebody meant by itself. So it is refused here, and the message names the two.

The answer, and that of `GET`, is the monitor as it was written, without the values that may be secret, and how it stands:

```json
{
  "name": "pricing",
  "urls": ["https://example.com/pricing"],
  "page": {"include": [".plans"]},
  "schedule": "every 30m",
  "notify": ["team"],
  "state": "active",
  "page_count": 1, "failed_count": 0,
  "created_at": "2026-11-20T10:12:00Z",
  "checked_at": "2026-12-01T08:00:00Z",
  "next_check_at": "2026-12-01T08:30:00Z"
}
```

- `state` is `active`, `checking` or `paused`.
- `page_count` is how many pages it watches, and `failed_count` how many of them could not be read the last time. `error` is why a site could not be read at all.
- `undelivered` lists the destinations that could not be told the last time, each with `to`, the `error` with the code `undelivered`, and `next_try_at`.

The names of headers are shown with `…` for their values, and so are the `body` and what [actions](actions.md) type, and destinations [without their secrets](notifications.md#secrets). A definition that holds this mark in one of these places, or in an address, is refused, so that one that was shown is not written back without its secrets.

The answer to a `PUT` also says its `outcome`: `created`, `changed`, or `unchanged` when the monitor says the same already, in whatever order.

`POST /v1/monitors/{name}/try` takes what `PUT` takes, checks it as strictly and writes nothing. It answers with the name, the definition as it would be shown, and the `outcome` that writing it would have. With `?read=true` it also reads the first of the `urls`, or the start page of a site, and answers under `reading` what the monitor would find there: the `content` it takes from the page and would compare, under `lines` what each text and pattern of `include_lines` and `exclude_lines` finds, what its conditions make of the content, with the numbers they take from it, and the [`warnings`](reading.md#warnings), or the `error` that kept the page from being read:

```json
"reading": {
  "url": "https://example.com/laptop",
  "title": "Example Laptop",
  "content": {"read_at": "2026-12-01T08:00:00Z", "markdown": "# Example Laptop\n\nIn stock", "fields": {"price": "$1,299.00"}},
  "lines": [{"option": "exclude_lines", "text": "/\\d+ people/", "found": 2, "first": ["12 people are looking at this", "3 people bought it today"]}],
  "conditions": [{"condition": "price falls by 5%", "met": false, "values": [{"name": "price", "after": "$1,299.00", "number": 1299}]}]
}
```

`found` is how many lines of the page have it, and `first` are up to three of them, shortened to 200 characters. One that finds none has only the `found` of 0.

`POST /v1/monitors/{name}/check` has it checked now, with the pages that wait after failures; `pause` ends a check under way and `resume` takes the schedule up again. All three answer with the monitor, and `DELETE` with nothing (204): its history is gone too.

### Pages and checks

- `GET /v1/monitors/{name}/pages` lists each page under `pages`, in the order in which they were first read, with its `url`, `title`, `state` ([as in its last check](monitoring.md#a-check)), `read_at`, `changed_at`, the `error` when it could not be read, and `set_aside`: [what differed and was not told](monitoring.md#what-is-compared), with the reason. `warnings` are there as with a [page that is read once](#reading-a-page).
- `GET /v1/monitors/{name}/checks` lists the last hundred checks under `checks`, the newest first, with `started_at`, `ended_at`, under `page_counts` how many pages had each state, how many the limit `left` out, and the `error` that kept a site from being read at all.

### Changes

`GET /v1/changes` gives the changes under `changes`, the oldest first, of all monitors or with `?monitor=` of one, and with `?url=` of one page's address:

```json
{
  "changes": [
    {
      "id": "5f0c93ae-1024",
      "monitor": "pricing",
      "url": "https://example.com/pricing",
      "final_url": "https://example.com/en/pricing",
      "content_type": "text/html; charset=utf-8",
      "at": "2026-12-01T08:30:00Z",
      "kind": "changed",
      "title": "Pricing",
      "difference": {}
    }
  ],
  "next_cursor": "5f0c93ae-1024"
}
```

- `id` is the change's own: it holds the name webb gave its data directory, and so is never that of another server's.
- `kind` is `new`, `changed`, `removed`, `failed` when a page cannot be read, `recovered` when it can again, or `unclear` when a condition [cannot be judged](monitoring.md#numbers) on it. It is `initial` for what the monitor [begins with](monitoring.md#a-check), as the pages of its first check, or a page once its [options ask for it in another way](monitoring.md#on-a-server): nothing has happened on them, and nobody is told.
- `final_url` is where the page was read from after redirects, so that a page that moved is known, and `content_type` the type of what was read. There is neither where nothing was read.
- `conditions` says what became of each of the monitor's [conditions](monitoring.md#what-is-held-back). A change that meets none has `"held_back": true`, and is not sent anywhere either.
- `model` is what a [language model](language-models.md#a-monitor) said of the change, when the monitor asks one: its `name`, whether the change `matters` with the `reason`, the `summary`, the [`error`](#errors) that kept it from judging, and the tokens it used. A change that does not matter has `"held_back": true` too.
- `difference` is [what changed](monitoring.md#what-is-compared), and `error` why a page cannot be read.
- `screenshot` says where on a [picture of the page](screenshots.md#beside-a-change-of-what-a-page-says) what changed stands, when the monitor asks for one: up to 100 `places`, each with `x`, `y`, `width` and `height` in pixels, and no height where something is gone. Or it has the [`error`](#errors) for which there is no picture.
- `"expired": true` stands in place of `difference`, `conditions`, `model` and `screenshot`, and of all that a change can be asked for, once its monitor [holds too much that is newer](monitoring.md#history).
- `next_cursor` is always there. A program keeps it and asks again with it later: it gets every change once, in order, and misses none that is still kept. The `id` of a change is a cursor too, to those after it, for a program that works through them one by one. A cursor holds for the data directory it came from. One that leads to changes this server never had, since it runs on another directory or on an older copy, is refused as `unknown_cursor`, or nobody would know what was missed: the program begins again without one. `?last=20` starts with the newest 20.
- `?wait=30s`, up to a minute, has the server answer when there is something new, or with an empty list when nothing came in that time.
- `GET /v1/changes/{id}` adds the page's content `before` and `after`. `GET /v1/changes/{id}/original` is the response it was found in, as the site served it and with its type; it comes as a file to be saved, so that a browser does not run it as a page of the server's.
- `GET /v1/changes/{id}/screenshots/before` and `…/after` are what the page looked like, as PNG, where its monitor [compares that](screenshots.md#comparing). `…/screenshots/difference` is a small picture for people, PNG or JPEG: [both, one above the other](screenshots.md#what-a-person-is-shown), where they differ. Of a change with a `screenshot`, `after` is the whole page the places are on, `difference` is [cut to them](screenshots.md#beside-a-change-of-what-a-page-says), and there is no `before`.

### A feed

`GET /v1/changes.atom` gives the newest changes that people are told of to a feed reader, those of all monitors or with `?monitor=` of one, as [Atom](notifications.md#a-feed). It is the one answer beside pictures and originals that is not JSON:

```bash
curl --user me:$WEBB_FEED_TOKEN "http://127.0.0.1:9322/v1/changes.atom?monitor=pricing"
```

- It has an entry for each change, the newest first and at most 500, without those of a monitor's first check and those that were held back.
- With the `ETag` of the last answer in `If-None-Match`, it answers 304 when nothing is new.

## Sessions

A [session](sessions.md) is a login that pages are read with. `webb session login` and `webb session import` write it to a file, and the server is given that under a name, which is made like a monitor's:

```bash
curl -X PUT http://127.0.0.1:9322/v1/sessions/work --data-binary @work.json
curl http://127.0.0.1:9322/v1/scrape -d '{"url": "https://app.example.com/reports", "session": "work"}'
```

The file holds `hosts`, `cookies` and `origins` ([its form](sessions.md#what-a-session-is)). The answer, and that of `GET`, has nothing of the login itself:

```json
{
  "name": "work",
  "hosts": ["https://app.example.com"],
  "cookie_count": 3, "local_storage_count": 0,
  "created_at": "2026-12-01T08:00:00Z",
  "renewed_at": "2026-12-02T08:00:00Z",
  "expires_at": "2026-12-31T08:00:00Z"
}
```

- `cookie_count` and `local_storage_count` say how much it holds.
- `renewed_at` is when a site [changed something in it](sessions.md#a-session-that-is-renewed) the last time.
- `expires_at` is when the last of its cookies ends, if each has an end and there is no local storage. A site may end a login before.

Writing a name again puts another login in its place, and monitors that name it go on with that one. `DELETE` answers with nothing (204). `GET /v1/sessions` gives all of them under `sessions`, by name: a server holds at most 1,000.

## Destinations

`GET /v1/destinations` gives those that the server's environment [holds](notifications.md#secrets) and a monitor's `notify` can name, under `destinations`, by name:

```json
{"destinations": [{"name": "phone", "kind": "ntfy"}, {"name": "team", "kind": "slack"}]}
```

- `kind` is `webhook`, `slack`, `discord`, `telegram`, `ntfy`, `gotify`, `apprise` or `email`. Of the address nothing is shown.
- `POST /v1/destinations/{name}/test` sends a [test message](notifications.md#which-there-are-and-whether-they-work) and answers with nothing (204) once it was taken. Otherwise it fails as `undelivered`, with the reason.

## Errors

```json
{"error": {"code": "refused", "message": "example.com refused the request: status 403", "status": 403}}
```

`code` is for programs and `message` for people. `status` is the page's own, when it gave one, and `retry_at` the time the site asks to be left alone until. `ways` lists [the ways out](refusals.md#several-ways-out) that were tried, where `proxy` is a list. An `error` within an answer has the same form: that of a page of a crawl, of a page or a change of a monitor, of a destination that [could not be told](#monitoring), or of a [language model](language-models.md#a-change-is-never-lost-to-a-model).

| Status | `code` | When |
|---|---|---|
| 400 | `invalid_request`, `address_not_allowed` | The request asks for something webb cannot do, or an address it may not reach |
| 401 | `unauthorized` | The token is missing or wrong |
| 403 | `forbidden` | The request came from another site's page, or by a name that is not the server's |
| 404 | `unknown_route`, `unknown_crawl`, `unknown_monitor`, `unknown_change`, `unknown_session`, `unknown_destination`, `unknown_cursor` | There is none; for a route, the message names the one that was probably meant, or [the description](openapi.md) of all |
| 409 | `ended`, `paused` | The crawl to cancel has ended; the monitor to check is paused |
| 422 | [the failure's](reading.md#failures) in all other cases, `undelivered` | The page could not be read; the destination did not take the test message |
| 429 | `busy` | The server has as much to do as it takes: 100 pages, maps and calls of assistants at a time, or 1,000 unfinished crawls. Or the page [did not get its turn](reading.md#failures) while there was time for it. `Retry-After` says when to ask again |
| 500 | `internal` | webb itself failed, and its log says why |

A page that could not be read answers 422 for whatever reason lies with the page, and not with the page's status or one of the 5xx: those speak of the server, and clients and proxies ask again by themselves when they see one. `busy` lies with the server, whether it finds no place for a request or, later, none in the browser for the page: [Firecrawl](https://docs.firecrawl.dev/api-reference/errors) and [browserless](https://docs.browserless.io/enterprise/docker/config) answer 429 to both as well (documentation, December 2026).
