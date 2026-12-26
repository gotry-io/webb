# Changelog

User-visible changes by version. Versions follow [Semantic Versioning](https://semver.org).

## [Unreleased]

- `webb scrape` reads pages as Markdown, HTML, links or screenshots. A page with scripts is also read in Chrome or Chromium, and the fuller answer is given. The main content is given by what the page declares: without its menus, dialogs, hidden messages, links to edit it and list of other languages, and with its title.
- The Markdown is what a person would write down of a page. Blocks of code have their language and their lines, without the buttons and line numbers beside them. Formulas are TeX, raised numbers stay raised, a card's link stands on its title, and icons, empty columns and what is said twice are left out.
- A screenshot is of the window, of the whole page with the images it loads as it is scrolled, or of the elements in `include`. What `exclude` names is not to be seen in it, and animations are at their end, so that the same page gives the same picture.
- PDF, Word, Excel and PowerPoint documents, CSV files and RSS, Atom and JSON feeds are read as pages, with their headings, lists, tables and links. `webb scrape` also takes files from the disk, and standard input.
- `--actions` does something to a page before it is read: click, type, choose, press a key, scroll or wait, for pages behind a cookie banner, a "load more" or a search form. A page that goes on where an action ended at its number carries a warning.
- `--headers @file` and `--actions @file` take their values from a file, and `@-` from standard input, so that a key or a password stands on no command line.
- `webb session login` has a person log in once in a window, and `webb session import` takes a login from a `cookies.txt` or from Playwright. Pages, crawls and monitors then read as that person. The login is sent to the hosts named and no others, is renewed as the site renews it, and one that ran out is a failure and never a change. A page that leads to a login without one carries a warning.
- `webb crawl` reads a site from its sitemaps and links, following `robots.txt`, and prints or saves each page.
- `--fields` and `--entries` take values and lists from pages, JSON, feeds, sitemaps and `llms.txt` by CSS selector or JSON path, the same way each time.
- With a language model of your own, at Anthropic, at any provider with an API like OpenAI's, or on your machine, `--ask` answers a question about a page, in words or in the form of a JSON schema, and `--summary` summarizes it. What a model said stands apart from what the page says, with its name and the tokens it used. webb needs none, and asks one only where you say so.
- `webb map` lists a site's addresses.
- What is made of a page or a document is bounded in size, memory and time, whatever its author repeats in it: one that goes over fails as `too_large` or `timeout`. Control characters, with which a page could steer a terminal, are in no output but `raw`.
- `webb serve` offers the same over an HTTP API: pages, maps, and crawls of a site or of a list of addresses, which go on after a restart. `notify` names who is told when a crawl has ended, and `?wait=1m` has a script wait for it.
- `webb backup` copies all that a server keeps into one file while it runs.
- The server describes its API in OpenAPI 3.1 at `GET /v1/openapi.json`, for generating clients.
- Monitors read pages or a site on a schedule and tell what changed, confirmed by a second reading: the text by line, values by name, and new entries of a list. A number that keeps on growing, such as the stars of a repository, is told once a day. A page that is gone, or cannot be read, is told as that. Neither an update of webb nor other options such as `exclude` look like a change of a page, or hide one.
- Monitors compare what pages look like with `"formats": ["screenshot"]`. What moved down is not different, and neither is what two readings disagree about, such as a carousel, which is listed instead. Email, Telegram, Discord, ntfy and services behind Apprise show the page before and after, cut to where it differs.
- A monitor's schedule is an interval, a time of day, or a cron expression, and can keep an interval to some hours and days, as in `every 15m from 8:00 to 18:00 on weekdays`.
- `notify_when` has a monitor tell only of what its user waits for, such as `price falls by 5%`, `price below 500 and stock has 'In stock'` or `page lacks 'Sold out'`. The other changes are recorded and marked.
- `notify_about` has your language model judge each change by what you wrote in plain words, such as `a price or what a plan includes changes; not new customer quotes`, and `notify_summary` puts a sentence or two on each change into the message. A change judged not to matter is recorded with the reason, and one that could not be judged is sent.
- `webb monitor` writes, lists, shows, checks, pauses and deletes a server's monitors from the command line. `webb monitor add` says what its first check found and what the rules took from the page, and `--dry-run` says it without writing the monitor. `webb changes` shows what changed, or follows it for a program with `--follow --json`.
- Monitors can be kept in YAML files. `webb monitor apply` writes them once the server would take them all, `--dry-run` says what would change, and a mistake names its file and line.
- `webb import changedetection` prints a backup of changedetection.io as a file of monitors. Whatever comes over differently, or not at all, is said at the monitor, and no password, token or header is printed. Addresses of services that webb does not write to itself are kept, behind an Apprise server.
- `POST /v1/monitors/{name}/try` checks a monitor without writing it, and says what its conditions make of the page.
- Changes are sent as signed webhooks, by email, and to Slack, Telegram, Discord, ntfy and Gotify, or are read in order over the API. An Apprise server that you run takes them to any other service, such as Matrix, Microsoft Teams or Mattermost. A message about new entries says how many, and each leads to its page. `webb destination list` gives the names a server knows, and `webb destination test` sends one a message to try it.
- `GET /v1/changes.atom` is a feed of what changed, of all monitors or of one, for feed readers. They log in with a password of its own, `WEBB_FEED_TOKEN`, which opens nothing else.
- `webb mcp` gives AI assistants webb as a tool over the Model Context Protocol: `scrape`, `map` and `crawl`, with long answers in parts, and with `--server` five tools for the monitors of a server.
- webb comes as programs for Linux and macOS with an install script, and as a container image that has Chromium and fonts in it and keeps Chromium's sandbox.
