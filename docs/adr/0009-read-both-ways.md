# 0009. A page with scripts is read both ways

- Status: accepted
- Date: 2026-12-26

## Context

A plain request takes milliseconds and Chromium takes seconds, so it is tempting to use Chromium only for the pages that need it. Which ones do cannot be told from what a plain request brings. Of 152 pages of documentation, prices and news read both ways, 17 held under 70 % of their text without their scripts, and nothing said so: they had a title, a menu and some sentences. Placeholders, empty elements, unfinished streams and the traces of a framework were as common on the pages that were complete.

A program or a model that is given a part of a page takes it for the whole. That is the failure webb is not to have.

## Decision

In the automatic mode, a page that holds scripts is read twice: with a plain request, and in Chromium, which asks for it as soon as the first script has come. The answer is Chromium's, unless Chromium failed or shows much less than the server sent.

A crawl learns while it runs. When a site's pages have been the same both ways several times in a row, its next ones are read plainly, and one in ten still both ways. A monitor does not: it compares two readings of a page, and small as the difference between the ways may be, it would be told as a change.

## Rationale

- Comparing is the only test that was right on every page measured.
- What Chromium shows is what a reader sees. What the server sent still counts: some pages show less in a browser that has agreed to nothing and clicked nowhere.
- A single page always takes the same way, so an answer does not depend on what was read before it.

## Alternatives considered

- **Signs in the HTML** that a page is unfinished: wrong in both directions, see above.
- **Chromium for every page:** files, feeds and static pages gain nothing, and pages that show less than they hold lose.
- **Remembering for each site, between requests, what it needs:** faster, but one site mixes both kinds of page, and the same request would give different answers on different days.
- **A list of sites:** never complete, and somebody has to keep it.

## Consequences

- A page with scripts takes seconds. `browser: never` reads in milliseconds, for those who know their pages.
- The site is asked twice for such a page.
- Without Chromium installed, webb reads what the server sends, and the documentation says what that means.
