# Design documents

| Document | Topic |
|---|---|
| [reading.md](reading.md) | Reading a page: requests, Chromium, main content, formats, failures |
| [actions.md](actions.md) | What is done to a page before it is read: click, fill, scroll, wait |
| [sessions.md](sessions.md) | Pages behind a login: where a session comes from, where it is sent, when it has run out |
| [documents.md](documents.md) | PDF and Office documents, CSV files and feeds as pages |
| [extraction.md](extraction.md) | Values and lists of entries by rules |
| [crawling.md](crawling.md) | Reading a site: sitemaps, links, `robots.txt`, limits |
| [monitoring.md](monitoring.md) | Schedules, changes, confirmation, history |
| [language-models.md](language-models.md) | A model of the user's own: questions about a page, summaries, which changes matter, what it may cost |
| [notifications.md](notifications.md) | Destinations, messages, signed webhooks, attempts |
| [api.md](api.md) | The HTTP API: operations, options, answers, errors |
| [openapi.md](openapi.md) | The API's description in OpenAPI: how it is kept true, what tools make of it |
| [cli.md](cli.md) | The command line |
| [import.md](import.md) | Coming from changedetection.io: what becomes of each option of a watch |
| [mcp.md](mcp.md) | The MCP server: tools for AI assistants, long answers, what a page may do |
| [release.md](release.md) | Releases: what one consists of, how it is built, signed and kept current; the container image |
| [website.md](website.md) | The website: a draft of how it is made from the documents and the API's description |

A design is written before its code. What is built already is in the [roadmap](../roadmap.md).
