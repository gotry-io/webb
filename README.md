# webb

> webb reads the web for you, once or continuously. It turns pages and whole sites into clean Markdown, watches them for you, and tells you what changed. One program, on your own machine.

```bash
webb scrape https://quotes.toscrape.com                 # a page as Markdown
webb crawl https://quotes.toscrape.com --output quotes  # a site as a folder of Markdown files
webb map https://quotes.toscrape.com                    # every address of a site
webb serve                                              # the same over HTTP, and pages watched for you:
webb monitor add quotes https://quotes.toscrape.com --schedule "every 30m" --notify phone
webb changes                                            # what changed on them
webb mcp                                                # all of it for an AI assistant
```

- **Reads the whole page.** A page with scripts is read twice, with a plain request and in your Chrome or Chromium, and you get the fuller answer. Many pages look finished without their scripts and are not.
- **Reads documents as well.** PDF, Word, Excel, PowerPoint, OpenDocument and RTF files, e-books, CSV and feeds become Markdown like any page.
- **Says when it could not read.** A refusal, a challenge page or an error is a failure with a name, never passed off as content.
- **Tells of changes, not of noise.** A page that differs is read a second time, and only what both readings say is told: to a webhook, by email, or to Slack, Telegram, Discord, ntfy, Gotify and, by way of Apprise, any other service.
- **Polite by default.** webb names itself, follows `robots.txt` when it crawls, spaces its requests and keeps `Retry-After`.
- **The same in a terminal and in a program.** The command line and the [HTTP API](docs/design/api.md) take the same options under the same names.
- **Yours.** One executable without a database server, a queue or an account. It sends nothing to anyone but the sites it reads, and the destinations and the [language model](#ask-a-language-model) you name.

Status: **in development** ([roadmap](docs/roadmap.md)). What is above works today.

A [GoTry](https://gotry.io) project, licensed under [Apache-2.0](LICENSE).

## Install

There is no release yet. With [Go](https://go.dev/dl/) installed:

```bash
go install github.com/gotry-io/webb/cmd/webb@latest
```

If your terminal does not find `webb` afterwards, call it as `~/go/bin/webb`, or add that folder to your `PATH`. webb uses the Chrome or Chromium it finds on the machine for pages with scripts. Without one, it reads what the server sends.

With Docker, as a server that has Chromium in it:

```bash
git clone https://github.com/gotry-io/webb && cd webb
docker build --tag webb .
```

[Installing and running webb](docs/install.md) says how to start it, and how to run webb as a service, update it and back it up.

## Use

The [guide](docs/guide.md) leads from here to a message on your phone when a page changes, and the [recipes](docs/recipes/README.md) are whole answers to tasks people have. In short, with [pages made for practice](https://toscrape.com) that you can try it on:

### Read a page

```bash
webb scrape https://books.toscrape.com/catalogue/a-light-in-the-attic_1000/index.html
```

prints the page's main content as Markdown, without its header, navigation and footer. With selectors, it takes the values a program needs:

```bash
webb scrape https://books.toscrape.com/catalogue/a-light-in-the-attic_1000/index.html \
  --fields price=.price_color --fields cover=".item.active img@src"
```

```json
{"cover":"https://books.toscrape.com/media/cache/fe/72/fe72f0532301ec28892ae79a629a293c.jpg","price":"£51.77"}
```

| To | Add |
|---|---|
| take a product's name, price, currency and availability, without a selector | [`--product`](docs/design/products.md) |
| take the posts, offers or rows of a list | [`--entries`](docs/recipes/reading.md#a-list-as-a-table) |
| get HTML, the links or a screenshot | `--formats html`, `links` or `screenshot` |
| do something first: close a dialog, load more, search | `--actions click=.load-more` ([all of them](docs/design/actions.md)) |
| read a page behind a login | [`--session`](docs/recipes/reading.md#a-page-behind-a-login) |

`webb help scrape` lists every option.

### Read a site

```bash
webb crawl https://quotes.toscrape.com --limit 20 --output quotes
```

reads what is below the start address, from the sitemap and from links, and writes one file per page. Without `--output` it prints one JSON object per page, [for a search index or a model](docs/recipes/reading.md#a-site-for-a-search-index-or-a-model).

### Run a server

```bash
webb serve
```

listens on `http://127.0.0.1:9322`, answers this machine only, and takes what the command line does:

```bash
curl http://127.0.0.1:9322/v1/scrape -d '{"url": "https://quotes.toscrape.com"}'
```

```json
{"url": "https://quotes.toscrape.com", "status": 200, "title": "Quotes to Scrape", "markdown": "# [Quotes to Scrape](https://quotes.toscrape.com/)\n\n…"}
```

[Everything the API has](docs/design/api.md), [programs in Python, JavaScript and TypeScript](docs/recipes/programs.md), and how to [run it as a service](docs/install.md#running-as-a-service). To reach it from other machines, give it a token, which they then send with each request:

```bash
export WEBB_TOKEN=$(openssl rand -hex 32)
echo $WEBB_TOKEN
webb serve --listen 0.0.0.0:9322
```

### Watch pages

A [server](#run-a-server) keeps reading what you name, and tells you what changed. Start it with a place to tell it to, such as a topic of [ntfy](https://ntfy.sh), whose app shows messages on a phone:

```bash
WEBB_NOTIFY_PHONE=ntfy://ntfy.sh/my-topic webb serve
```

In a second terminal, send a first message there, and name a page and how often to read it:

```bash
webb destination test phone
webb monitor add pricing https://example.com/pricing --schedule "every 30m" --notify phone
```

You get a message when the page has changed, and `webb changes` shows it:

```
2026-12-01 09:30  pricing  changed  Plans and prices
  https://example.com/pricing

  Plans and prices > Pro
  - $20 a month
  + $25 a month
```

Whoever knows a topic of ntfy can read along, so take a name that nobody guesses. Email, Slack, Telegram, Discord, Gotify, signed webhooks and [any service Apprise knows](docs/recipes/watching.md#to-any-other-service) are [named the same way](docs/design/notifications.md#destinations).

| To | Add |
|---|---|
| watch a whole site, with its new and removed pages | `--site` |
| follow the price of a product, and whether it is there | [`--product`](docs/recipes/watching.md#a-price-falls-or-a-product-is-back) |
| compare only a value, by its CSS selector | `--fields version=.version` |
| be told only of what you wait for | `--product --notify-when "price falls by 5%"` ([conditions](docs/design/monitoring.md#conditions)) |
| compare the posts, releases or jobs in a list | [`--entries`](docs/recipes/watching.md#a-new-job-offer-or-anything-else-in-a-list), and [its prices](docs/recipes/watching.md#a-price-in-a-list-of-products) |
| see where on the page a change is, in a picture beside the text | [`--notify-screenshot`](docs/recipes/watching.md#see-where-on-the-page-it-is) |
| compare what a page looks like, and be sent a picture of it | [`--formats screenshot`](docs/recipes/watching.md#a-chart-a-map-or-a-design-changes) |
| read what changed in a feed reader | [`/v1/changes.atom`](docs/recipes/watching.md#in-a-feed-reader) |
| try it before it is written | `--dry-run` |

A page that cannot be read is told of as that, never as a change. Monitors can be [kept in a file, in Git](docs/recipes/watching.md#monitors-in-a-file-kept-in-git), your watches in changedetection.io [become such a file](docs/recipes/watching.md#coming-from-changedetectionio), and a program can [follow the changes](docs/recipes/programs.md). For a server on another machine, `WEBB_SERVER` holds its `https` address and `WEBB_TOKEN` its token. [How monitoring works](docs/design/monitoring.md).

### Give it to an AI assistant

```bash
claude mcp add webb -- webb mcp
```

adds webb to Claude Code; [other assistants](docs/mcp.md) take one line or a few. The assistant can then read pages, find them on a site and read whole sites. It is told when a page could not be read, and it reaches the public internet only, unless you allow more. With `--server`, it can also [watch pages](docs/mcp.md#let-it-watch-pages) for you.

A [server](#run-a-server) answers assistants too, at `/mcp`: those [in a browser, on a phone or in a container](docs/mcp.md#by-the-address-of-a-server) need its address and its token.

### Ask a language model

webb needs none. With a key of your own, at Anthropic, at a provider with an API like OpenAI's, or with a model on your machine, it can answer a question about a page and say which changes matter to you:

```bash
export WEBB_MODEL_URL=https://api.anthropic.com WEBB_MODEL=claude-opus-5-6 WEBB_MODEL_KEY=…
webb scrape https://quotes.toscrape.com --ask "Who is quoted here more than once?"
webb monitor add pricing https://example.com/pricing --schedule "every 1h" --notify phone \
  --notify-about "a price or what a plan includes changes; not new customer quotes" --notify-summary
```

It is asked only where you say so, and never decides whether a page changed. What it says is marked with its name, and a change it finds unimportant is kept with the reason. For monitors, the server has the three variables in its environment ([what it is given, and what it may cost](docs/design/language-models.md)).

### When a page cannot be read

```
webb: https://example.com/members: refused: example.com refused the request: status 403
```

The word after the address is one of a [short list](docs/design/reading.md#failures), and the exit status is 1, so that a program can rely on both. webb says who it is, and some sites are closed to it. [What you can have it do about that](docs/recipes/reading.md#when-a-site-refuses).

## Documentation

- [Guide](docs/guide.md): from nothing to a message when a page changes
- [Recipes](docs/recipes/README.md): prices, releases, logins, a search index, webhooks, clients
- [Vision](docs/vision.md): what webb is for, and what it is not
- [Architecture](docs/architecture.md) and [design documents](docs/design/README.md)
- [Decision records](docs/adr/README.md)
- [Roadmap](docs/roadmap.md) and [changelog](CHANGELOG.md)
- [Contributing](CONTRIBUTING.md) and [security policy](SECURITY.md)
