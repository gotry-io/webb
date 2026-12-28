# Vision

## The problem

Programs and people need what web pages say: once, as clean text for a program or a model, and again and again, because a price, a policy, a document or a listing changes. Two kinds of tools serve them.

- **Readers** turn a page or a site into Markdown on request. They forget it afterwards. Those that also watch pages keep that for their hosted service.
- **Watchers** check pages on a schedule and tell a person. They read one page at a time, and are built around their own web interface rather than for the programs that use what they find.

Whoever needs both runs two systems that disagree about what a page says.

## What webb is

webb reads the web for you, once or continuously, in one program you run yourself.

- **Read:** a page as Markdown, HTML, links or a screenshot; a list of pages; a whole site.
- **Keep reading:** the same pages and sites on a schedule, telling a program or a person what changed.

What can be read once can be monitored with the same options, and both give the same answer.

## Who it is for

- Developers who feed web content to a product, a search index or a model, and want it on their own machine.
- People who watch pages that matter to them and prefer a command and a message to a web console.
- AI assistants, which use webb as a tool.

## What sets it apart

1. **One program for both.** Crawl a site, then keep watching it, with one set of options and one API.
2. **All of it is yours to run.** Every feature is in the open source program. Nothing is kept for a hosted service, and webb sends nothing to anyone but the sites it reads, and the destinations and the language model you name.
3. **It says when it could not read.** A refusal, a challenge page, an error page or an empty shell is a failure with a name, never content and never "nothing changed".
4. **Changes you can trust.** A change counts once a second read confirms it. Its notification is retried until it is delivered, and the original page is kept as evidence.
5. **Easy to build on.** The command line, the API and the MCP server take the same options under the same names, so what was tried in a terminal can be copied into a program.

## Scope

| In | Out |
|---|---|
| Pages, sites, feeds, documents and e-books | An index of the web, or web search of its own |
| Pages rendered in Chromium, screenshots, page actions, your own login, your own ways past a refusal ([ADR 0005](adr/0005-honest-client.md)) | Proxies and solvers that come with webb, a browser changed to deceive |
| Monitors, conditions, notifications to programs and people | A web console ([ADR 0003](adr/0003-no-web-console.md)) |
| Language models as an option, with your own key ([ADR 0007](adr/0007-optional-language-models.md)) | Features that work only with a language model |
| One user or team per server | Accounts, tenants and billing |

## Constraints

- One executable without a separate database, queue or cache. Chromium is needed only for pages that need it.
- Comfortable on a small server or a Raspberry Pi: at rest, without a browser, under 50 MB of memory, and about 60 MB more once it has read a PDF.
- Linux and macOS, on amd64 and arm64.
