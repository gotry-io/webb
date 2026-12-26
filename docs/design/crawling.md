# Reading a site

A crawl finds the pages of a site and reads each as [reading.md](reading.md) describes. A map finds them and reads none.

## Where addresses come from

1. **Sitemaps:** those `robots.txt` names, or else `/sitemap.xml` of the host. Sitemap indexes are followed, and gzip files are read. At most 50 sitemaps and 100,000 addresses are taken from a site.
2. **Links:** those of the start page, and in a crawl of every page it reads. A page's links are taken from the whole page, navigation included, whatever its formats leave out.

`sitemap` chooses among them: `include` (both, the default), `only`, or `skip`.

## Which addresses belong

An address is taken when all of these hold:

- it is `http` or `https`, and its path does not end in an extension of images, media, archives, fonts, styles or scripts;
- it is on the start address's host; or a subdomain of its domain with `allowSubdomains`; or anywhere, one step out, with `allowExternalLinks`;
- its path is the start address's or below it, unless `crawlEntireDomain`: from `/docs`, `/docs/intro` belongs and `/pricing` does not. From the site's root everything on the host belongs. Pages from the sitemap obey this too;
- it matches one of `includePaths`, if there are any, and none of `excludePaths`. Both are regular expressions in the syntax of RE2, that match anywhere in the path, or in the whole address with `regexOnFullURL`. The start page is read for its links even if it does not match, and is then not among the results;
- `robots.txt` allows it (crawls only).

`www.` and the bare domain count as one host, and so do `http` and `https`.

## Each page once

Two addresses are the same page when they agree after this: the scheme and `www.` are set aside, the host is in lower case, the default port, the fragment, a trailing slash and `index.html` are removed, and query parameters are sorted, without those that only track visitors (`utm_*`, `gclid`, `fbclid` and the like). With `ignoreQueryParameters` the query is set aside whole.

A page whose redirect ends on a page already read is not counted again.

## Order and limits

- The start page is first, then the sitemap's pages, then the pages those link to, and so on. The start page and the sitemap's are at depth 0.
- `limit` pages are read at most: 10,000 over the API, as in v2, and 100 from the command line unless asked for more. `maxDiscoveryDepth` limits the depth.
- `maxConcurrency` pages are read at a time, 4 by default. [Spacing](reading.md#requests) applies whatever the number.
- `delay` seconds between pages sets concurrency to 1.
- When a site answers that it is asked too often (`rate_limited`), the crawl leaves it alone for as long as it says, up to an hour, or for 30 seconds when it does not say, and then reads the page again. After five such pauses without a page between them, its pages are listed as failed.

## robots.txt

- It is read once per host for a crawl, with webb's identity. The group for `webb` is used, or else the one for `*`, as RFC 9309 describes.
- When it does not exist, everything is allowed. When the server fails to answer for it, the crawl of that host fails with `robots`: the site may well have said no.
- `Crawl-delay` is kept up to 30 seconds.
- `ignoreRobotsTxt` turns it off. It is for sites the user is responsible for.
- A single page (`scrape`, `batch`) is read without asking `robots.txt`: a person named it, as when typing it into a browser.

## Results

- Pages that could not be read are listed with their failures, and do not end the crawl.
- A crawl whose start page could not be read has failed.
- `map` returns addresses with the title where a link gives one, the start address first, then the sitemap's order, then links. `search` keeps the addresses that contain the words, best match first.

## A list of pages

A batch reads the pages it is given, each address once, and follows no links. `maxConcurrency`, 4 by default, and the pauses are those of a crawl.

## On a server

A crawl or batch is a job. Its options, the addresses it knows and the pages it has read are stored as it goes, so after a restart it goes on with what is left. A page being read when the server stopped is read again.

- Ten jobs run at a time, and others wait their turn in the order they came. At most 1,000 unfinished jobs are taken.
- Jobs together read at most 50 pages at a time.
- A finished job can be read for 24 hours, and is then deleted.
- The `headers` of a job may hold a secret. They are stored for as long as it runs, and deleted when it ends.
