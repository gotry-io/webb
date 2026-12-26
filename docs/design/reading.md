# Reading a page

One page is read for an address and options, and gives formats or a [failure](#failures). Commands, API requests, crawls and monitors all read this way.

## Two ways to read

| | A plain request | Chromium |
|---|---|---|
| Reads | what the server sent | the page after its scripts ran |
| Cost | milliseconds, little memory | seconds, about 200 MB |
| Enough for | files, feeds, pages without scripts | every page |

`auto`, the default, starts with a plain request. What follows depends on what comes back:

| The answer | Then |
|---|---|
| a page that holds scripts | it is read in Chromium too, and the fuller one is given ([ADR 0009](../adr/0009-read-both-ways.md)) |
| a page without scripts, or anything that is not a page | that is the answer |
| `refused`, `challenge`, `http_error` or `network` | Chromium tries once. If it fails too, the first failure is reported |
| any other failure | that is the answer |

The fuller one is Chromium's, unless it failed or the plain answer holds over a quarter more text. When Chromium fails and the plain answer holds content, that is given with a warning. Chromium has 30 seconds for such a page.

An option that needs Chromium (`waitFor`, `mobile`, `viewport`, a screenshot) skips the plain request, and so does `always`. `never` does without Chromium, and so does `auto` where none is found; a page that is empty until its scripts ran then carries a warning.

In a crawl or a batch, a site whose last five pages held the same text both ways, within 2 %, is read plainly from then on, but for one page in ten. When that one differs, its pages are read both ways again.

## Requests

- **Identity:** `User-Agent: Mozilla/5.0 (compatible; webb/<version>; +https://github.com/gotry-io/webb)`. In Chromium, `webb/<version>` follows the browser's own. `headers` in the options are sent with the page's request to the host it names, and are not sent on to another host after a redirect.
- **Spacing:** requests to one host start at least 250 ms apart, or what a crawl's `delay` or the site's `Crawl-delay` says. After `429` or `503` with `Retry-After`, the host is left alone until then.
- **Retries:** a connection that failed before an answer came is tried once more. An answer is never asked for again.
- **Limits:** 10 redirects, 32 MB of body and 10 MB of HTML, 60 seconds for the whole page unless `timeout` says otherwise.
- **Addresses:** [ADR 0006](../adr/0006-addresses-it-may-reach.md).
- **Language:** `location.languages` sets `Accept-Language`.

## Chromium

- webb uses the Chromium or Chrome it finds on the machine, or the one named by `--browser-path`. `--browser-url` connects to one running elsewhere, such as a container.
- It is started for the first page that needs it and stopped after a minute without one. Each page has a context of its own, without cookies from another.
- The page's requests go through a proxy inside webb, its only way out.
- A page is ready when its document is complete and its requests have been quiet for 500 ms, for at most 10 seconds. A request that brought nothing for 4 seconds, such as one a page keeps open to be told news, is not waited for. `waitFor` then waits for a selector to match or a number of milliseconds to pass.
- Images, fonts and media are loaded only for a screenshot.
- Two pages are open at a time, or as many as `--browser-pages` says.

## Main content

With `onlyMainContent`, the default, the Markdown and HTML hold the page without its frame:

1. the page's `main` element, or `role="main"`;
2. else its one `article`;
3. else the body without `header`, `footer`, `aside` and the elements with the roles banner, contentinfo, complementary and search, unless they belong to an article or a section.

The first two count when they hold text, and at least a quarter of what the third would give: some pages mark a corner of themselves as `main`. Navigation is left out in each case. `includeTags` takes the elements its selectors match instead, as they are, and `excludeTags` leaves elements out of either.

The rule reads what the page itself declares. It does not score text, so the same page gives the same answer, and a surprising one can be explained.

## Formats

| Format | Contents |
|---|---|
| `markdown` | The content as GitHub-flavored Markdown, with absolute links |
| `html` | The content as HTML, without scripts and styles, with absolute links |
| `rawHtml` | The page as it was sent, or as Chromium rendered it |
| `links` | The addresses the content links to, each once, in order |
| `screenshot` | A PNG of the window, or of the whole page with `fullPage` |

A response that is Markdown or plain text is its own Markdown. JSON and XML become a fenced block. PDF and Office documents, CSV files and feeds become pages ([documents.md](documents.md)).

Every result carries metadata: title, description, language, the address asked for and the final one, status and content type, and the page's Open Graph fields. `publishedTime` and `modifiedTime` are as the page writes them, in Open Graph, in JSON-LD or under one of the names libraries and news sites use.

## Failures

| Code | Meaning | Worth trying again |
|---|---|---|
| `invalid_request` | The request asks for something webb cannot do | no |
| `address_not_allowed` | The address is one this process may not reach | no |
| `network` | No answer, or only part of one: the name, the connection or TLS failed | yes |
| `timeout` | The page took longer than allowed | yes |
| `rate_limited` | 429, or 503 with `Retry-After`; says when to come back | after that time |
| `refused` | 401, 403 or 451, or a page known to be a denial | rarely |
| `challenge` | A page that asks for proof of being human | rarely |
| `not_found` | 404 or 410 | no |
| `http_error` | Any other status outside 2xx | yes |
| `too_large` | The body is over the limit | no |
| `unsupported_type` | A type webb cannot turn into the formats asked for | no |
| `empty` | The page was read and holds no content, or no element matched | perhaps |
| `browser` | Chromium is missing, or failed to load the page | perhaps |
| `robots` | In a crawl: the site's `robots.txt` asks not to read it | no |
| `internal` | webb itself failed on this page, which is a mistake to [report](../../CONTRIBUTING.md) | no |

A challenge is recognized by marks only challenge pages carry (Cloudflare, AWS WAF, Imperva, DataDome, HUMAN and others), never by words an article could contain.
