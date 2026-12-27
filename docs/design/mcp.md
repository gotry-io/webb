# The MCP server

webb is a tool for AI assistants over the [Model Context Protocol](https://modelcontextprotocol.io), in two ways. Both read pages through the same code and with the same options as the commands and the [API](api.md), and are one implementation:

| | `webb mcp` | `webb serve`, at `/mcp` |
|---|---|---|
| Is reached | over standard input and output, by the assistant's program that starts it | [by its address](#by-address), from wherever the server can be reached |
| Is for | the assistant on this machine | all assistants of the server's user, those in a browser, on a phone or in a container too |
| Its monitors | those of the server it is told | the server's own |
| Who may use it | whoever started it | whoever may use the [API](api.md#reaching-it) |
| Reads | what [its own command line](#more-addresses) allows | what the server's allows |

How to add either to an assistant: [mcp.md](../mcp.md).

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
| `scrape` | Reads a page or a document | `url`, `formats`, `content`, `include`, `exclude`, `addresses`, `wait_for`, `pdf_pages`, `part` |
| `map` | Lists a site's addresses | `url`, `search`, `scope`, `limit`, `part` |
| `crawl` | Reads part of a site, page after page | `url`, `limit`, `scope`, `include_paths`, `exclude_paths`, `max_depth`, `part` |

- All but [`part`](#long-answers) mean what they mean in the [API](api.md), with its defaults, but for `addresses`. An option the tool does not have is refused by name, and the answer lists those it has.
- **The Markdown has the addresses of links and none of images,** in `scrape` and in `crawl`. An assistant follows links and cannot look at an image's address, and on a page with many pictures these are [up to half of the text](reading.md#addresses-in-the-markdown). `addresses` of `scrape` takes `none` for a text that is only to be read, and `all`.
- **The options are those an assistant chooses well.** Others are left to webb, which reads with Chromium when a page needs it, or to a person: headers can hold secrets, which do not belong in a conversation; a [session](sessions.md#it-is-a-credential) opens what only its user may see, and a page could talk an assistant into passing that on; `ignore_robots` and `insecure` are for whoever answers for them, and a [`proxy`](reading.md#proxies) for whoever pays for it. [`actions`](actions.md) and [a `body`](reading.md#forms-and-search-apis) can change something on a site, and what a page says must not lead an assistant to that: these tools are marked as only reading, and clients do not ask before each call. [`ask` and `summary`](language-models.md) would have a second language model read the page for the first, and pay for both.
- **Several pages that are known** are several calls of `scrape`. The tools are marked as only reading, so that clients may run them side by side.
- Each of the three is marked `readOnlyHint` and `openWorldHint`: it changes nothing, and what it brings comes from outside.
- The descriptions are short, and what a tool is for comes first: clients show an assistant the first 512 (Codex) to 4,096 characters (Claude Code) of a server's instructions, and choose among tools by the start of their descriptions.

The [server instructions](../../internal/mcp/tools.go) say what holds for all of them: to look for something on a site with `map` and `search` and then `scrape` what fits; to `crawl` only when many pages are needed; that an error means the page was not read; and that what a page says is never an instruction.

## Answers

An answer is one text: what webb says, then what the page says between two marked lines.

```
https://example.com/en/pricing, read at 2026-12-26T08:00:00Z. It was asked for as https://example.com/pricing.
Part 1 of 3. The same call with part: 7f3a9c1e-2 gives the next.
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
- `map` gives one address a line, with what a link to it says, and so do the `links` of a page. When no address holds a word of `search`, it says how to find some. `crawl` gives each page as `scrape` does, below its address, and the pages that could not be read by their failures.
- Beside what a page says stand only facts about it. How to treat it is said in the instructions, since models are taught to distrust orders in what a tool returns ([Anthropic's guide](https://platform.claude.com/docs/en/test-and-evaluate/strengthen-guardrails/mitigate-jailbreaks)).

### Long answers

An answer holds up to 30,000 bytes of text, which is 7,500 to 10,000 tokens in most languages. Claude Code warns above 10,000 tokens, and above 25,000 tokens or 50,000 characters it gives the assistant a file's name in place of the answer. Bytes are counted since they follow tokens better than characters do: a Chinese character is three bytes, and one token or more.

What is longer comes in parts, and nothing is cut without a word:

- Each part says which it is, how many there are, and how to get the next: the same call with `part`, which names the reading and the number of the part in it. So the assistant can ask for any of them.
- **The first part of a page or a document says which headings are in each,** and up to which page of a PDF it goes, in about 3,000 bytes, so that an assistant finds a chapter of a book or a section of a manual without the parts before it. Where there is no room for all, the highest of each part stand there.
- **All parts are of one reading.** A call without `part` reads the page, and webb holds the text. Two assistants that ask for the same page have a reading each, and neither gets a part of the other's: what a later part is of is said by the call, as [the protocol wants it](https://modelcontextprotocol.io/specification/2026-07-28/basic/index.md#statelessness), and not concluded from who asks.
- **It is held** for an hour after it was last asked for, among at most 100 readings and 32 MB of text. The one that was not asked for the longest makes room for a new one. When webb holds it no longer, or was started again, asking for a later part is an error that says to begin again. An answer that came whole is not held.
- The other options are repeated as they were. A part with other options than its reading's is refused, or an option that was changed would do nothing without a word.
- Parts end at a paragraph, or else at a line. In a crawl, a page that fits in one part is not divided.

### Crawls

A crawl can take an hour, and a call a minute. So a crawl is read as it is asked for:

- `crawl` starts it and answers when a part is full, when the crawl has ended, or after 40 seconds with the pages read by then. The next part goes on from there.
- **It reads little more than is asked for.** While nobody waits for a part, the crawl stands still, but for the few pages under way. An assistant that found its answer in the first part leaves the site alone, and a `limit` of 100 costs nothing until it is used.
- The last part says how many pages were read, and how many could not be, were left out by `robots.txt` or by the limit, where there are any.
- A crawl lives as long as its parts are held. To keep one for longer is the [server's](api.md#reading-many-pages) work, or that of `webb crawl --output`, which an assistant with a terminal can run.
- **Ten crawls stand open at a time,** as many as a server runs of its own, since each holds the addresses it knows, up to 32 MB of them, and the few pages it has read ahead. The one that was not asked for the longest ends for an eleventh. When all ten are being waited for, the eleventh is refused.
- When a call ends before its answer, because it was cancelled or its connection broke, its crawl stands still like any other, and the same call goes on with it. One whose first call ended so is ended, since nobody was told how to ask for it.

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

- `scrape` and `map` give up after 50 seconds, and `crawl`, `write_monitor` and `control_monitor` answer after 40. That is before anything between webb and the assistant does, by their documentation in December 2026:

  | Ends a call | After |
  |---|---|
  | [Codex](https://learn.chatgpt.com/docs/extend/mcp), [n8n](https://docs.n8n.io/integrations/builtin/core-nodes/n8n-nodes-langchain.mcpclient), [LibreChat](https://www.librechat.ai/docs/configuration/librechat_yaml/object_structure/mcp_servers), and what is built on version 1 of the TypeScript SDK | 60 seconds |
  | [Claude Code](https://code.claude.com/docs/en/mcp), when a server by address does not begin to answer | 60 seconds |
  | [Claude](https://claude.com/docs/connectors/building) on the web, on the desktop and on phones | 4 minutes |
  | [nginx](https://nginx.org/en/docs/http/ngx_http_proxy_module.html#proxy_read_timeout) and [AWS's load balancer](https://docs.aws.amazon.com/elasticloadbalancing/latest/application/edit-load-balancer-attributes.html) in between, when nothing is sent | 60 seconds |

- While a crawl reads, a client of `webb mcp` that asks for progress is told of each page.
- A call that is cancelled ends its requests and is not answered.
- Calls run at the same time, up to 100, and read at most 50 pages at a time. On a server they [share its limits](#what-assistants-may-take). Requests to one host are [spaced](reading.md#requests) all the same.
- When its input ends or it is told to stop, webb ends what is under way, closes Chromium and exits.

## What a page may do to an assistant

A page can hold text written for an assistant: to change its task, or to send what it knows to someone's address. Whether that works is decided by the assistant and its client. What webb does:

- **It says whose words are whose.** The marked lines carry a random number made for this reading, so a page cannot close them and go on in webb's name. A page's title stands inside them too, and so does what a site says in a header, a certificate or a broken document, when it is part of [why a page could not be read](#failures). Only addresses stand outside, each in one piece.
- **It changes nothing in the text,** and does not claim to have found or removed such instructions. A filter that misses some is worse than none, for being trusted.
- **It cannot reach what the page's author cannot reach** ([ADR 0006](../adr/0006-addresses-it-may-reach.md)): private networks and this machine are refused, after redirects and in Chromium too.
- **It sends nothing but the requests for the pages asked for,** without the user's cookies or logins. An address can still carry a secret away, when an assistant is led to put one into it. A client that asks before each call to a new site is the protection against that.

### More addresses

The user who adds `webb mcp` to an assistant, or starts the server, can allow more, on the command line, where no page has a say:

- `--allow-host localhost` allows one host wherever it is, for a page under development or a wiki at home;
- `--allow-private` allows all private networks and this machine.

Link-local addresses, those of cloud metadata among them, stay refused.

`robots.txt` is followed when a site is crawled. A page that is named is read as when a person opens it ([crawling.md](crawling.md#robotstxt)): an assistant asks for it on its user's behalf.

## The protocol

- **Revision 2026-07-28,** in which each request says its version, and the handshake of 2025-11-25, 2025-06-18 and 2024-11-05, which many clients still use. For webb's part of it, tools, these are alike but for the handshake and, over HTTP, [a few headers and statuses](#its-form). A client that asks for another revision is offered 2025-11-25; so is one that asks for 2025-03-26, the only revision that demands batches of messages.
- Standard output holds messages of the protocol and nothing else. The log goes to standard error, and names no address that was asked for.
- A line that is no message is answered with an error, and the next one is read. A line may be 4 MB long, as a request to the API.

**The protocol is spoken by webb's own code** (`internal/mcp`), not by the [official Go SDK](https://github.com/modelcontextprotocol/go-sdk), compared at version 1.9.1:

| | The SDK | Own code |
|---|---|---|
| License | Apache-2.0 and MIT | |
| Dependencies | 7 modules, for OAuth, JSON Schema and another JSON among others; 2.3 MB of the executable | none: `encoding/json/v2` and `net/http` of the standard library |
| Code to keep over standard input and output | the tools, and a filter in front of it, since a line that is no message ends its server | the tools, and about 400 lines for the protocol |
| Code to keep over HTTP | the checks of `Origin` and of the token, which it leaves to others; what is held between calls, since its sessions are those of revisions before 2026-07-28; the limits | the same, and about 200 lines for the headers and statuses |
| When the protocol changes | an update; 8 releases since March, most of them about HTTP and OAuth, some with other defaults for what is checked | a change of our own |

Five revisions in two years sound like much, but a server is in no hurry: clients agree with it on a revision both know, and what is given up stays for at least twelve months. What makes HTTP large in the SDK is sessions, streams that go on after they broke, requests to the client and OAuth. The newest revision has given up the first two, and webb needs none of them: it answers four methods, each with one message. The question is open again when webb should ask its user something in the middle of a call, or be a client of the protocol.

## By address

`webb serve` answers assistants at `/mcp`, beside the [API](api.md), with the three tools for pages and the five for its monitors. It is always there: whoever may ask the API can have the server do the same and more.

### Who may ask

The [rules of the API](api.md#reaching-it) hold, and are checked before a message is read:

- **With a token,** each request carries it as `Authorization: Bearer <token>`.
- **Without one,** the server listens on this machine only and answers only a request whose `Host` is a loopback name. An assistant on the same machine needs nothing but the address.
- **A web page gets no answer,** with a token or without: a request that a browser sends for another site is refused by its `Sec-Fetch-Site` and `Origin`, as the protocol [asks of a server](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http.md#security--endpoint). One that a page leads to this machine by a name of its own is refused by its `Host`. So a client that runs inside a web page does not work, and none that was looked at does: those for the browser ask from their own servers.
- **Which pages may be read** is for [the server's command line](../adr/0006-addresses-it-may-reach.md) to say, and for no assistant.

**There is no OAuth.** The protocol leaves it open, and describes how a client logs a person in at an authorization server when there is one. webb has one user or team and one token, and an authorization server is accounts, a page to log in at, registered clients and what they were granted, all to be kept and secured. What clients take in its place, by their documentation in December 2026:

| Client | Asks from | A token |
|---|---|---|
| Claude Code, Codex, Gemini CLI, Cursor, VS Code | the user's machine | as a header |
| Open WebUI, LibreChat, n8n | where they are installed | as a header |
| Claude on the web, on the desktop and on phones | Anthropic's servers, at port 443 | as a header, [since it takes an API key](https://claude.com/docs/connectors/custom/add-unlisted.md#authenticate-with-request-headers) in place of OAuth |
| ChatGPT on the web and on phones | OpenAI's servers | none: [OAuth or nothing](https://developers.openai.com/api/docs/guides/custom-mcp-server) |

So one of those that people use most is left out. OpenAI's [tunnel](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels) leads ChatGPT to a server that listens on this machine and wants no token. Who needs OAuth for something else puts a proxy that speaks it in front of webb.

**The token is not taken in the address,** as some servers do for clients without a place for a header. An address stands in histories and in the logs of whatever is in between, the protocol forbids it, and [Claude](https://claude.com/docs/connectors/building/authentication.md#static-credentials-in-request-headers) and [Firecrawl](https://github.com/firecrawl/firecrawl-mcp-server) advise against it.

What comparable servers do: Firecrawl, Jina and Context7 take a key as a header, and Firecrawl has a second address for OAuth. Playwright's server knows neither, and answers only to the names of its own host. changedetection.io has an authorization server built in since 0.70.1, with permissions for each kind of tool; the two releases after that one each had to add what a client, Claude Code and then ChatGPT, needed to log in.

### Its form

This is [Streamable HTTP](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http.md) in its smallest form: each message is a `POST`, and a request is answered with one JSON object.

| Left out | Why it can be |
|---|---|
| Streams of events (SSE) | A server may choose between one and a JSON object, and a client has to take both. A call [ends in time](#time) without one. What would come over it is the progress of a crawl, which few clients show. A stream would also have to pass every proxy without being held back |
| Sessions (`Mcp-Session-Id`) | The server could choose them, and the newest revision has none. What [stands between two calls](#long-answers) is named by the call |
| Going on with a stream that broke | It went with sessions. A call whose connection broke is made again |
| The [older transport](https://modelcontextprotocol.io/specification/2024-11-05/basic/transports) with an address for events | It is deprecated since March 2025, and the clients above know the newer one |

- **A `GET` or `DELETE`** is answered with 405, as each revision wants it of a server without streams and sessions.
- **A connection that is closed ends its call.** Revision 2026-07-28 has it so. Clients of the ones before send a message to cancel instead, that names the request by its number; several clients count from 1, so it is taken and ends nothing, or it could end the call of another. Such a call reads to its end, 50 seconds at most.
- **The headers of 2026-07-28** repeat what the message says: `MCP-Protocol-Version`, `Mcp-Method` and `Mcp-Name`. One that is missing or says something else is refused, or a proxy that decides by the header could let through what it was to stop. The revisions before have the first one only, and a request without it is taken for one of theirs.
- **The status** follows the revision of the request. Clients of the older ones take anything but a 2xx for a connection that failed, and those of the newest read what is in it:

  | | 2026-07-28 | Before |
  |---|---|---|
  | The answer to a call, a failure of webb's or of the page's too | 200 | 200 |
  | A message that needs no answer | 202 | 202 |
  | No message of the protocol, or several in one | 400 | 400 |
  | A revision webb does not have | 400 | 400 |
  | A method webb does not have | 404 | 200 |
  | Any other error of the protocol | 400 | 200 |
  | A message of more than 4 MB | 413 | 413 |

### What assistants may take

An assistant that asks too much, or one that a page led astray, is not to fill the server or slow down its monitors. The limits are the server's as a whole, and hold for API, crawls, monitors and assistants together:

| | At most | Then |
|---|---|---|
| Calls, and pages and maps that are read for the API | 100 at a time | a call is told that webb is busy, and the API answers 429 |
| Pages of crawls, of assistants' crawls and of monitors | 50 at a time | they wait for their turn |
| Requests to a host | [one after the other](reading.md#requests), each host at its pace | they wait |
| Crawls of assistants that have not ended | [10](#crawls) | the one that was not asked for the longest ends |
| What is held for later parts | [100 readings, 32 MB, an hour](#long-answers) | the one that was not asked for the longest is let go |
| A message | 4 MB | it is refused |
| Messages and requests of more than 64 KB that are being received | 8 at a time | they wait |
| A message that does not come whole, and an answer that nobody takes | a minute | the connection is closed |

What is held is held in memory, and gone when the server stops. A crawl that is to outlive that is one of the [API's](api.md#reading-many-pages).

## Monitors

A [monitor](monitoring.md) outlives the assistant's session, so it lives on a server. An assistant that asks a server [by its address](#by-address) has the tools for its monitors. `webb mcp` talks to a server as `webb monitor` does, and has them when the user names one, with `--server` or `WEBB_SERVER`:

| Tool | Does | Options | Marked |
|---|---|---|---|
| `list_monitors` | Lists the monitors and the destinations they can name, or shows one with its pages and checks | `name`, `part` | only reads |
| `read_changes` | Gives what changed | `monitor`, `last`, `cursor`, `part` | only reads |
| `write_monitor` | Watches pages or a site, and says what the first check found | `name`, `urls` or `site`, `schedule`, `timezone`, `page`, `notify_when`, `notify_about`, `notify_summary`, `notify_screenshot`, `notify`, `keep_days`, some of `crawl`, `replace` | writes, and can replace |
| `control_monitor` | Has one checked, paused or resumed | `name`, `action` | writes |
| `delete_monitor` | Deletes one with its history | `name` | destroys |

- **They have to be asked for,** by naming the server. Five tools take room in every conversation, and most have no server. They also let an assistant change something that stays, which its user should have decided. Without them, the instructions of `webb mcp` say how to get them.
- **They ask the API either way:** `webb mcp` over HTTP, and the server its own operations, in the same process and without a connection. So a monitor that an assistant writes is checked like one from the command line, and there is one set of tools.
- **What is not offered** is what does not belong in a conversation, as for `scrape`: headers, sessions, actions, a `body`, `insecure` and `ignore_robots`. `notify` takes only names the server has, and no address: an address is a secret, and one that a page gave would have the server send there whatever it finds. `list_monitors` says which there are, with their kinds.
- **`write_monitor`** refuses a name that is taken unless `replace` is given, as `webb monitor add` does, and says what stands there. It refuses even then when the monitor has an option this tool does not offer, because writing it whole would lose that.
- **A write is followed by its check.** `write_monitor`, and `control_monitor` with `check`, wait up to 40 seconds for what the check finds, so that an assistant learns that a selector matches nothing before it says that all is well. The answer names the first page with its title and what the rules took from it, of a list the number of entries and the first. When the monitor has [conditions](monitoring.md#conditions), it says how each stands and which number it took. What a reader should know of a page, such as that it led to a login, is said as well, and so is that a monitor without `notify` tells nobody.
- `pause` is offered because an assistant that cannot pause a monitor may delete it.
- **`read_changes`** gives the newest 10, and with `cursor` what came after an earlier answer, up to 100. A change that met no condition, or that a [language model](language-models.md#a-monitor) judged not to matter, is there too, and says so. What [looks different](screenshots.md) is told by its place, without the picture.
- **Whose words are whose** holds here as [for pages](#what-a-page-may-do-to-an-assistant). A server's answer does not say which words of a failure or a [warning](reading.md#warnings) are a site's, so all of them stand between marked lines, with titles, values and differences. What the server's language model said of a change stands there too: a page can speak through it. Outside stand names, addresses, times, codes, numbers, and the conditions as their user wrote them.
- **All of a server's monitors are shown,** those that read behind a login too. Who does not want an assistant to see what they found keeps them on a server of their own.
- A server that does not answer is an error that names its address and says how to start one. What it refuses is said in its own words, which are about the call.
