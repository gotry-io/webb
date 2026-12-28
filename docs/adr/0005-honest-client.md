# 0005. webb says who it is, unless its user has it do otherwise

- Status: accepted
- Date: 2026-12-26, revised 2026-12-28

## Context

Many sites refuse automated clients, and many of them refuse all but a few, whatever these read and how seldom. Services that sell scraping answer with rotating addresses, disguised browsers and CAPTCHA solving, for every page and without a word about it. That is a race which needs constant work. Yet who may read a page, and by what means, differs by person, page and country: a shop's own prices, a public register, one's own account. A tool cannot know it, and its user can.

## Decision

- **By default** requests carry webb's name and version in `User-Agent`, in Chromium too, where they follow the browser's own. A page that refuses webb fails as `refused` or `challenge`, with what was seen. In the automatic mode, a page that refuses a plain request is tried once in Chromium, under the same name.
- **A user may ask for more, by the page:** several [ways out](../design/refusals.md#several-ways-out) in an order of their own, [the browser's own name](../design/refusals.md#the-browsers-own-name) in place of webb's, and [a solver](../design/refusals.md#a-solver-of-the-users-own) of theirs for challenges. Each is off until asked for, and the answer says what was used.
- webb brings no proxies, solves no challenge itself, and makes up nothing about the machine its browser runs on.
- A crawl follows the site's `robots.txt`, unless its user turns that off for a site they are responsible for. Requests to one host are spaced by each way out, and `Retry-After` is kept. None of the options changes this.

## Rationale

- Site owners can recognize webb, limit it or allow it, wherever its user has not decided otherwise.
- A named failure tells the user what to do next. A silent wrong page does not.
- The choice is with the one who knows what they may do, and who answers for it.
- What is built is what a user cannot add from outside: the order, the memory of what worked, one place for all of a page's requests. The race itself stays with those who are paid for it.

## Alternatives considered

- Presenting as an ordinary browser by default: more pages would open at first, until sites recognize it, and their owners would have no way to address webb.
- Never doing any of it: users run a second tool for the pages that refuse, which tells failures from pages less well, or write to webb's proxy what webb could do better.
- A browser changed for the purpose: it follows each version of Chromium late, and opens strange pages with known holes.
- Signing requests, so that a site can be sure of webb's name ([Web Bot Auth](https://developers.cloudflare.com/bots/reference/bot-verification/web-bot-auth/), a draft at the IETF): it helps an operator who has registered at each service that checks it, and can come beside this.

## Consequences

- Some sites cannot be read with webb alone. The documentation says so, and which option may help.
- Whoever uses the options may break a site's terms. The documentation says that this is theirs to judge.
