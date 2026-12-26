# Changelog

User-visible changes by version. Versions follow [Semantic Versioning](https://semver.org).

## [Unreleased]

- `webb scrape` reads pages as Markdown, HTML, links or screenshots. A page with scripts is also read in Chrome or Chromium, and the fuller answer is given.
- PDF, Word, Excel and PowerPoint documents, CSV files and RSS, Atom and JSON feeds are read as pages, with their headings, lists, tables and links.
- `webb crawl` reads a site from its sitemaps and links, following `robots.txt`, and prints or saves each page.
- `webb map` lists a site's addresses.
- `webb serve` offers scrape, map, crawl and batch over HTTP in the format of the Firecrawl v2 API. Crawls and batches go on after a restart.
