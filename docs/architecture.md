# Architecture

webb is one executable. It reads a page or a site when asked, and, as a server, keeps reading on a schedule.

```
  webb scrape | crawl | map          webb serve                     webb mcp
            |                HTTP API, MCP, schedules              tools over stdio
            |                          |                                 |
            +--------------+-----------+---------------+-----------------+
                           |                           |
                      reading a site              monitoring
                  (robots, sitemaps, links)   (compare, confirm, notify)
                           |                           |
                           +-------------+-------------+
                                         |
                                  reading a page
                              /          |          \
                          fetch      Chromium      content
                      (every request) (when needed) (Markdown, links, ...)
```

- **Reading a page** takes an address and options, and gives formats and values or a named failure. It holds no state. [design/reading.md](design/reading.md)
- **Reading a site** finds addresses in the sitemap and in links, and reads each page. [design/crawling.md](design/crawling.md)
- **Monitoring** repeats either on a schedule, compares with what it holds, confirms and notifies. [design/monitoring.md](design/monitoring.md)
- **A language model** of the user's own is asked about a page or a change where a request or a monitor says so, and by nothing else. [design/language-models.md](design/language-models.md)
- **The command line** runs reading in its own process, and talks to a server for monitors. [design/cli.md](design/cli.md)
- **The server** offers all of it over HTTP and keeps crawls and monitors on disk. [design/api.md](design/api.md)
- **AI assistants** have it as tools, from a program on their machine or from the server by its address. [design/mcp.md](design/mcp.md)

## Rules that hold everywhere

