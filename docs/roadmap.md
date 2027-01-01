# Roadmap

| Milestone | Status |
|---|---|
| [M1 Read](#m1-read) | done |
| [M2 Keep reading](#m2-keep-reading) | in progress |
| [M3 Easy to start](#m3-easy-to-start), first release | in progress |
| [M4 Pages that need more](#m4-pages-that-need-more) | in progress |
| [M5 Language models](#m5-language-models) | in progress |

## M1 Read

Pages and sites, from the command line and over the API.

- [x] Scrape a page: Markdown, HTML, the page as it was sent, links, metadata; main content; include and exclude selectors
- [x] Named failures: refusals, challenge pages, error pages, empty shells
- [x] Map a site from its sitemaps and links; crawl it with limits, path rules and `robots.txt`
- [x] Pages with scripts read both plainly and in Chromium, the fuller answer given; waiting, screenshots, mobile and viewport
- [x] The [HTTP API](design/api.md) for pages, maps and crawls of a site or a list; crawls that outlive a restart
- [x] [Documents](design/documents.md) as Markdown: PDF, Word, Excel, PowerPoint, OpenDocument, RTF, e-books
- [x] Feeds (RSS, Atom, JSON Feed) as Markdown and links
- [x] [A file](design/cli.md#a-file) from the disk or from standard input
- [x] The content of a page's own [frames](design/reading.md#frames), and a link in the place of the others

Done when everything the command line reads can be read over the API, and a crawl of 1,000 pages survives a restart in the middle.

## M2 Keep reading

- [x] [Values and entries](design/extraction.md) by selector or JSON path, and those of feeds, sitemaps and `llms.txt`
- [x] Monitors on pages and sites, with cron or plain schedules in a time zone
- [x] Changes confirmed by a second read, with differences by line and by field, and new entries of a list
- [x] What a page must hold to count as read, for pages that load in parts
- [x] Signed webhooks in order, retried for three days; changes also readable in order over the API
- [x] Messages by email, Slack, Telegram, Discord, ntfy and Gotify, holding the change itself
- [x] A message when a monitor cannot read its page, and when it can again
- [x] Monitors as [files](design/cli.md#monitors-in-a-file), applied with one command; commands to write and check them, and to read what changed
- [x] Entries of a list that changed or left it, and those that come to meet a condition
- [x] Any other service by way of an [Apprise server](design/notifications.md#any-other-service)
- [x] A [feed](design/notifications.md#a-feed) of what changed
- [x] A [message](design/crawling.md#its-end) when a crawl has ended
- [x] [A copy](design/cli.md#a-copy-of-its-data) of the data directory while the server runs
- [x] [Scripts and styles](design/reading.md#what-is-kept-of-a-page) of pages kept for the next ones, as their sites allow

Done when a monitor of 100 pages runs for a week without a false alarm on pages that did not change.

## M3 Easy to start

- [x] [MCP server](design/mcp.md) that reads pages, maps and crawls
- [x] Its [tools for monitors](design/mcp.md#monitors)
- [x] The same from a server [by its address](design/mcp.md#by-address)
- [x] A description of the API in OpenAPI, checked against the server
- [x] A [library for TypeScript](design/typescript.md) made from it, which comes to npm with the first release
- [x] Install script, Homebrew formula, container image, signed release archives, all made by [one workflow](design/release.md)
- [ ] [Website](design/website.md) with a guide, the API reference and recipes: made by a program, and not published yet
- [ ] First public release

Done when a new user has a page's Markdown a minute after finding the project, and a monitor's message within five.

## M4 Pages that need more

- [x] [Page actions](design/actions.md): click, go through tabs, type, select, press, scroll, wait
- [x] [Sessions](design/sessions.md): log in once, use the session in requests, crawls and monitors
- [x] [Conditions](design/monitoring.md#conditions): notify only when a value rises, falls, or has a text or a pattern
- [x] [Lines](design/reading.md#lines) that count and lines that do not, [a part of a value](design/extraction.md#a-part-of-a-value), and conditions on [what was added](design/monitoring.md#what-was-added)
- [x] [Hours](design/monitoring.md#hours): times of day and days of the week in which a monitor runs
- [x] [Differences between screenshots](design/screenshots.md)
- [x] A change of a text or a value [shown on a picture of the page](design/screenshots.md#beside-a-change-of-what-a-page-says)
- [x] [Import from changedetection.io](design/import.md)
- [x] [Products](design/products.md): name, price, currency and availability without a rule for each shop
- [x] A [proxy](design/reading.md#proxies) for a page or a monitor, by name
- [x] [Several ways out](design/refusals.md#several-ways-out) for a page that refuses
- [x] [The browser's own name](design/refusals.md#the-browsers-own-name) for one, where its user asks for it
- [ ] [A solver](design/refusals.md#a-solver-of-the-users-own) of the user's for its challenges
- [x] [Consent banners](design/consent.md) left out of texts and pictures, and not answered
- [x] Markdown [without the addresses](design/reading.md#addresses-in-the-markdown) of links or of images
- [x] Requests with [a method and a body](design/reading.md#forms-and-search-apis)
- [x] [Hosts kept out](design/reading.md#keeping-hosts-out) of a page: trackers, advertisements, and what else its reader does not need

## M5 Language models

- [x] [Answers about a page](design/language-models.md#a-page-once) by schema or prompt, and summaries, with the user's own key
- [x] [Changes](design/language-models.md#a-monitor) summarized, and judged by what the user wrote
- [x] A trial with Ollama and with llama.cpp's server
- [ ] A trial with a key at Anthropic and at OpenAI
