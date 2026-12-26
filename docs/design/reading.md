# Reading a page

One page is read for an address and options, and gives formats or a [failure](#failures). Commands, API requests, crawls and monitors all read this way.

## Two ways to read

| | A plain request | Chromium |
|---|---|---|
| Reads | what the server sent | the page after its scripts ran |
| Cost | milliseconds, little memory | seconds, about 200 MB |
| Needed for | most pages, all files and feeds | pages built in the browser, screenshots, waiting |

`auto`, the default, starts with a plain request and uses Chromium when:

1. an option needs it: `waitFor`, `mobile`, `viewport` or a screenshot;
2. the page is an empty shell: HTML that holds scripts and next to no text;
3. the page refused the request or answered with a challenge.

Chromium is tried once. If it fails as well, the first failure is reported for case 3, and Chromium's for the others. A page that does not exist, or a server's error, is not tried again. `always` starts with Chromium, and `never` does without.

When no Chromium is found, `auto` returns what it has with a warning in case 2, and fails in case 1.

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
- A page is ready when its content has loaded and its requests have been quiet for 500 ms, for at most 10 seconds. `waitFor` then waits for a selector to match or a number of milliseconds to pass.
- Images, fonts and media are loaded only for a screenshot.
- Two pages are open at a time, or as many as `--browser-pages` says.

## Main content

With `onlyMainContent`, the default, the Markdown and HTML hold the page without its frame:

1. the page's `main` element, or `role="main"`, when it holds text;
2. else its one `article`;
3. else the body without `header`, `footer`, `aside` and the elements with the roles banner, contentinfo, complementary and search, unless they belong to an article or a section.

Navigation is left out in each case. `includeTags` takes the elements its selectors match instead, as they are, and `excludeTags` leaves elements out of either.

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
