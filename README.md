# webb

> webb reads the web for you, once or continuously. It turns pages and whole sites into clean Markdown, watches them for you, and tells you what changed. One program, on your own machine.

```bash
webb scrape https://example.com/pricing            # a page as Markdown
webb crawl https://docs.example.com --output docs  # a site as a folder of Markdown files
webb map https://example.com                       # every address of a site
webb serve                                         # the same over HTTP, and pages watched for you
webb changes                                       # what changed on them
webb mcp                                           # the same for an AI assistant
```

- **Reads the whole page.** A page with scripts is read twice, with a plain request and in your Chrome or Chromium, and you get the fuller answer. Many pages look finished without their scripts and are not.
- **Reads documents as well.** PDF, Word, Excel and PowerPoint files, CSV and feeds become Markdown like any page.
- **Says when it could not read.** A refusal, a challenge page or an error is a failure with a name, never passed off as content.
- **Tells of changes, not of noise.** A page that differs is read a second time, and only what both readings say is told: to a webhook, by email, or to Slack, Telegram, Discord or ntfy.
- **Polite by default.** webb names itself, follows `robots.txt` when it crawls, spaces its requests and keeps `Retry-After`.
- **The same in a terminal and in a program.** The command line and the [HTTP API](docs/design/api.md) take the same options under the same names.
- **Yours.** One executable without a database server, a queue or an account. It sends nothing to anyone but the sites you name, and a [language model](#ask-a-language-model) only where you ask one.

Status: **in development** ([roadmap](docs/roadmap.md)). What is above works today.

A [GoTry](https://gotry.io) project, licensed under [Apache-2.0](LICENSE).

## Install

There is no release yet. With [Go](https://go.dev/dl/) installed:

```bash
go install github.com/gotry-io/webb/cmd/webb@latest
```

webb uses the Chrome or Chromium it finds on the machine for pages with scripts. Without one, it reads what the server sends.

With Docker, as a server that has Chromium in it:

```bash
git clone https://github.com/gotry-io/webb && cd webb
docker build --tag webb .
```

[Installing and running webb](docs/install.md) says how to start it, and how to run webb as a service, update it and back it up.

## Use

### Read a page

```bash
webb scrape https://example.com/pricing
```

prints the page's main content as Markdown, without its header, navigation and footer.

| To | Add |
|---|---|
| take only some elements, or leave some out | `--include ".plan"`, `--exclude ".banner"` |
| get something else | `--formats html`, `raw`, `links` or `screenshot`; several give JSON |
| wait for something to appear | `--wait-for ".price"` |
| do something first: close a banner, load more, search | `--actions click=.load-more` ([all of them](docs/design/actions.md)) |
| read a page behind a login | `--session work.json`, after `webb session login https://app.example.com --output work.json` ([how](docs/design/sessions.md)) |
| take the page with its frame | `--content all` |

Take the values a program needs, by selectors:

```bash
webb scrape https://example.com/pricing --fields price=.price --fields buy=a.buy@href
```

```json
{"buy":"https://example.com/buy/pro","price":"$20"}
```

`--entries` takes a list, such as a blog's posts, and `--entries '{}'` what a feed or a sitemap lists ([rules](docs/design/extraction.md)).

### Read a site

```bash
webb crawl https://docs.example.com/guide --limit 500 --output guide
```

reads what is below the start address, from the sitemap and from links, and writes one file per page. Without `--output` it prints one JSON object per page. `--scope host`, `--include-paths` and `--max-depth` say how far it goes.

`webb help <command>` lists every option. Results go to standard output and problems to standard error, and the exit status is 1 when something could not be read.

### Run a server

```bash
webb serve
```

listens on `http://127.0.0.1:9322` and answers this machine only. To reach it from others, give it a token:

```bash
WEBB_TOKEN=$(openssl rand -hex 32) webb serve --listen 0.0.0.0:9322
```

Read a page:

```bash
curl http://127.0.0.1:9322/v1/scrape -d '{"url": "https://example.com/pricing"}'
```

```json
{"url": "https://example.com/pricing", "status": 200, "title": "Pricing", "markdown": "# Pricing\n\n…"}
```

Read a site, or a list of pages with `urls` in place of `url`:

```bash
curl http://127.0.0.1:9322/v1/crawls -d '{"url": "https://docs.example.com/guide", "limit": 500}'
curl http://127.0.0.1:9322/v1/crawls/<id>/pages
```

A crawl goes on after the server is restarted. The server reads the public internet only, unless you allow more (`--allow-host`, `--allow-private`). [Everything the API has](docs/design/api.md). The server describes it in OpenAPI at `/v1/openapi.json`, to generate a client from ([how](docs/design/openapi.md)).

### Watch pages

A [server](#run-a-server) keeps reading what a monitor names, and tells what changed:

```bash
webb monitor add pricing https://example.com/pricing --schedule "every 30m" --notify team
webb changes
```

```
2026-12-01 09:30  pricing  changed  Plans and prices
  https://example.com/pricing

  Plans and prices > Pro
  - $20 a month
  + $25 a month
```

`team` is a name for a place that the server knows, such as `WEBB_NOTIFY_TEAM=ntfy://ntfy.sh/my-topic` in its environment ([where changes can be sent](docs/design/notifications.md)).

| To | Add |
|---|---|
| watch a whole site, with its new and removed pages | `--site` |
| compare only a value, or the posts, releases or jobs in a list | `--fields price=.price`, [`--entries`](docs/design/extraction.md#entries) |
| be told only of what you wait for | `--notify-when "price falls by 5%"` ([conditions](docs/design/monitoring.md#conditions)) |
| check at other times | `--schedule "every 15m from 8:00 to 18:00 on weekdays"`, `"daily at 9:00"` or a cron expression, and `--timezone Europe/Berlin` |
| try it before it is written | `--dry-run` |

`webb monitor check pricing` checks now and says what it found. `list`, `show`, `pause`, `resume` and `delete` do what they say. A page that cannot be read is told of as that, never as a change.

To keep monitors in Git, write them into a file:

```yaml
monitors:
  pricing:
    urls: [https://example.com/pricing]
    schedule: every 30m
    notify: [team]
```

```bash
webb monitor apply monitors.yaml --dry-run  # says what would change
webb monitor apply monitors.yaml
```

A file takes [everything the API does](docs/design/cli.md#monitors-in-a-file), and `webb monitor show pricing` prints a monitor as one.

Your watches in changedetection.io become such a file. It says at each monitor what came over differently and what did not ([how](docs/design/import.md)):

```bash
webb import changedetection backup.zip > monitors.yaml
```

Programs get [signed webhooks](docs/design/notifications.md#webhooks), follow `webb changes --follow --json`, or use the API:

```bash
curl -X PUT http://127.0.0.1:9322/v1/monitors/pricing -d '{"urls": ["https://example.com/pricing"], "schedule": "every 30m"}'
curl "http://127.0.0.1:9322/v1/changes?last=20"
```

The commands ask the server on this machine. `--server` or `WEBB_SERVER` names another, and `WEBB_TOKEN` holds its token. [How monitoring works](docs/design/monitoring.md).

### Give it to an AI assistant

```bash
claude mcp add webb -- webb mcp
```

adds webb to Claude Code; [other assistants](docs/mcp.md) take one line or a few. The assistant can then read pages, find them on a site and read whole sites. It is told when a page could not be read, and it reaches the public internet only, unless you allow more. With `--server`, it can also [watch pages](docs/mcp.md#let-it-watch-pages) for you.

### Ask a language model

webb needs none. With a key of your own, at Anthropic, at a provider with an API like OpenAI's, or with a model on your machine, it can answer a question about a page and say which changes matter to you:

```bash
export WEBB_MODEL_URL=https://api.anthropic.com WEBB_MODEL=claude-opus-5-6 WEBB_MODEL_KEY=…
webb scrape https://example.com/pricing --ask "The plans, with their monthly price in dollars"
webb monitor add pricing https://example.com/pricing --schedule "every 1h" --notify team \
  --notify-about "a price or what a plan includes changes; not new customer quotes" --notify-summary
```

It is asked only where you say so, and never decides whether a page changed. What it says is marked with its name, and a change it finds unimportant is kept with the reason. For monitors, the server has the three variables in its environment ([what it is given, and what it may cost](docs/design/language-models.md)).

### When a page cannot be read

```
webb: https://example.com/members: refused: example.com refused the request: status 403
```

The word after the address is one of a [short list](docs/design/reading.md#failures) that programs can rely on. webb does not disguise itself or solve CAPTCHAs, so some sites stay closed to it ([why](docs/adr/0005-honest-client.md)).

## Documentation

- [Guide](docs/guide.md): from nothing to a message when a page changes
- [Recipes](docs/recipes/README.md): prices, releases, logins, a search index, webhooks, clients
- [Vision](docs/vision.md): what webb is for, and what it is not
- [Architecture](docs/architecture.md) and [design documents](docs/design/README.md)
- [Decision records](docs/adr/README.md)
- [Roadmap](docs/roadmap.md) and [changelog](CHANGELOG.md)
- [Contributing](CONTRIBUTING.md) and [security policy](SECURITY.md)
