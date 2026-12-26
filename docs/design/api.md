# The HTTP API

webb serves the operations it has of the Firecrawl v2 API ([ADR 0004](../adr/0004-firecrawl-v2-api.md)), following its [published reference](https://docs.firecrawl.dev/api-reference/v2-introduction).

## Reaching it

`webb serve` listens on `127.0.0.1:9322`, which spells "webb" on a phone's keypad.

- With a token (`WEBB_TOKEN`), every request but `GET /health` needs `Authorization: Bearer <token>`.
- Without one, the server listens on loopback only and answers only requests whose `Host` is a loopback name, so that no web page can reach it through a name of its own.
- A request a browser sends for another site's page is refused, with a token or without.

SDKs are pointed at it with their API address: `Firecrawl(api_url="http://localhost:9322")`.

## Operations

| Operation | Route |
|---|---|
| Scrape a page | `POST /v2/scrape` |
| Map a site | `POST /v2/map` |
| Crawl a site | `POST /v2/crawl`, `GET` and `DELETE /v2/crawl/{id}`, `GET /v2/crawl/{id}/errors`, `GET /v2/crawl/active` |
| Read a list of pages | `POST /v2/batch/scrape`, `GET` and `DELETE /v2/batch/scrape/{id}`, `GET /v2/batch/scrape/{id}/errors` |
| Health | `GET /health`, which says `{"status": "ok"}` while the server runs |

Any other route answers 404 with a message that names what webb has.

## Options of a page

| Option | In webb |
|---|---|
| `formats` | `markdown`, `html`, `rawHtml`, `links`, `screenshot` (with `fullPage`, `viewport`) |
| `onlyMainContent`, `includeTags`, `excludeTags` | [Main content](reading.md#main-content) |
| `waitFor`, `mobile`, `viewport` | in Chromium |
| `headers`, `timeout`, `location.languages`, `skipTlsVerification`, `removeBase64Images` | as described in v2 |
| `parsers` | `pdf` with `maxPages`, the first pages to read. [Documents](documents.md) are always read as text, and images never |
| `browser` | webb's own: `auto` (the default), `always` or `never` read the page [in Chromium](reading.md#two-ways-to-read) |
| `maxAge`, `storeInCache`, `blockAds`, `proxy` (`basic`, `auto`), `origin`, `integration` | accepted without effect: webb always reads the page itself, and what they change cannot be seen in the result |
| anything else | refused with 400 and the option's name, unless it is `false`, which asks for nothing |

## Options of a crawl and a map

`url`, `limit`, `maxDiscoveryDepth`, `includePaths`, `excludePaths`, `regexOnFullURL`, `crawlEntireDomain`, `allowSubdomains`, `allowExternalLinks`, `sitemap`, `ignoreQueryParameters`, `ignoreRobotsTxt`, `delay`, `maxConcurrency` and `scrapeOptions` for a crawl; `url`, `search`, `sitemap`, `includeSubdomains`, `ignoreQueryParameters`, `limit` and `timeout` for a map. `ignoreCache` and `deduplicateSimilarURLs` are accepted without effect: webb reads [each page once](crawling.md#each-page-once) in any case.

## Options of a batch

`urls`, at most 10,000, `maxConcurrency`, `ignoreInvalidURLs`, and the options of a page beside them. With `ignoreInvalidURLs`, what is no address is listed under `invalidURLs` and the rest is read. Without it, the whole request is refused.

## Answers

- Success: `{"success": true, "data": …}`, in v2's shapes.
- Failure: `{"success": false, "code": "refused", "error": "example.com refused the request: status 403"}`. For a page's failure, `code` is one of [the failures](reading.md#failures), and `statusCode` is the page's status when it gave one.

| Status | When |
|---|---|
| 400 | The request is not valid (`invalid_request`, `address_not_allowed`) |
| 401 | The token is missing or wrong |
| 403 | The request came from another site's page, or by a name that is not the server's |
| 404 | No such job or route |
| 408 | The page took longer than allowed |
| 409 | The job to cancel has ended |
| 422 | The page could not be read, with its failure's code |
| 429 | The server has as many requests or jobs as it takes: 100 pages and maps being read, 1,000 unfinished jobs. `Retry-After` says when to ask again |

**Different from Firecrawl:** a page that answers 404 or 403, or with a challenge, is a failure and not a result whose content is the error page. In a crawl it is listed under `errors`.

- A job is `scraping`, `completed`, `failed` or `cancelled`. `total` counts the pages it has found so far within its limit, and `completed` those it has read. A failed job says why in `code` and `error`.
- A job's answer holds up to 10 MB of pages, in the order they were read. `next` leads to those after them, and is there as long as the job runs or more are left.
- Cancelling a job that has ended answers 409.
- `errors` lists each page that could not be read with its `url`, `code`, `error`, `statusCode` and `timestamp`, and `robotsBlocked` the addresses that `robots.txt` asks not to read.
- `creditsUsed` is always 0.
- A request's body is at most 1 MB.
