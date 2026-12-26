# Changelog

User-visible changes by version. Versions follow [Semantic Versioning](https://semver.org).

## [Unreleased]

- `webb scrape` reads pages as Markdown, HTML, links or screenshots. It uses Chrome or Chromium when a page needs it.
- `webb crawl` reads a site from its sitemaps and links, following `robots.txt`, and prints or saves each page.
- `webb map` lists a site's addresses.
- `webb serve` offers scrape, map, crawl and batch over HTTP in the format of the Firecrawl v2 API. Crawls and batches go on after a restart.