1. **A failure is never content.** What could not be read is a failure with a [code](design/reading.md#failures): not an empty page, not the error page's text, not "nothing changed".
2. **One way out.** Every request webb or its browser makes goes through one component, which spaces requests to a host, keeps `Retry-After`, and refuses addresses the process may not reach ([ADR 0006](adr/0006-addresses-it-may-reach.md)). A webb server that a command talks to, and a language model, are asked through it too, each by a client that reaches the one host its user named.
3. **One way to read.** A command, an API request, a crawl and a monitor read a page through the same code with the same options.
4. **webb does not hide by itself.** It names itself, and does otherwise only where its user asks for it by the page ([ADR 0005](adr/0005-honest-client.md)).
5. **Everything has a bound.** Bodies, pages, redirects, queues, time and stored history each have a limit. Reaching one is reported, never silent.
6. **Secrets stay secret.** Tokens, passwords, sessions and the headers and bodies a user sends never appear in logs, errors, results or notifications.

## Storage

A server keeps everything in one SQLite database, `webb.db` in its data directory: crawls, their pages, monitors, checks, changes and deliveries, and how much a language model was used on each day. What pages said is compressed with zstd. Screenshots are kept as they were taken, each once for all that name it.

- The directory can be read by its user only. One server uses it at a time.
- Crawls continue after a restart where they stopped.
- A crawl is kept for 24 hours after it ended. A monitor's history is kept for as long as the monitor says and up to [a size](design/monitoring.md#history), and the originals a change refers to stay with it.
- The space of what is deleted is given back to the disk.
- Beside the database are [scripts and styles](design/reading.md#what-is-kept-of-a-page) of pages, as their sites allow. They are there to spare loading them again, and can be deleted at any time.
- [Sessions](design/sessions.md#it-is-a-credential) are logins and are not encrypted, so a copy of the directory is one of them too.
- The commands `scrape`, `crawl` and `map` store nothing, but for the file of a session they were given, in which they keep what the site renewed.

## Security

- **Input is untrusted:** addresses, options, pages, sitemaps and documents. Each is parsed within limits, and [what is made of it](design/reading.md#limits) has one too. Characters that would do something to a terminal are [dropped](design/reading.md#characters) where a text is made. A page's content is data and is never executed outside Chromium, and Chromium starts with a fresh profile, sandboxed. No page [starts another program](design/reading.md#chromium).
- **The server** listens on loopback, or elsewhere with a token, for the API and for assistants alike. Tokens are compared in constant time.
- **A session** is sent to the hosts its user named and to no other, whatever its cookies allow ([ADR 0010](adr/0010-a-session-is-for-named-hosts.md)).
- **Webhooks** are signed with their destination's secret. They and every other notification go only where a request may go, or where the server's environment says.
- **What webb sends out:** requests to the sites it is asked to read, notifications to the destinations its user names, and what a page says or what changed on it to the language model its user named, for the requests and monitors that ask for one. There is no telemetry and no update check. The browser it starts sends what its pages ask for and nothing of its own; for [one that runs elsewhere](install.md#a-browser-elsewhere), that is up to who starts it.

Reporting a problem: [SECURITY.md](../SECURITY.md).

## Technology

| Layer | Choice |
|---|---|
| Language | Go, without cgo; the version is in `go.mod` |
| HTTP | The standard library |
| HTML | `golang.org/x/net/html`, `github.com/andybalholm/cascadia` for what a selector asks of an element |
| Markdown | `github.com/JohannesKaufmann/html-to-markdown` goes through the page; blocks, links and signs are webb's own ([why](design/reading.md#who-writes-it)). For rules that look at Markdown, `github.com/yuin/goldmark` makes a page of it ([why](design/extraction.md#markdown)) |
| Documents | PDFium in WebAssembly, `github.com/klippa-app/go-pdfium` with `github.com/tetratelabs/wazero`; `github.com/xuri/excelize` ([why](design/documents.md#why-pdfium)) |
| Browser | Chromium over the DevTools protocol, `github.com/chromedp/chromedp` |
| Storage | SQLite through `modernc.org/sqlite`; `github.com/klauspost/compress` for zstd, in the files of scripts too, and for screenshots in memory |
| Monitors in files | YAML through `go.yaml.in/yaml` ([why](design/cli.md#monitors-in-a-file)) |
| Language models | Two small HTTP APIs over the standard library; `github.com/santhosh-tekuri/jsonschema` for their answers ([why](design/language-models.md#how-it-is-asked)) |
| Website | A module of its own over the standard library, with goldmark for its Markdown ([why](design/website.md#why-a-program-of-our-own)) |
| Library for TypeScript | `node:http`, and no package. TypeScript and `@types/node` build and check it ([why](design/typescript.md#the-package)) |
| Checks | `gofmt`, `go vet`, `staticcheck`, `go test -race`; `github.com/santhosh-tekuri/jsonschema` for the API's description ([why](design/openapi.md#the-validator)) |

A dependency beyond this table needs a reason, a permissive license compatible with Apache-2.0 (MIT, BSD, ISC, Apache-2.0 or MPL-2.0), and a line here.

## Packages

| Package | Owns |
|---|---|
| `cmd/webb` | The command line, and putting the parts together |
| `internal/clock` | The current time, the only place that reads it, and waiting for something new |
| `internal/chars` | Which characters a text from outside may hold |
| `internal/pattern` | A text or a regular expression that is looked for in a line or a value |
| `internal/meant` | Which name a mistyped one stands for |
| `internal/failure` | The codes of failures and of warnings, and which words of a message are webb's |
| `internal/wire` | Requests as JSON: read strictly, with durations as text |
| `internal/address` | Which addresses may be reached, and the one form each is written in |
| `internal/fetch` | Every HTTP request, and every other connection: spacing, redirects, limits, and telling a refusal from a page |
| `internal/browser` | Chromium: finding or connecting to it, loading a page, acting on it, screenshots; the scripts kept for the next page |
| `internal/content` | Turning a response into Markdown, HTML, links and metadata |
| `internal/document` | Turning PDF and Office documents, e-books, CSV files, feeds and Markdown into HTML pages; the lists in feeds and sitemaps |
| `internal/extract` | Values and lists of entries by rules, and what a page says of its product |
| `internal/session` | Logins as they are kept: their form, their files, which host gets what, and what a site changed in one |
| `internal/model` | The user's language model: asking it, checking its answers, and what it may use; the questions about pages and changes |
| `internal/scrape` | Reading one page: options, the choice between a request and Chromium, formats and values |
| `internal/site` | Reading a site: `robots.txt`, sitemaps, links, order and limits |
| `internal/diff` | Where two sequences differ, for texts by line and pictures by row |
| `internal/picture` | Screenshots: where two differ, what two of three agree on, and the one a person is shown |
| `internal/compare` | Whether a page has changed, the difference, and where on a picture of the page it stands |
| `internal/condition` | What a monitor's user waits for: conditions on values and texts |
| `internal/number` | The numbers in what programs and people write |
| `internal/schedule` | When a check is due: phrases and cron expressions in a time zone |
| `internal/notify` | Telling programs and people: destinations, messages, signatures, mail, pauses between attempts |
| `internal/store` | The data directory; the only package that touches the database |
| `internal/monitors` | Monitors: checking their pages when they are due, keeping what changed, telling it |
| `internal/crawls` | Crawls that run on a server: starting, going on after a restart, cancelling, telling of their end, expiring |
| `internal/api` | The HTTP API |
| `internal/file` | Monitors in files: reading YAML as strictly as the API reads JSON, with the line of each mistake, and writing it |
| `internal/changedetection` | A backup of changedetection.io, turned into monitors for a file |
| `internal/client` | The API as one who asks it: the server a command or an assistant talks to, or the one it runs in |
| `internal/apitest` | A server and a page to watch, for the tests of what talks to one |
| `internal/mcp` | The MCP server, over standard input and output and by address: the protocol, the tools, and long answers in parts |
| `clients/typescript` | The API for programs in TypeScript, and the generator of the part that its description decides ([design/typescript.md](design/typescript.md)) |
| `packaging` | What a release is made of beside the program ([design/release.md](design/release.md)) |
| `website` | The program that writes the website, a module of its own ([design/website.md](design/website.md)) |

`internal/lint` checks the boundaries: only `internal/clock` reads the time, only `internal/fetch` makes requests and opens connections, but for the one to a browser, only `internal/store` opens the database, and only `cmd/webb` puts the parts together.
