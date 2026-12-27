# Reading a site

A crawl finds the pages of a site and reads each as [reading.md](reading.md) describes. A map finds them and reads none.

## Where addresses come from

1. **Sitemaps:** those `robots.txt` names, or else `/sitemap.xml` of the host. Sitemap indexes are followed, and gzip files are read. At most 50 sitemaps are read.
2. **Links:** those of the start page, and in a crawl of every page it reads. A page's links are taken from the whole page, navigation included, whatever its formats leave out.

At most 100,000 addresses are taken from a site, and at most 32 MB of them.

`sitemap` chooses among them: `include` (both, the default), `only`, or `skip`.

## Which addresses belong

An address is taken when all of these hold:

- it is `http` or `https`, and its path does not end in an extension of images, media, archives, fonts, styles or scripts;
- it is on the start address's host; or on another host of its domain with the `domain` scope; or anywhere, one step out, with `external_links`;
- its path is the start address's or below it, unless the `scope` is `host` or `domain`: from `/docs`, `/docs/intro` belongs and `/pricing` does not. From the site's root everything on the host belongs. Pages from the sitemap obey this too. The posts of a blog's `/tags/go` are often not below it, so when a crawl or a map ends and more of the host's pages that were linked to lie outside than it has, the command and the assistant's tools say so and name the scope;
- it matches one of `include_paths`, if there are any, and none of `exclude_paths`. Both are regular expressions in the syntax of RE2, that match anywhere in the path, or in the whole address with `match_full_url`. The start page is read for its links even if it does not match, and is then not among the results. [What they may take together](extraction.md#texts-and-patterns) is bounded;
- `robots.txt` allows it (crawls only);
- it is no logout, when the crawl has a [session](sessions.md#in-a-crawl).

`www.` and the bare domain count as one host, and so do `http` and `https`. Only the `headers` of the options tell the last two apart: they can hold a secret, and are sent to the start address's host by its own scheme alone, so that a link to `http://` gives nothing away.

## Each page once

Two addresses are the same page when they agree after this: the scheme and `www.` are set aside, the host is in lower case, the default port, the fragment, a trailing slash and `index.html` are removed, and query parameters are sorted, without those that only track visitors (`utm_*`, `gclid`, `fbclid` and the like). With `ignore_query` the query is set aside whole.

A page whose redirect ends on a page already read is not counted again, and neither is one whose [actions](actions.md#where-actions-are-done) lead there.

## Order and limits

- The start page is first, then the sitemap's pages, then the pages those link to, and so on. The start page and the sitemap's are at depth 0.
- `limit` pages are read at most, 100 unless asked for more. A crawl that reaches its limit says how many pages it has found and not read. `max_depth` limits the depth.
- `concurrency` pages are read at a time, 4 by default. [Spacing](reading.md#requests) applies whatever the number.
- A `delay` has pages read one at a time, and a page of a host begun so long after the last one of that host. A page that is read [both ways](reading.md#two-ways-to-read) counts once.
- When a site answers that it is asked too often (`rate_limited`), the crawl leaves it alone for as long as it says, up to an hour, or for 30 seconds when it does not say, and then reads the page again. After five such pauses without a page between them, or when it asks for a longer one, its pages are listed as failed, with the time to come back in `retry_at`.
- The site's `robots.txt`, its sitemaps and the start page are waited for in the same way. When its `robots.txt` still says so then, the crawl has failed with `rate_limited`.

## robots.txt

- It is read once per host for a crawl, with webb's identity. The one of another host than the site's is read when the turn of the first page there comes, and that page counts for the `limit` whatever the answer is: a crawl asks no more hosts than it may read pages, however many a site names. Of the other hosts it remembers 500,000 rules: with more, it forgets them, and reads the `robots.txt` of a host again when it comes to it again. The group for `webb` is used, or else the one for `*`, as RFC 9309 describes.
- When it does not exist, everything is allowed. When the server fails to answer for it, no page of that host is read, and each fails with `robots` and what went wrong: the site may well have said no. Of the site itself, that is the crawl's failure. For another one that asks to be left alone, the crawl does not wait.
- `Crawl-delay` is kept up to 30 seconds, as a `delay` and before each sitemap.
- `ignore_robots` turns it off. It is for sites the user is responsible for.
- A page that is named, alone or in a list, is read without asking `robots.txt`: a person asks for it, as when typing it into a browser.

## Results

- Pages that could not be read are listed with their failures beside the others, and do not end the crawl.
- A crawl whose start page could not be read has failed.
- A map takes the same options for which addresses belong as a crawl, and lists them with [what a link to them says](reading.md#links), as far as the start page has one: the start address first, with its title, then the sitemap's order, then links. It reads the start page and no other, so it does not know the links of the rest. A start page that is not there is not listed, and one that cannot be read is the map's failure when no sitemap lists others. `search` keeps the addresses that contain the words, best match first.

## A list of pages

A crawl that is given a list reads those pages, each address once, and follows no links. `concurrency`, `delay` and the pauses are as for a site. An address in the list that is none is a page that could not be read, and does not keep the others from being read.

## On a server

A crawl's options, the addresses it knows and the pages it has read are stored as it goes, so after a restart it goes on with what is left. A page being read when the server stopped is read again.

- Ten crawls run at a time, and others wait their turn in the order they came. At most 1,000 unfinished ones are taken.
- Together with [monitors](monitoring.md#on-a-server), they read at most 50 pages at a time.
- A server can be ended suddenly by a page it reads, one that takes all of its memory for example. A page whose reading was cut short so twice in a row is not read a third time: it fails with `internal`, and the crawl goes on. The next crawl or check that comes to it tries it again.
- A crawl can be read for 24 hours after it ended, and is then deleted.
- Who waits for its end [is told](#its-end).
- The `headers` and the `body` among its options may hold a secret. The options are stored for as long as it runs and deleted when it ends, and are gone from the files of the [data directory](../architecture.md#storage) within ten minutes.

### Its end

A crawl takes a second or a day, so whoever started it need not keep asking:

- **`notify`** names [destinations](notifications.md#destinations), as that of a monitor does. Each is told once that the crawl has ended: a program by the [event](notifications.md#webhooks) `crawl.ended`, which holds the crawl as [`GET /v1/crawls/{id}`](api.md#a-crawl) gives it, and a person in words. The pages stay on the server, where there may be 100,000 of them, and whoever is told fetches them.
- **`?wait=1m`** on `GET /v1/crawls/{id}` is for a script, which has no address to be told at. The answer comes when the crawl has ended, or as it stands after a minute. On `/pages` it comes with [the next page](api.md#its-pages).

What was decided:

- **One event for every end,** with the `state` in it: `completed`, `failed` or `cancelled`. A program that waits must hear of each, or it waits for ever. One that only handles success looks at `state`.
- **None for its start,** which is the answer to the request, **and none for each page.** A program that wants the pages while the crawl runs asks for them with the last `next_cursor`: it gets each once and in order, at its own pace, and one event a page would be 100,000 requests to a receiver that may be slow.
- **It is kept with the crawl.** Who is to be told is stored when the crawl is started, so a restart loses nobody. A message that did not arrive is tried again with [the pauses of every other](notifications.md#an-attempt), as long as the crawl is there to be read: seven times in 24 hours. Until it is deleted, the crawl shows under `undelivered` who could not be told and why.
- **An address among `notify`** can be a secret, and is deleted when its message was delivered, or else with the crawl.

Compared in December 2026: Firecrawl's webhooks have events for a crawl's start, for each page and for its completion, which its documentation gives with success only, so a receiver also asks for the state to learn of a failure. A delivery there is tried again after 1, 5 and 15 minutes.
