# Guide

webb reads web pages: once, when you ask for one, or again and again, to tell you what changed. It is one program that you run yourself, with no account.

This leads from nothing to a message on your phone. The pages read here are public ones, most of them [made for practice](https://toscrape.com), so every command can be tried as it stands.

1. [Install webb](#1-install-webb)
2. [Read a page](#2-read-a-page)
3. [Take values from a page](#3-take-values-from-a-page)
4. [Read a site](#4-read-a-site)
5. [Run a server](#5-run-a-server)
6. [Be told when a page changes](#6-be-told-when-a-page-changes)
7. [Give webb to an AI assistant](#7-give-webb-to-an-ai-assistant)

## 1. Install webb

With [Go](https://go.dev/dl/):

```bash
go install github.com/gotry-io/webb/cmd/webb@latest
```

If your terminal does not find `webb` afterwards, call it as `~/go/bin/webb`, or add that folder to your `PATH`. [Other ways to install it](install.md), Docker among them.

Many pages are put together by scripts, and to read those webb uses the Chrome or Chromium on your machine. There is nothing to set up.

## 2. Read a page

```bash
webb scrape https://books.toscrape.com/catalogue/a-light-in-the-attic_1000/index.html
```

```markdown
…

# A Light in the Attic

£51.77

In stock (22 available)

…

## Product Information

| UPC | a897fe39b1053632 |
|---|---|
| Product Type | Books |
| Price (excl. tax) | £51.77 |
…
```

That is the page's main content as Markdown, without its header, navigation and footer. A PDF, a Word file or a spreadsheet is read the same way, also from your disk: `webb scrape report.pdf`.

A page that cannot be read is never passed off as one that was:

```bash
webb scrape https://books.toscrape.com/no-such-book
```

```text
webb: https://books.toscrape.com/no-such-book: not_found: the page does not exist: status 404
```

The word after the address is one of a [short list](design/reading.md#failures), and the command ends with status 1, so a script can rely on both.

## 3. Take values from a page

A program seldom wants the text. It wants the price:

```bash
webb scrape https://books.toscrape.com/catalogue/a-light-in-the-attic_1000/index.html \
  --fields title=h1 --fields price=.price_color --fields stock=.availability
```

```json
{"price":"£51.77","stock":"In stock (22 available)","title":"A Light in the Attic"}
```

Each field is a name and a CSS selector. To find one, open the page in your browser, right-click the price and choose "Inspect". The browser shows `<p class="price_color">`, and `.price_color` is its selector. [All that a field can be](design/extraction.md#fields), such as a link's address or a value in the page's JSON.

A shop's product needs no selector: `--product` gives its name, price, currency and availability as shops say them for search engines ([more](design/products.md)).

## 4. Read a site

```bash
webb crawl https://quotes.toscrape.com --limit 5 --output quotes
```

```text
quotes/quotes.toscrape.com/index.md
quotes/quotes.toscrape.com/tag/deep-thoughts/page/1/index.md
quotes/quotes.toscrape.com/login.md
quotes/quotes.toscrape.com/tag/change/page/1/index.md
quotes/quotes.toscrape.com/author/Albert-Einstein/index.md
webb: 5 pages read, 0 could not be
webb: 42 more pages found; --limit reads more
```

This writes a Markdown file for each page to the folder `quotes`. webb finds the pages in the site's sitemap and in its links, and keeps to its `robots.txt`. Without `--limit` it stops after 100. [How far a crawl goes](design/crawling.md#which-addresses-belong).

## 5. Run a server

The commands so far read once and forget. A server reads again and again, and answers programs.

What it finds is to reach your phone, and the shortest way is [ntfy](https://ntfy.sh), which sends messages without an account. Make up a topic that nobody would guess, since whoever knows it can read along:

```bash
export WEBB_NOTIFY_PHONE=ntfy://ntfy.sh/my-webb-7c1f
webb serve
```

```text
… msg="webb listens" address=http://127.0.0.1:9322 …
```

Then open `https://ntfy.sh/my-webb-7c1f` in a browser, or subscribe to the topic in ntfy's app. `phone` is now the name of a place to send to. [Email, Slack, Telegram, Discord, Gotify and your own programs](design/notifications.md#destinations) are named the same way, and [any other service](recipes/watching.md#to-any-other-service) is reached by way of Apprise.

With a VPN client such as Surge or Clash on your machine, the server may refuse every page as `address_not_allowed`. [Two ways lead on](install.md#behind-a-tunnel); the shorter is to start it with `webb serve --allow-private`.

The server answers this machine only. Leave it running, and open a second terminal. This sends a first message to `phone`:

```bash
webb destination test phone
```

And this asks the server for a page, as a program would:

```bash
curl http://127.0.0.1:9322/v1/scrape -d '{"url": "https://quotes.toscrape.com/random"}'
```

The answer is the page as JSON. The options are those of the command line, under the same names: [everything the API has](design/api.md).

## 6. Be told when a page changes

To see it work at once, watch something that changes every minute, such as the list of new releases on PyPI:

```bash
webb monitor add releases https://pypi.org/rss/updates.xml \
  --entries '{}' --schedule "every 1m" --notify phone
```

```text
created    releases
  https://pypi.org/rss/updates.xml  PyPI recent updates
  100 entries, the first:
    description: Read, transform, and write tabular data without surprises.
    published: Sat, 26 Dec 2026 09:39:52 GMT
    title: rowkeeper 2.4.1
    url: https://pypi.org/project/rowkeeper/2.4.1/
  new entries are told, and nothing else until conditions (notify_when) name it
releases: 1 page: 1 new
```

`--entries '{}'` has the feed compared entry by entry. The first check, which you just saw, takes in what is there already and tells nobody. The next one that finds something new sends a message, usually within two minutes:

```text
releases: PyPI recent updates has 4 new entries

https://pypi.org/rss/updates.xml · 26 Dec 2026, 09:41 UTC
+ probeowl 0.3.2 (https://pypi.org/project/probeowl/0.3.2/)
  description: Validate production data across databases and APIs, safely.
  published: Sat, 26 Dec 2026 09:41:14 GMT
…
```

That is enough of that one:

```bash
webb monitor delete releases
```

Now a price, of which you want to hear only when it falls:

```bash
webb monitor add attic https://books.toscrape.com/catalogue/a-light-in-the-attic_1000/index.html \
  --fields price=.price_color --notify-when "price falls by 5%" --schedule "every 30m" --notify phone
```

```text
created    attic
  https://books.toscrape.com/catalogue/a-light-in-the-attic_1000/index.html  A Light in the Attic | Books to Scrape - Sandbox
  price: £51.77
  not so now: price falls by 5%: £51.77 (read as 51.77)
attic: 1 page: 1 new
```

webb says at once what it took from the page, and how your condition stands on it. This book's price never moves, so put a page of your own in its place. Without `--fields` and `--notify-when` you hear of every change of its text, with the lines from before and after.

A page that differs is read a second time first, so that a passing glitch is not told as a change. When the page cannot be read three times in a row, you are told that too. Checks of `every 30m` are spread over the half hour, so the first may come sooner.

| To | Do |
|---|---|
| see your monitors | `webb monitor list` |
| check one now | `webb monitor check attic` |
| see what changed | `webb changes attic` |
| see what a monitor would find, and write nothing | add `--dry-run` |
| watch a shop's product without a selector | `--product` in place of `--fields` ([an example](recipes/watching.md#a-price-falls-or-a-product-is-back)) |
| hear of more than a price | [other conditions](design/monitoring.md#conditions), such as `--notify-when "page has 'Sold out'"` |
| leave out what keeps changing | `--exclude ".visitors"` by its element, or `--exclude-lines "people are looking"` by what it says ([an example](recipes/watching.md#fewer-messages)) |
| see where on the page a change is | add `--notify-screenshot` ([an example](recipes/watching.md#see-where-on-the-page-it-is)) |
| watch what a page looks like | add `--formats screenshot` ([an example](recipes/watching.md#a-chart-a-map-or-a-design-changes)) |
| watch a whole site | add `--site` |
| check at other times | `--schedule "weekdays at 9:00" --timezone Europe/Berlin` ([schedules](design/monitoring.md#schedules)) |

The server checks for as long as it runs. To have it start with your machine, [run it as a service](install.md#running-as-a-service).

## 7. Give webb to an AI assistant

```bash
claude mcp add --scope user webb -- webb mcp
```

adds webb to Claude Code, and [other assistants](mcp.md) take as little. The assistant can then read any page you name, look for pages on a site, and read whole sites. With `--server http://127.0.0.1:9322` after `webb mcp`, it can also [watch pages](mcp.md#let-it-watch-pages) for you. An assistant that starts no programs takes [the address of your server](mcp.md#by-the-address-of-a-server).

## Where to go from here

- [Recipes](recipes/README.md): a price, new releases, a page behind a login, a site for a search index, a webhook, a client in Python or TypeScript
- You watch pages with changedetection.io already: [bring them along](recipes/watching.md#coming-from-changedetectionio)
- `webb help <command>` lists every option, and the [API's documentation](design/api.md) explains each
