# 0009. A page with scripts is read both ways

- Status: accepted
- Date: 2026-12-26

## Context

A plain request takes milliseconds and Chromium takes seconds, so it is tempting to use Chromium only for the pages that need it. Which ones do cannot be told from what a plain request brings. Of 152 pages of documentation, prices and news read both ways, 17 held under 70 % of their text without their scripts, and nothing said so: they had a title, a menu and some sentences. Placeholders, empty elements, unfinished streams and the traces of a framework were as common on the pages that were complete.

A program or a model that is given a part of a page takes it for the whole. That is the failure webb is not to have.

## Decision

In the automatic mode, a page that holds scripts is read twice: with a plain request, and in Chromium, which asks for it as soon as the first script has come. The answer is Chromium's, unless Chromium failed or shows much less than the server sent.

A crawl [learns](../design/reading.md#what-a-crawl-learns) while it runs, for each kind of page a site has. When several pages were the same both ways, others that are built of nothing but what these are built of are read plainly, and one in ten still both ways. A monitor does not take one page for another like it: it compares two readings of a page, and small as the difference between the ways may be, it would be told as a change. It knows each page by itself. Where Chromium has shown just what the server sent, and the server sends the same again, the page is [known by that](../design/monitoring.md#without-chromium), and one reading in ten is still made both ways, or one a day.

## Rationale

- Comparing is the only test that was right on every page measured.
- What Chromium shows is what a reader sees. What the server sent still counts: some pages show less in a browser that has agreed to nothing and clicked nowhere.
- A single page always takes the same way, so an answer does not depend on what was read before it.
- Nothing in a page says by itself whether it is whole. Beside others of its site it does: what a script writes has its place in the page, and that is one the whole pages do not have.

## Alternatives considered

- **Signs in the HTML** that a page is unfinished: wrong in both directions, see above.
- **Chromium for every page:** files, feeds and static pages gain nothing, and pages that show less than they hold lose.
- **A crawl that learns for the site as a whole:** of 454 pages of eight sites, it would have taken 342 plainly, and 21 of these were incomplete, such as the empty form of a reference that a script writes beside the articles of a manual. That form loads the same scripts as the articles do, so the scripts alone do not tell them apart either.
- **Remembering for each site, between requests, what it needs:** faster, but one site mixes both kinds of page, and the same request would give different answers on different days.
- **A list of sites:** never complete, and somebody has to keep it.
- **A monitor that always reads both ways:** nine tenths of what it takes from the machine is Chromium's, and most of that went into lists that are read every half hour and that no script adds to.
- **A monitor that leaves Chromium out only where a page's scripts ask the site for nothing:** it would need no tenth reading. Two in three of the pages whose scripts add nothing ask for something all the same, to measure or to say which cookies there are, and nothing tells such a question from one whose answer will be on the page one day.

## Consequences

- A page with scripts takes seconds. `browser: never` reads in milliseconds, for those who know their pages.
- The site is asked twice for such a page.
- What a script begins to add to a page, while the server goes on to send the same, is found by a monitor up to ten readings later, or a day. `browser: always` has it found at the next.
- A crawl of a site whose pages are built of many things reads more of them in Chromium than it would need to.
- Without Chromium installed, webb reads what the server sends, and the documentation says what that means.
