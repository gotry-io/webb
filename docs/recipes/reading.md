# Read pages and sites

## A site for a search index or a model

As files, to read or to hand to a model:

```bash
webb crawl https://docs.example.com/guide --limit 500 --output guide
```

```text
guide/docs.example.com/guide.md
guide/docs.example.com/guide/api.md
guide/docs.example.com/guide/install.md
guide/docs.example.com/guide/backup.md
webb: 4 pages read, 0 could not be
```

For an index, take the pages as JSON, a line for each, with the address and the title beside the text:

```bash
webb crawl https://docs.example.com/guide --limit 500 |
  jq -c 'select(.markdown) | {url: .final_url, title, text: .markdown}' > pages.jsonl
```

```json
{"url":"https://docs.example.com/guide","title":"Guide","text":"# Guide\n\nStart with [installing](https://docs.example.com/guide/install), then set up [backups](https://docs.example.com/guide/backup)."}
…
```

- `--addresses none` leaves the addresses of links and images out of the text and keeps all they say, which makes [most pages a third shorter](../design/reading.md#addresses-in-the-markdown) for a model.
- Many such sites offer Markdown themselves, which `--headers "Accept: text/markdown"` asks for. It often has [more in it than the page](../design/reading.md#markdown-that-a-site-offers), such as orders to AI agents.
- From `/guide`, only that page and those below it are read. `--exclude-paths '/archive/'` leaves some of them out.
- A page that could not be read is a line with its `url` and `error`, which `select` leaves out here. Standard error names it for you, and webb's exit status is then 1. In a pipe, a shell sees that with `set -o pipefail`.
- [A monitor keeps the index current](programs.md#an-index-that-stays-current): it says which pages are new, changed or gone.

## A PDF, a spreadsheet or a Word file

```bash
webb scrape https://example.com/tariff.pdf
```

```markdown
# Tariff 2027

Valid from 1 January 2027

## Parcels

Prices include VAT. A parcel is delivered within three working days.

| Parcel | Domestic | Abroad |
|---|---|---|
| up to 2 kg | €4.90 | €9.50 |
| up to 10 kg | €7.50 | €18.00 |
| up to 30 kg | €14.90 | €39.00 |
…
```

Word, Excel, PowerPoint, OpenDocument and RTF files, e-books and CSV are read the same way. Where a page of a PDF begins stands in a comment, such as `<!-- page 12 -->`, and `--pdf-pages 3-12` reads only some of them. A PDF of scanned pages holds no text, and fails as `empty`. [What becomes of each kind](../design/documents.md).

## A list as a table

```bash
webb scrape https://shop.example.com/lamps \
  --entries '{"selector": ".product", "fields": {"name": "h2", "price": ".price", "url": "a@href"}}' |
  jq -r '[.name, .price, .url] | @csv' > lamps.csv
```

```text
"Desk lamp Arc","€64.00","https://shop.example.com/lamp"
"Floor lamp Reed, black","€129.00","https://shop.example.com/floor-lamp"
"Clip lamp Wren","€24.50","https://shop.example.com/clip-lamp"
```

The same values from many pages, with `--json` so that each comes with its address:

```bash
webb scrape $(cat addresses.txt) --fields name=h1 --fields price=.price --json |
  jq -r 'select(.fields) | [.url, .fields.name, .fields.price] | @csv'
```

```text
"https://shop.example.com/lamp","Desk lamp Arc","€64.00"
"https://shop.example.com/clip-lamp","Clip lamp Wren","€24.50"
```

A page that could not be read has its `error` in the place of `fields`, and `select` leaves it out.

## A page behind a login

Log in once, in a window that webb opens:

```bash
webb session login https://members.example.com/orders --output members.json
```

```text
Log in in the window that has opened, and press Enter here when you are done.
members.json holds a session for https://members.example.com: cookies: 1, local storage: 0, which ends on 2027-01-25 or before. Whoever has the file is logged in as you.
```

webb reads with this file from then on:

```bash
webb scrape https://members.example.com/orders --session members.json
```

```markdown
# Your orders

| Order | Status |
|---|---|
| 1042 | On its way |
| 1038 | Delivered |
```

To watch the page, give the login to your server under a name:

```bash
webb session set members members.json
webb monitor add orders https://members.example.com/orders --session members \
  --schedule "every 1h" --notify phone
```

- **When the login has run out,** the page fails as `session`, and a monitor tells you after the third time in a row. Log in again and `set` it under the same name.
- **A few sites show strangers another page at the same address,** which webb cannot tell from yours. Name something that only you are shown, such as `--wait-for .account-menu`: without it the page fails.
- **A site that lets nobody log in in this window** takes the login of your own browser. Export it with an extension that writes a `cookies.txt`:

  ```bash
  webb session import cookies.txt https://members.example.com --output members.json
  ```

- An API's key is no session. Put it in a file, as the line `Authorization: Bearer …`, and give that with `--headers @key.txt`, so that the key stands in no shell history. A monitor keeps it in the server's data directory and shows it as `…`.

[More about sessions](../design/sessions.md): where a login is sent, and what else a page may need.

## A page that needs a click

A list with a "load more" button:

```bash
webb scrape https://example.com/changelog --actions '{"click": ".load-more", "times": 20}'
```

It clicks until the button is gone, 20 times at most.

A page that loads more as you scroll, which you can try as it stands:

```bash
webb scrape https://quotes.toscrape.com/scroll --actions scroll=50
```

It goes down by a window at a time, 50 at most, and stops at the end of the page. When a page has more after the last step, webb says so on standard error, and a higher number goes further.

A search:

```bash
webb scrape https://shop.example.com/search \
  --actions '{"fill": "[name=q]", "with": "desk"}' \
  --actions press=Enter \
  --wait-for .result --include .results
```

```markdown
- Desk lamp Arc, €64.00
- Desk Oak, 140 cm, €420.00
```

`--wait-for` names what must be there in the end, so a page on which a step went wrong is a failure and not a short answer. [All actions](../design/actions.md).

A cookie banner needs no click: webb [leaves it out](../design/consent.md), and neither accepts nor refuses for you. When a site shows its page only after an answer, webb says so. Give yours by an action that names the button, or once in the window of `webb session login`.

## Prices behind tabs

A page that shows its prices by the month, and those by the year only after a click:

```bash
webb scrape https://example.com/pricing \
  --actions '{"click_each": ".billing button", "keep": ".plans"}'
```

```markdown
### Monthly

| Pro | $20 |

### Yearly

| Pro | $16 |
```

`click_each` names the tabs and `keep` the part that they change. A new tab is read as soon as the page has it. For one price of each, name the tab in the field: `--fields 'yearly=[data-kept="Yearly"] .price'`.

In a file of monitors:

```yaml
  - name: pricing
    url: https://example.com/pricing
    page:
      actions:
        - click_each: ".audience button"
          then_each: ".billing button"
          keep: ".plans"
```

This one has two rows of tabs, and is told apart as "Team / Yearly". [More about tabs](../design/actions.md#tabs-one-after-the-other).

## The answer to a form, or of a search API

When the address stays the same however you search, the form is sent with POST. Your browser shows what is sent: open the page, press F12, choose Network, send the form, and look at the request it made, under Payload or Request. `--body` sends the same:

```bash
webb scrape https://example.com/search --body 'q=desk+lamp&sort=price'
```

```markdown
# 2 lamps

| Name | Price |
|---|---|
| Arc | €64.00 |
| Beam | €48.50 |
```

APIs take JSON in the same way. This one, of [OSV](https://google.github.io/osv.dev/post-v1-query/), says which vulnerabilities of a package are known, and a monitor tells you of new ones:

```bash
webb monitor add x-net https://api.osv.dev/v1/query \
  --body '{"package": {"name": "golang.org/x/net", "ecosystem": "Go"}}' \
  --entries '{"path": "vulns", "key": "id", "fields": {"id": {"path": "id"}, "about": {"path": "summary"}}}' \
  --schedule "every 6h" --notify phone
```

- **Send only what may be sent again and again,** as a search may. A monitor sends the body with every check, a second time before it tells of a change, and again after a failure. An order, a booking or a message would be made each time.
- A body with a key in it stands in a file: `--body @query.json`. A server shows it as `…`.
- webb sends it without a browser. When the answer comes from the page's scripts, or the form has a hidden value that is new each time, have the browser [fill the form in](#a-page-that-needs-a-click) with `--actions`: `fill`, then `click` or `press=Enter`.

[What else happens to a body](../design/reading.md#forms-and-search-apis).

## What a page shows in a frame

A page can show another one within it: a status board, a price table, a map, a form. One of the same site is read with the page. In the place of any other stands a link on a line of its own:

```bash
webb scrape https://example.com/status
```

```markdown
# Status

We tell you here when something does not work.

[Current incidents](https://status.example.net/board?of=example)
```

webb did not read what stands there. Read or watch it by its own address:

```bash
webb scrape 'https://status.example.net/board?of=example'
webb monitor add incidents 'https://status.example.net/board?of=example' --schedule "every 15m"
```

- When the page holds nothing but such a frame, it fails as `empty`, and the message names the address.
- `--exclude iframe` leaves out all frames, `--include 'iframe[title="Prices"]'` takes one.

[Which frames count](../design/reading.md#frames).

## A page in another language, or as a phone shows it

```bash
webb scrape https://example.com/start --languages de-DE
```

```markdown
# Lampen für den Schreibtisch

Versand ab 50 € kostenlos.
```

That asks as a browser does, and works where the site goes by it. Others have an address for each language, or go by [where the request comes from](#a-page-as-another-country-sees-it).

```bash
webb scrape https://example.com/start --mobile --formats screenshot --full-page --output phone.png
```

`--mobile` is for sites that give a phone another page, and for pictures. The text of a page that only moves things around is the same for both.

## A page as another country sees it

A shop that shows its prices by where the request comes from is read through a proxy that stands there: one of your own, such as a small server, or one you rent. webb has none to offer. Its address, with the user and password it may have, goes into the environment under a name:

```bash
export WEBB_PROXY_BERLIN='http://user:password@proxy.example.net:3128'
webb scrape https://example.com/lamp --proxy berlin
```

A monitor and a crawl on a [server](../install.md#running-as-a-service) take the name as well, once the server has the variable:

```bash
webb monitor add lamp-berlin https://example.com/lamp --proxy berlin --fields 'price=.price'
webb monitor add lamp-home https://example.com/lamp --fields 'price=.price'
```

- `WEBB_PROXY`, or `webb serve --proxy`, is the way out for all pages that name none. With `WEBB_PROXY_HERE=direct` beside it, `--proxy here` reads a page without a proxy.
- `socks5://` addresses work, too.
- A proxy that is down fails as `network`, and the monitor says so. It does not read the page another way, by which the price could be another one, unless you name [several](#when-a-site-refuses).

[What goes through a proxy](../design/reading.md#proxies).

## A page without its trackers

Some pages take long because of what they load beside their text: measuring, advertisements, a chat. `--block` keeps that out when a page is read in Chromium:

```bash
webb scrape https://example.com/pricing --block trackers
webb scrape https://example.com/pricing --block trackers,widgets.example.net
```

`trackers` is webb's own short list, and a host stands for itself and those below it. For a longer list, name the file of one that is made for advertisement blockers, or a hosts file, and give its name:

```bash
export WEBB_BLOCK_ADS=/etc/webb/ads.txt
webb scrape https://example.com/news --block ads
```

With `--json`, `blocked` says which hosts the page had asked for. When something is missing from a page, look there first.

[What is kept out and what is not](../design/reading.md#keeping-hosts-out).

## When a site refuses

```text
webb: https://example.com/members: refused: example.com refused the request: status 403
webb: https://example.com/tickets: challenge: example.com answers with a challenge of Cloudflare
```

webb [says who it is](../adr/0005-honest-client.md) unless you have it do otherwise, and takes a refusal for the answer. What you can do:

1. **See what it refuses.** Open the page in a private window of your browser. If it does not open there either, it needs a [login](#a-page-behind-a-login). If it does, the site is closed to programs (`refused`, `challenge`) or was asked too often (`rate_limited`). `robots` comes only in a crawl: a page you name yourself is read all the same.
2. **Look for what the site offers to programs:** a feed, a sitemap, an API, a download. Its form changes less often than that of a page, too.
3. **Ask the site** to let webb in. Every request says `webb/<version>` in its `User-Agent`, by which the site can allow it.
4. **Ask less often.** `--delay 5s` in a crawl, and a longer `--schedule` in a monitor.
5. **Read from another place.** Some sites are closed to data centers and open to homes. Run webb at home, or name a [proxy](#a-page-as-another-country-sees-it) you have there. With several, the page is read through the next when one is refused, and what worked goes first from then on:

   ```bash
   webb monitor add tickets https://example.com/tickets --proxy direct,berlin,homes
   ```

   `direct` is no proxy. [How the ways are tried](../design/refusals.md#several-ways-out).
6. **Ask under the browser's own name.** With `--identity auto`, a page that refuses webb is asked for by Chromium as itself, without webb's name. [Some sites let that in](../design/refusals.md#the-browsers-own-name), and the answer says `"identity": "browser"`. Whether you may read the page so is yours to judge.

A monitor whose page is refused three times in a row tells you once. It goes on trying, less and less often down to once a day, and tells you when the page can be read again.
