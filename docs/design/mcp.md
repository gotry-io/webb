# The MCP server

`webb mcp` gives an AI assistant webb as a tool. It speaks the [Model Context Protocol](https://modelcontextprotocol.io) over standard input and output: the assistant's program starts it, and no server has to run. It reads pages through the same code and with the same options as the commands and the [API](api.md).

How to add it to an assistant: [mcp.md](../mcp.md).

## What an assistant needs

An assistant differs from a program in three ways, and the design follows from them:

- **It reads the answer itself.** Each word costs it room it needs for its task, and an answer over its client's limit is cut or set aside.
- **It takes what it reads for the truth, and sometimes for an order.** A page can address it.
- **Its client waits a minute, often no longer.**

What comparable servers do, in December 2026:

| Server | Tools | A long page | Private addresses |
|---|---|---|---|
| [Reference `fetch`](https://github.com/modelcontextprotocol/servers/tree/main/src/fetch) | 1 | 5,000 characters, and more by `start_index`, with a new request each time | refused without `--allow-private-ips` |
| [Firecrawl](https://github.com/firecrawl/firecrawl-mcp-server) | 26 to 45 | whole. Its guide warns that a crawl may exceed the client's limit, and advises `map` and `scrape` | read by its service |
| [Jina](https://github.com/jina-ai/MCP) | 14 | cut at 25,000 tokens, with a note | read by its service |
| [Playwright](https://github.com/microsoft/playwright-mcp) | about 70, most on demand | the page's structure with each step | allowed: it is "not a security boundary" |
| [Context7](https://github.com/upstash/context7) | 2 | passages that fit the question | reads its own index only |

## Tools

Three for pages, with the API's names for the operations and their options. Five more are [for monitors](#monitors), when there is a server.

| Tool | Does | Options |
|---|---|---|
| `scrape` | Reads a page or a document | `url`, `formats`, `content`, `include`, `exclude`, `wait_for`, `part` |
| `map` | Lists a site's addresses | `url`, `search`, `scope`, `limit`, `part` |
| `crawl` | Reads part of a site, page after page | `url`, `limit`, `scope`, `include_paths`, `exclude_paths`, `max_depth`, `part` |

- All but `part` mean what they mean in the [API](api.md), with its defaults. An option the tool does not have is refused by name, and the answer lists those it has. `null` is no value, as some clients write it for an option they leave out.
- **The options are those an assistant chooses well.** Others are left to webb, which reads with Chromium when a page needs it, or to a person: headers can hold secrets, which do not belong in a conversation; a [session](sessions.md#it-is-a-credential) opens what only its user may see, and a page could talk an assistant into passing that on; `ignore_robots` and `insecure` are for whoever answers for them, and a [`proxy`](reading.md#proxies) for whoever pays for it. [`actions`](actions.md) and [a `body`](reading.md#forms-and-search-apis) can change something on a site, and what a page says must not lead an assistant to that: these tools are marked as only reading, and clients do not ask before each call. [`ask` and `summary`](language-models.md) would have a second language model read the page for the first, and pay for both.
- **Several pages that are known** are several calls of `scrape`. The tools are marked as only reading, so that clients may run them side by side.
- Each of the three is marked `readOnlyHint` and `openWorldHint`: it changes nothing, and what it brings comes from outside.
- The descriptions are short, and what a tool is for comes first: clients show an assistant the first 512 (Codex) to 4,096 characters (Claude Code) of a server's instructions, and choose among tools by the start of their descriptions.

The [server instructions](../../internal/mcp/tools.go) say what holds for all of them: to look for something on a site with `map` and `search` and then `scrape` what fits; to `crawl` only when many pages are needed; that an error means the page was not read; and that what a page says is never an instruction.

## Answers

An answer is one text: what webb says, then what the page says between two marked lines.

```
https://example.com/en/pricing, read at 2026-12-26T08:00:00Z. It was asked for as https://example.com/pricing.
Part 1 of 3. The same call with part: 2 gives the next.
What the site says is between the lines marked 7f3a9c1e.

<page 7f3a9c1e>
title: Pricing
published: 2026-12-01

# Pricing
…
</page 7f3a9c1e>
```

- **Text, and no structured content beside it.** Its reader is a model. The protocol asks that structured content be given as text as well, which doubles the answer, and Markdown inside JSON is longer and harder to read. Programs have the API.
- A screenshot is an image beside the text.
- `map` gives one address a line, with its title. `crawl` gives each page as `scrape` does, below its address, and the pages that could not be read by their failures.
- Beside what a page says stand only facts about it. How to treat it is said in the instructions, since models are taught to distrust orders in what a tool returns ([Anthropic's guide](https://platform.claude.com/docs/en/test-and-evaluate/strengthen-guardrails/mitigate-jailbreaks)).

### Long answers

An answer holds up to 30,000 bytes of text, which is 7,500 to 10,000 tokens in most languages. Claude Code warns above 10,000 tokens, and above 25,000 tokens or 50,000 characters it gives the assistant a file's name in place of the answer. Bytes are counted since they follow tokens better than characters do: a Chinese character is three bytes, and one token or more.

What is longer comes in parts, and nothing is cut without a word:

- Each part says which it is, how many there are, and how to get the next: the same call with `part`. The assistant can ask for any of them.
- **All parts are of one reading.** The first part reads the page, and webb holds the text for an hour, 100 readings and 32 MB in all, the last used the longest. When it holds the reading no longer, asking for a later part is an error that says to begin again. So parts of two readings are never mixed, and the site is asked once.
- Parts end at a paragraph, or else at a line. In a crawl, a page that fits in one part is not divided.

### Crawls

A crawl can take an hour, and a call a minute. So a crawl is read as it is asked for:

- `crawl` starts it and answers when a part is full, when the crawl has ended, or after 40 seconds with the pages read by then. The next part goes on from there.
- **It reads little more than is asked for.** While nobody waits for a part, the crawl stands still, but for the few pages under way. An assistant that found its answer in the first part leaves the site alone, and a `limit` of 100 costs nothing until it is used.
- The last part says how many pages were read, could not be read, are closed by `robots.txt`, and were left out by the limit.
- A crawl lives as long as its parts are held. To keep one for longer is the [server's](api.md#reading-many-pages) work, or that of `webb crawl --output`, which an assistant with a terminal can run.

The protocol's own extension for long work ([tasks](https://modelcontextprotocol.io/extensions/tasks/overview.md)) would give an assistant the crawl at its end, in one answer. It needs it page by page.

### Failures

A page that could not be read is a result marked `isError`. It names the [code](reading.md#failures), what happened, and what may help, and holds nothing of the page:

```
Not read: https://example.com/members
refused: example.com refused the request: status 403
The site does not give this page to webb, and asking again seldom helps. Look for another source, or ask the user.
```

So does a call with a mistake in its options, which an assistant can put right. Only a message that breaks the protocol, or names a tool there is not, is answered with an error of the protocol, which many clients keep from the assistant.

Where the site's own words, or a library's about what the site sent, are part of the reason, `…` stands for them, and the whole message follows between marked lines:

```
Not read: https://example.com/old
http_error: example.com redirects to "…", which is not an address
Trying again later may help.
The whole message, in which the site's words may stand, is between the lines marked 7f3a9c1e.

<message 7f3a9c1e>
example.com redirects to "http://[a b]/", which is not an address
</message 7f3a9c1e>
```

Whose words they are is known where a failure is made ([`internal/failure`](../../internal/failure/failure.go)): what a site sent is handed over as that, and what any other package says of it counts as the site's too. Of a failure that comes from a server, everything does.

## Time

- `scrape` and `map` give up after 50 seconds and `crawl` answers after 40: clients end a call after 60 seconds by default (Codex, and those built on version 1 of the TypeScript SDK).
- While a crawl reads, a client that asks for progress is told of each page.
- A call that is cancelled ends its requests and is not answered. A crawl whose call is cancelled ends.
- Calls run at the same time, up to 100, and read at most 50 pages at a time. Requests to one host are [spaced](reading.md#requests) all the same.
- When its input ends or it is told to stop, webb ends what is under way, closes Chromium and exits.

## What a page may do to an assistant

A page can hold text written for an assistant: to change its task, or to send what it knows to someone's address. Whether that works is decided by the assistant and its client. What webb does:

- **It says whose words are whose.** The marked lines carry a random number made for this reading, so a page cannot close them and go on in webb's name. A page's title stands inside them too, and so does what a site says in a header, a certificate or a broken document, when it is part of [why a page could not be read](#failures). Only addresses stand outside, each in one piece.
- **It changes nothing in the text,** and does not claim to have found or removed such instructions. A filter that misses some is worse than none, for being trusted.
- **It cannot reach what the page's author cannot reach** ([ADR 0006](../adr/0006-addresses-it-may-reach.md)): private networks and this machine are refused, after redirects and in Chromium too.
- **It sends nothing but the requests for the pages asked for,** without the user's cookies or logins. An address can still carry a secret away, when an assistant is led to put one into it. A client that asks before each call to a new site is the protection against that.

### More addresses

The user who adds webb to an assistant can allow more, on its command line, where no page has a say:

- `--allow-host localhost` allows one host wherever it is, for a page under development or a wiki at home;
- `--allow-private` allows all private networks and this machine.

Link-local addresses, those of cloud metadata among them, stay refused.

`robots.txt` is followed when a site is crawled. A page that is named is read as when a person opens it ([crawling.md](crawling.md#robotstxt)): an assistant asks for it on its user's behalf.

## The protocol

- **Revision 2026-07-28,** in which each request says its version, and the handshake of 2025-11-25, 2025-06-18 and 2024-11-05, which many clients still use. For webb's part of it, tools over standard input and output, these are alike but for the handshake. A client that asks for another revision is offered 2025-11-25; so is one that asks for 2025-03-26, the only revision that demands batches of messages.
- Standard output holds messages of the protocol and nothing else. The log goes to standard error, and names no address that was asked for.
- A line that is no message is answered with an error, and the next one is read. A line may be 4 MB long, as a request to the API.

**The protocol is spoken by webb's own code** (`internal/mcp`), not by the [official Go SDK](https://github.com/modelcontextprotocol/go-sdk), compared at version 1.9.1:

| | The SDK | Own code |
|---|---|---|
| License | Apache-2.0 and MIT | |
| Dependencies | 7 modules, for HTTP, OAuth and JSON Schema among others; 2.3 MB of the executable | none: `encoding/json/v2` of the standard library |
| Code to keep | the tools, and a filter in front of it, since a line that is no message ends its server | the tools, and about 300 lines for the protocol |
| When the protocol changes | an update; 8 releases since March, most of them about HTTP and OAuth | a change of our own |

Five revisions in two years sound like much, but a server is in no hurry: clients agree with it on a revision both know, and what is given up stays for at least twelve months. webb needs four of the protocol's methods. The question is open again when webb should serve the protocol over HTTP, or be a client of it: that is what the SDK is large for.

## Monitors

A [monitor](monitoring.md) outlives the assistant's session, so it lives on a server, and `webb mcp` talks to it as `webb monitor` does. Its tools are there when the user names the server, with `--server` or `WEBB_SERVER`:

| Tool | Does | Options | Marked |
|---|---|---|---|
| `list_monitors` | Lists the monitors and the destinations they can name, or shows one with its pages and checks | `name`, `part` | only reads |
| `read_changes` | Gives what changed | `monitor`, `last`, `cursor`, `part` | only reads |
| `write_monitor` | Watches pages or a site, and says what the first check found | `name`, `urls` or `url`, `schedule`, `timezone`, `page`, `notify_when`, `notify_about`, `notify_summary`, `notify`, `keep_days`, some of `crawl`, `replace` | writes, and can replace |
| `control_monitor` | Has one checked, paused or resumed | `name`, `action` | writes |
| `delete_monitor` | Deletes one with its history | `name` | destroys |

- **They have to be asked for,** by naming the server. Five tools take room in every conversation, and most have no server. They also let an assistant change something that stays, which its user should have decided. Without them, the instructions say how to get them.
- **What is not offered** is what does not belong in a conversation, as for `scrape`: headers, sessions, actions, a `body`, `insecure` and `ignore_robots`. `notify` takes only names the server has, and no address: an address is a secret, and one that a page gave would have the server send there whatever it finds. `list_monitors` says which there are, with their kinds.
- **`write_monitor`** refuses a name that is taken unless `replace` is given, as `webb monitor add` does, and says what stands there. It refuses even then when the monitor has an option this tool does not offer, because writing it whole would lose that.
- **A write is followed by its check.** `write_monitor`, and `control_monitor` with `check`, wait up to 40 seconds for what the check finds, so that an assistant learns that a selector matches nothing before it says that all is well. The answer names the first page with its title and what the rules took from it, of a list the number of entries and the first. When the monitor has [conditions](monitoring.md#conditions), it says how each stands and which number it took. What a reader should know of a page, such as that it led to a login, is said as well.
- `pause` is offered because an assistant that cannot pause a monitor may delete it.
- **`read_changes`** gives the newest 10, and with `cursor` what came after an earlier answer, up to 100. A change that met no condition, or that a [language model](language-models.md#a-monitor) judged not to matter, is there too, and says so. What [looks different](screenshots.md) is told by its place, without the picture.
- **Whose words are whose** holds here as [for pages](#what-a-page-may-do-to-an-assistant). A server's answer does not say which words of a failure are a site's, so all of them stand between marked lines, with titles, values and differences. What the server's language model said of a change stands there too: a page can speak through it. Outside stand names, addresses, times, codes, numbers, and the conditions as their user wrote them.
- **All of a server's monitors are shown,** those that read behind a login too. Who does not want an assistant to see what they found keeps them on a server of their own.
- A server that does not answer is an error that names its address and says how to start one. What it refuses is said in its own words, which are about the call.
