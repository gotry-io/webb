# webb

> webb reads the web for you, once or continuously. It turns pages and whole sites into clean Markdown, and is being built to keep watching them and tell you what changed. One program, on your own machine.

```bash
webb scrape https://example.com/pricing            # a page as Markdown
webb crawl https://docs.example.com --output docs  # a site as a folder of Markdown files
webb map https://example.com                       # every address of a site
webb serve                                         # the same over HTTP
webb mcp                                           # the same for an AI assistant
```

- **Reads the whole page.** A page with scripts is read twice, with a plain request and in your Chrome or Chromium, and you get the fuller answer. Many pages look finished without their scripts and are not.
- **Reads documents as well.** PDF, Word, Excel and PowerPoint files, CSV and feeds become Markdown like any page.
- **Says when it could not read.** A refusal, a challenge page or an error is a failure with a name, never passed off as content.
- **Polite by default.** webb names itself, follows `robots.txt` when it crawls, spaces its requests and keeps `Retry-After`.
- **The same in a terminal and in a program.** The command line and the [HTTP API](docs/design/api.md) take the same options under the same names.
- **Yours.** One executable without a database server, a queue or an account. It sends nothing to anyone but the sites you name.

Status: **in development** ([roadmap](docs/roadmap.md)). What is above works today. Next are monitors: the same pages on a schedule, with confirmed changes sent to a webhook, by email or to a chat.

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
| read a page behind a login | `--headers "Cookie: session=…"` |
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

A crawl goes on after the server is restarted. The server reads the public internet only, unless you allow more (`--allow-host`, `--allow-private`). [Everything the API has](docs/design/api.md).

### Give it to an AI assistant

```bash
claude mcp add webb -- webb mcp
```

adds webb to Claude Code; [other assistants](docs/mcp.md) take one line or a few. The assistant can then read pages, find them on a site and read whole sites. It is told when a page could not be read, and it reaches the public internet only, unless you allow more.

### When a page cannot be read

```
webb: https://example.com/members: refused: example.com refused the request: status 403
```

The word after the address is one of a [short list](docs/design/reading.md#failures) that programs can rely on. webb does not disguise itself or solve CAPTCHAs, so some sites stay closed to it ([why](docs/adr/0005-honest-client.md)).

## Documentation

- [Vision](docs/vision.md): what webb is for, and what it is not
- [Architecture](docs/architecture.md) and [design documents](docs/design/README.md)
- [Decision records](docs/adr/README.md)
- [Roadmap](docs/roadmap.md) and [changelog](CHANGELOG.md)
- [Contributing](CONTRIBUTING.md) and [security policy](SECURITY.md)
