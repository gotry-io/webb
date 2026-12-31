# Pages that refuse

Some sites refuse whoever is not a person at a browser at home. webb says who it is, reads the page plainly and in Chromium, and when it is refused both ways, that is the answer: `refused`, `challenge` or `rate_limited`, with what was seen. For most pages that is enough. This document is about what a user can have webb do for the others.

Each of it is off until the user asks for it, by the page: another way out, the browser's own name, a solver of the user's. Whoever asks for it answers for being allowed to read the page so. [ADR 0005](../adr/0005-honest-client.md) has the reasons.

```json
{
  "url": "https://shop.example.com/item/7",
  "proxy": ["direct", "berlin", "homes"],
  "identity": "auto",
  "challenge": "solve"
}
```

## Several ways out

`proxy` takes a list of up to ten [names](reading.md#proxies) in place of one. The page is read by the first, and by the next when that one was refused.

- **What leads on to the next** is `refused`, `challenge`, `rate_limited`, `network` and `timeout`: whoever is not let in, or gets no answer, may be elsewhere. A page that is not there, is empty or shows an error is the same everywhere, and its failure is the answer at once. So is `busy`: it is webb that had no time for the page, and no site that refused it.
- **`direct`** is no proxy at all, also where the environment has no such name. A server with a proxy for everything refuses it, unless the environment has [`WEBB_PROXY_DIRECT=direct`](reading.md#proxies).
- **Each way is tried once,** and all of them within the page's `timeout`. Each has an equal share of what is left to begin its answer. Waiting for [the turn to ask the host](reading.md#requests) by this way is part of the share, since the line of another may be shorter. Once the site answers, that way has all the time there is. When none is left for the next, the failure says which were not tried.
- **`ways` in the answer** lists those that were tried, each with its name and with the code and the message of its failure. The page was read by the last. When none was let in, the failure is that of the last, and has `ways` too.
- **What worked is tried first** the next time, for this host and list, for a week or until the server ends. A monitor would otherwise be refused before each of its reads, and a site that is asked again and again by somebody it refuses closes for longer. After the week the list is begun from the front, which is usually the cheapest.
- **Requests are spaced by host and way.** To the site they come from different places, and a `Retry-After` is said to the one that asked. The number of pages at a time is bound as before.
- **A crawl** goes by the list for each of its pages, and for `robots.txt` and the sitemaps.

### One address that leads out in many places

Services that sell addresses give one proxy, behind which each connection leaves by another. A page has some thirty connections, and a site that sees them come from thirty places refuses the page. They keep to one place when the proxy's user name holds a word that stays the same. `{session}` in a proxy's address is that word: another for each page read, the same for all of a page's requests, and with a [session](sessions.md) always the same, from `webb session login` on, since a login is tied to its place.

```bash
WEBB_PROXY_HOMES='http://customer-7-session-{session}:password@gate.example.net:7777'
```

### In a monitor

A shop shows each country its own prices, so a list can bring a change that is none of the page's.

- The [second read](monitoring.md#a-check) that confirms a change goes the way of the first, and no other. The picture beside a change is taken by that way, too.
- When the page came another way than what it is compared with, the difference has `proxy` with both names, `before` and `after`, and a message says so in its first line.
- Whoever wants one country's prices names proxies of one country.

## The browser's own name

`identity` says under which name the page is asked for.

| Value | |
|---|---|
| `webb` | webb's own, in everything. The default |
| `browser` | The browser's, as it would be without webb |
| `auto` | webb's own first, and the browser's when that is `refused` or a `challenge`, by each way out before the next |

As `browser`:

- **All of it is asked for by Chromium,** the page and what belongs to it, files too. A plain request that calls itself a browser is not one to a site that looks at how the connection is made, and gets a refusal that Chromium would not. So it costs what a page in Chromium costs, and `"browser": "never"` and a [`body`](reading.md#forms-and-search-apis) cannot be had with it.
- **Chromium says what it is:** the browser of this version on this system, in the languages of `languages`. webb asks it for that when it first starts it so, and leaves out its own name and the marks of a browser that a program holds: `HeadlessChrome` in the `User-Agent` and among the brands, and `navigator.webdriver`.
- **It makes nothing up:** no other system, screen, fonts or graphics than those of the machine, and no movements of a mouse. What is made up has to agree in hundreds of places and is found out by the one where it does not. This holds until the next version of either side, and would be work without end.
- **A challenge has 30 seconds,** within the page's `timeout`, to let the browser in by itself, as some do once they have looked at it. Then it is the answer.
- **It is a second Chromium,** since a window that a page opens and a worker that several share have the name that the browser was started with. It runs while such pages are read and a minute longer, and both together open as many pages at a time as [one](reading.md#chromium).
- **A browser that runs elsewhere** (`--browser-url`) keeps the marks that it was started with. Whoever starts it leaves out `--enable-automation`.
- **A crawl goes by `robots.txt`** as ever, by what it says to webb.
- **The answer has `"identity": "browser"`,** so that nobody takes it for what webb is given under its own name.

With `auto`, the name that a host let in goes first for a week, by each way out, as [the ways themselves](#several-ways-out) do.

It opens some pages and not all. Of twenty that are known to refuse programs, read from a connection at home in December 2026, webb was let in by nine under its own name. Of the other eleven, the browser's own name was let in by four, and an hour later by three. The rest wanted a person, or somebody else's address.

## A solver of the user's own

*Designed, and not built yet.*

A challenge that needs a person is answered by services with an API, which the user pays by the piece. `"challenge": "solve"` hands it to the one that the environment names:

```bash
WEBB_SOLVER='https://api.example.com'
WEBB_SOLVER_KEY='…'
```

- **webb solves nothing itself,** and names no service.
- **What it sends** is the page's address, the kind of challenge and its site key, by the two calls `createTask` and `getTaskResult`, which several services have in common. Never the page, a session, a header or a proxy.
- **The kinds** are those whose answer is a word that the page takes: reCAPTCHA, hCaptcha and Turnstile. Others stay `challenge`.
- **One challenge for a page read,** within the page's `timeout`. What it costs and how much of it there is, is between the user and the service.
- **A page that is a challenge again** after the answer is `challenge`.

## What is not there

- **A choice made by webb.** Without these options a refusal is an answer. A list of ways out is never put together from what the environment holds.
- **Proxies that come with webb.** Whoever offers free ones reads along.
- **A browser made to deceive.** Projects that change Chromium's own code for it follow each of its versions late, and the browser that opens strange pages is the one program that has to be of today. `--browser-path` names any that a user trusts.

## What others do

By their documentation in December 2026:

| | Ways out | Name | Challenges |
|---|---|---|---|
| [Firecrawl](https://docs.firecrawl.dev/features/proxies) | Its own proxies for every page. `auto`, the default, reads again by "enhanced" ones when the first fail | Its own matter | Its own matter |
| [Crawl4AI 0.9](https://docs.crawl4ai.com/advanced/anti-bot-and-fallback/) | `proxy_config` takes a list, which is gone through in order when a page is [known to refuse](reading.md#failures), `max_retries` times over; the answer lists each try | `enable_stealth` and an "undetected" browser, both off unless asked for | A function of the user's as the last resort |
| [changedetection.io](https://github.com/dgtlmoon/changedetection.io/wiki/Proxy-configuration) | One proxy by its name for each watch, with a least time between two uses | The browser that the user connects | None in its documentation |

webb takes from Crawl4AI that the list is the user's and in order, and that the answer says what was tried. It differs in remembering what worked, since it reads the same page for months.

## In what order it is built

1. A list of ways out, with `{session}`, `ways` in the answer and what is remembered. It is there.
2. `identity`. It is there.
3. `challenge`.

Each is measured first on pages that refuse: how many more are read, and what one more costs.
