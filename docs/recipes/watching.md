# Watch and be told

These need a [server that runs](../guide.md#5-run-a-server) and knows a destination called `phone`. `webb destination test phone` sends it a first message.

## A price falls, or a product is back

Most shops say for search engines what a product costs and whether it can be had. `--product` takes it from there, so there is no rule to find:

```bash
webb scrape https://shop.example.com/lamp --product
```

```json
{"name":"Desk lamp Arc","price":64,"currency":"EUR","availability":"out of stock"}
```

Then watch it, and say when it matters:

```bash
webb monitor add lamp https://shop.example.com/lamp --product \
  --schedule "every 1h" --notify phone \
  --notify-when "price falls by 5%" --notify-when "availability has 'in stock'"
```

```text
created    lamp
  https://shop.example.com/lamp  Desk lamp Arc
  availability: out of stock
  currency: EUR
  name: Desk lamp Arc
  price: 64
  price_to: nothing
  not so now: price falls by 5%: 64 EUR
  not so now: availability has 'in stock': out of stock
lamp: 1 page: 1 new
```

webb has read the page once, and says what it took from it and how things stand. When one of the conditions comes to be so, you are told:

```text
lamp: Desk lamp Arc changed

https://shop.example.com/lamp · 26 Dec 2026, 15:18 UTC
price falls by 5%: 64 → 49.50 EUR
```

- What is so already is not told: you hear of it when it comes to be so anew. With `--dry-run` webb says how things stand and writes nothing.
- `price falls by 5%` counts from the highest price since you were last told, so many small steps count too. For both at once, write one condition: `price below 50 and availability has 'in stock'`. [All conditions](../design/monitoring.md#conditions).
- **Tell me only of a price?** Leave the other condition out. Without any, you hear of every change of these values, the name among them.
- What the [words for the availability](../design/products.md#availability) are, and how a price is read.

### In one size or color

A page with several prices says from what to what, and "in stock" when one of its variants is:

```json
{"name":"Trail shoe","price":120,"price_to":135,"currency":"EUR","availability":"in stock"}
```

Choose yours in the browser. In most shops the address changes with it, and webb then takes this one:

```bash
webb monitor add shoe "https://shop.example.com/shoe?variant=42" --product \
  --schedule "every 15m" --notify phone --notify-when "availability has 'in stock'"
```

### When a shop says nothing for search engines

Then the read fails and says so: `the page describes no product for machines`. The values are taken from the page itself, by [CSS selectors](../guide.md#3-take-values-from-a-page):

```bash
webb scrape https://shop.example.com/lamp --fields price=.price --fields stock=.stock
```

```json
{"price":"€64.00","stock":"In stock"}
```

A condition is about these names then, and webb says which number it takes for a price: `price below 50 and stock has 'In stock'`.

## A new release, post or video

Where there is a feed, no rule is needed:

```bash
webb monitor add caddy https://github.com/caddyserver/caddy/releases.atom \
  --entries '{}' --schedule "every 6h" --notify phone
```

| Of | The feed is |
|---|---|
| releases on GitHub | `https://github.com/<owner>/<repository>/releases.atom` |
| releases on PyPI | `https://pypi.org/rss/project/<name>/releases.xml` |
| a YouTube channel | `https://www.youtube.com/feeds/videos.xml?channel_id=<id>` |

Many sites name their feed in the page's head, where only programs look:

```bash
webb scrape https://go.dev/blog/ --fields 'feed=link[type="application/atom+xml"]@href'
```

```json
{"feed":"https://go.dev/blog/feed.atom"}
```

For RSS it is `application/rss+xml`.

### A log of changes without a feed

There a heading stands for each version or day, and what changed follows. `section` takes both for the entry:

```bash
webb monitor add editor https://example.com/changelog \
  --entries '{"selector": "main h2", "section": true, "key": "version", "fields": {"version": "h2", "what": ""}}' \
  --schedule "every 6h" --notify phone
```

Where each item under a day is news by itself, the items are the entries, and the day stands [above](../design/extraction.md#lists-made-of-headings) them:

```bash
webb monitor add platform https://example.com/release-notes \
  --entries '{"selector": "main li", "fields": {"day": {"selector": "h3", "above": true}, "what": ""}}' \
  --schedule "every 6h" --notify phone
```

## A new job offer, or anything else in a list

Without a feed, a rule says what an entry is, by which field one is known from another, and what to take of it. In a file, `monitors.yaml`, it is easier to read than on one line:

```yaml
monitors:
  jobs:
    urls: [https://example.com/jobs]
    page:
      entries:
        selector: .job
        key: url
        fields:
          title: a
          place: .place
          url: a@href
    schedule: every 1h
    notify: [phone]
    notify_when: ["title has 'engineer'"]
```

```bash
webb monitor apply monitors.yaml
```

Of two offers that came, one is about an engineer:

```text
jobs: Jobs has 1 new entry

https://example.com/jobs · 26 Dec 2026, 09:45 UTC
title has 'engineer'
+ Frontend engineer (https://example.com/jobs/127)
  place: Hamburg
  and 1 other entry that meets no condition
```

Leave `notify_when` out to be told of every new entry. To hear of one that is taken off the list too, ask for both: `["entry appears", "entry leaves"]`.

## A price in a list of products

One page lists many products, and each has its price. The rules are those of any list, and what matters beside new entries is said with conditions:

```yaml
monitors:
  lamps:
    urls: [https://example.com/lamps]
    page:
      entries:
        selector: .product
        key: url
        fields:
          title: h3
          price: .price
          url: a@href
    schedule: every 1h
    notify: [phone]
    notify_when: ["price falls by 5%", "price below 30"]
```

```text
lamps: Lamps has 1 changed entry

https://example.com/lamps · 26 Dec 2026, 09:45 UTC
price falls by 5%
~ Desk lamp (https://example.com/lamps/7)
  price: $49 → $39
```

- `key` names what stays the same while the price moves. Without it, a lamp with another price is another entry.
- `price changes` tells of every other price, `entry leaves` of what is not offered any more, and `entry appears` of what is new. With conditions, a new entry is told when it meets one of them.
- What else moves, such as stars or the number of reviews, is not told of until a condition names it.

## A version or a number within a text

A selector takes all that an element says. A pattern between slashes behind it takes a part, or what its brackets hold:

```bash
webb monitor add router https://example.com/router \
  --fields 'version=h2 /v([\d.]+)/' --fields 'stock=.stock /\d+/' \
  --schedule "every 6h" --notify phone \
  --notify-when "version changes" --notify-when "stock below 10"
```

```text
created    router
  https://example.com/router  Router X2
  stock: 128
  version: 2.4.1
  not so now: version changes: 2.4.1
  not so now: stock below 10: 128 (read as 128)
router: 1 page: 1 new
```

The page says "Release v2.4.1 (stable)" and "128 in stock at 3 shops". What changes beside the two, such as the number of shops, is not told. [How patterns are written](../design/extraction.md#texts-and-patterns).

## New lines of a page, and not what goes

On a page without a list to name, such as a log of changes or offers in plain paragraphs, say that only what is added matters, or only what is added with a word in it:

```bash
webb monitor add jobs https://example.com/jobs \
  --schedule "every 1h" --notify phone --notify-when "page adds 'engineer'"
```

```text
jobs: Jobs changed

https://example.com/jobs · 26 Dec 2026, 16:40 UTC
page adds 'engineer'
Jobs
  - Senior engineer, Berlin
  - Cook, Hamburg
+ - Driver, Bonn
+ - Junior engineer, Munich
```

- `page adds` alone is met by any new line. `page removes 'engineer'` waits for one that goes.
- `page has 'engineer'` would say nothing here, since one stands there already. It is for a word that is not on the page yet.
- A line that changed counts as a new one. Where each offer is an element of its own, [a list](#a-new-job-offer-or-anything-else-in-a-list) tells them apart.

## A page that is not there yet

Tickets, a new model or the results of an exam often have an address before they have a page:

```bash
webb monitor add tickets https://example.com/2027/tickets --schedule "every 15m" --notify phone
```

```text
created    tickets
tickets: 1 page: 1 could not be read
webb: https://example.com/2027/tickets: not_found: the page does not exist: status 404
A page that was never there is told as new when it appears.
```

```text
tickets: Tickets for 2027 is new
```

After three checks without the page you are told once that it cannot be read, in case the address is wrong. webb goes on looking at every time of the schedule. Where the site shows a page already, with a word such as "soon" on it, wait for the word to go: `--notify-when "page lacks 'soon'"`.

## A new firmware, or any other file

A file that webb cannot read is known by its size and its checksum:

```bash
webb monitor add firmware https://example.com/router/latest.bin --schedule "every 12h" --notify phone
```

```text
created    firmware
  https://example.com/router/latest.bin
firmware: 1 page: 1 new
webb: https://example.com/router/latest.bin: webb cannot read a file of this type, and compares only its size and checksum
```

The file is read whole at each check, and may have up to 32 MB. Where a page beside it names the version, watch that instead: it says more, and costs less.

## What a service answers in JSON

An address that answers with JSON is watched like any page:

```bash
webb monitor add rates https://api.example.com/v1/rates --schedule "every 6h" --notify phone
```

```text
rates: https://api.example.com/v1/rates changed

https://api.example.com/v1/rates · 26 Dec 2026, 09:45 UTC
  "rates": {
    "express": 9.5,
-   "standard": 4.25
+   "standard": 4.5
  },
```

webb compares it value by value, also when all of it is on one line. For one value of many, take it by its path, and ask conditions of it:

```bash
webb monitor add rate https://api.example.com/v1/rates \
  --fields 'standard={"path": "rates.standard"}' --notify-when "standard changes" \
  --schedule "every 6h" --notify phone
```

## Terms, a policy or documentation change

```bash
webb monitor add terms https://example.com/terms https://example.com/privacy \
  --schedule "daily at 9:00" --timezone Europe/Berlin --notify phone
```

```text
terms: Terms of service changed

https://example.com/terms · 26 Dec 2026, 10:45 CET
Terms of service > 3. Your data
- We keep your data for 30 days after you cancel, and delete it then.
+ We keep your data for 90 days after you cancel, and delete it then.

Terms of service > 4. Changes
- We tell you of changes to these terms two weeks before.
+ We tell you of changes to these terms when we make them.
```

The date a page says it was updated does not count by itself. A PDF, such as a price list, is watched like any page, and a table in it is compared row by row.

A whole site, with the pages that are new and those that are gone:

```bash
webb monitor add docs https://docs.example.com/guide --site --limit 500 \
  --schedule "daily at 9:00" --timezone Europe/Berlin --notify phone
```

```text
docs: 1 changed, 1 new

Update (https://docs.example.com/guide/update) is new · 26 Dec 2026, 10:45 CET

Backup (https://docs.example.com/guide/backup) changed · 26 Dec 2026, 10:45 CET
Backup
- Everything is in one directory. Copy it every night.
+ Everything is in one directory. Copy it every night, and once a week to another machine.
```

## See where on the page it is

`--notify-screenshot` puts a picture beside the lines that changed, cut to where on the page they stand:

```bash
webb monitor add plans https://example.com/pricing --notify-screenshot \
  --schedule "every 1h" --notify phone
```

- What is new has a line around it, and two arrowheads stand where something went.
- It is taken in Chromium after a change was found. When the page does not show what changed, as when it stands in a closed tab, the message comes without a picture and says so.
- `webb changes plans --screenshots pictures` writes those of all changes into the directory `pictures`. [How it finds the place](../design/screenshots.md#beside-a-change-of-what-a-page-says).

## A chart, a map or a design changes

What no text says is watched by how it looks:

```bash
webb monitor add users https://example.com/about --formats screenshot --include .chart \
  --schedule "every 1h" --notify phone
```

```text
created    users
  https://example.com/about  About us
  a screenshot of 600 × 161 pixels
users: 1 page: 1 new
```

When it looks different, the message says where, and comes with a picture of the place before and after:

```text
users: About us changed

https://example.com/about · 26 Dec 2026, 12:49 UTC
The page looks different in one place:
~ 80 × 40, 81 pixels down, 490 across
```

- `--full-page` in the place of `--include` watches the whole page. Leave out what is not of interest with `--exclude .testimonials`.
- What comes in above something does not make all below it look different, and a carousel or an advertisement that is another one each time [is left out](../design/screenshots.md#what-does-not-count).
- ntfy, Telegram, Discord, email and many services behind Apprise take the picture ([where it stands](../design/notifications.md#pictures)). `webb changes users --screenshots pictures` writes those of all changes into the directory `pictures`.

## In a feed reader

Who would rather look when it suits them has the server give the changes as a feed. Take a password for it, 16 characters at least, and set it for the server [as its other variables](../install.md#what-the-server-reads-from-its-environment):

```bash
WEBB_FEED_TOKEN=…   # openssl rand -hex 32 makes one
```

Then add the feed in your reader, with any user name and this password:

| | |
|---|---|
| of all monitors | `http://127.0.0.1:9322/v1/changes.atom` |
| of one | `http://127.0.0.1:9322/v1/changes.atom?monitor=pricing` |

- It has what the messages have, without the pictures, and needs no `--notify`: a monitor without a destination is in it as well.
- FreshRSS, Miniflux, Feedbin and most readers for a desktop or a phone [take a login](../design/notifications.md#its-login) with a feed. One that runs elsewhere has to reach the server, through [a proxy that speaks HTTPS](../install.md#container).
- A reader in the same `compose.yaml` finds it at `http://webb:9322/v1/changes.atom`. Readers keep away from private networks until they are told otherwise: FreshRSS with `INTERNAL_HOST_ALLOWLIST=webb:9322`, Miniflux with `FETCHER_ALLOW_PRIVATE_NETWORKS=1`.
- A server without `WEBB_TOKEN` answers this machine only, and gives the feed without a password.

## Fewer messages

A page that keeps changing in ways that do not matter to you, by a visitor counter for example, is cut down to what does:

```bash
webb monitor add pricing https://example.com/pricing --include .plans \
  --schedule "every 30m" --notify phone
```

- `--include` takes some elements and `--exclude` leaves some out. `--fields` compares single values and nothing around them.
- **By what a line says,** where no selector tells it from the others: `--exclude-lines` leaves out the lines with a text or a pattern, and `--include-lines` takes only those. `--dry-run` shows which these are, so that a pattern which takes too much is seen:

  ```bash
  webb monitor add hotel https://example.com/hotel --schedule "every 30m" --notify phone \
    --exclude-lines '/^\d+ people are looking/' --exclude-lines "times today" --dry-run
  ```

  ```text
  created    hotel (dry run)
    https://example.com/hotel  Hotel Arcadia
    exclude_lines /^\d+ people are looking/: 1 line:
      12 people are looking at this hotel
    exclude_lines times today: 1 line:
      Booked 3 times today
    compared: 4 lines
  ```

- What both readings of a page do not agree on, and "3 hours ago" that becomes "4 hours ago", is [left out already](../design/monitoring.md#what-does-not-count). `webb monitor show pricing --pages` lists what was.
- `--schedule "every 15m from 8:00 to 18:00 on weekdays"` keeps the messages to these hours.

## To any other service

webb writes to ntfy, Gotify, Telegram, Discord, Slack and email itself. [Apprise](https://github.com/caronc/apprise) knows more than 200 others, such as Matrix, Microsoft Teams, Mattermost or Pushover, and its server hands on what webb sends it. With [Docker Compose](../install.md#container), put it beside webb in `compose.yaml`:

```yaml
services:
  apprise:
    image: caronc/apprise:2.4
    restart: unless-stopped
    environment:
      APPRISE_STATELESS_URLS: ${APPRISE_STATELESS_URLS:?where to send, as Apprise writes it}
      APPRISE_STATEFUL_MODE: disabled
      APPRISE_WORKER_COUNT: 1
```

The address of the service, in the form [Apprise has for it](https://github.com/caronc/apprise#supported-notifications), and the name webb is to know it by go into `.env`:

```bash
APPRISE_STATELESS_URLS='matrixs://<access token>@matrix.example.com/#house'
WEBB_NOTIFY_HOUSE=apprise+http://apprise:8000
```

```bash
docker compose up --detach --wait
docker compose exec webb webb destination test house
```

```text
sent  house
```

- An address in a private network, as this one, has to stand in the server's environment. In a monitor itself [it is refused](../design/notifications.md#the-way-out).
- **Several services** can stand one after the other with a comma between them. All of them are asked again when one of them fails, so those that matter have a server of their own, or a key: without `APPRISE_STATEFUL_MODE`, and with a volume at `/config`, the page `/cfg` of the Apprise server keeps addresses under keys, and `apprise+http://apprise:8000/house` sends to those of the key `house`. [How the two work together](../design/notifications.md#any-other-service).

## Changes in a spreadsheet

Every change is kept, for 30 days unless `--keep-days` says otherwise. [`jq`](https://jqlang.org) makes rows of them:

```bash
webb changes lamp --json --last 1000 |
  jq -r '. as $c | .difference.fields[]? | [$c.at, $c.url, .name, .before, .after] | @csv' > changes.csv
```

```text
"2026-12-26T09:44:13.77Z","https://shop.example.com/lamp","price","€64.00","€59.00"
"2026-12-26T09:44:17.57Z","https://shop.example.com/lamp","price","€59.00","€49.00"
```

To add rows as changes come, [follow them](programs.md#follow-changes-without-a-webhook).

## Monitors in a file, kept in Git

Write what the server has to a file:

```bash
webb monitor show lamp terms docs > monitors.yaml
```

Change it, such as `every 1h` to `every 30m`, and see what that would do:

```bash
webb monitor apply monitors.yaml --dry-run
```

```text
changed    lamp (dry run): schedule (every 1h, now every 30m)
  https://shop.example.com/lamp  Desk lamp Arc
  so already: price below 50 and stock has 'In stock': price €49.00 (read as 49), stock In stock
unchanged  terms
unchanged  docs
In none of the files, and left as they are: caddy, jobs, pricing
```

Without `--dry-run` it is done.

A destination stands in the file by its name and not by its address, which is a secret. The values of headers are secrets too: they are shown as `…`, and a file that still holds this mark is refused. [More about files](../design/cli.md#monitors-in-a-file).

## Coming from changedetection.io

Make a backup there, under Backups, and download it. webb makes a file of monitors from it:

```bash
webb import changedetection backup.zip > monitors.yaml
webb monitor apply monitors.yaml --dry-run
```

```yaml
  # Terms of service
  # trigger_text: webb tells when this comes to be so, and not at each change while it is so. If --dry-run says “so already”, take notify_when out to be told of every change
  example.com-terms:
    urls:
    - https://example.com/terms
    page:
      content: all
    schedule: every 3h
    notify_when:
    - page has '90 days'
```

Read the file before you apply it without `--dry-run`: a comment at each monitor says what came over differently, and what did not. Its top lists the [destinations](../design/notifications.md#destinations) your server needs, and secrets such as headers are left for you to fill in. [What becomes of each option](../design/import.md).
