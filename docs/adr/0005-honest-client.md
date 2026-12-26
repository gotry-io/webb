# 0005. webb says who it is and evades nothing

- Status: accepted
- Date: 2026-12-26

## Context

Many sites refuse automated clients. Services that sell scraping answer with rotating addresses, disguised browsers and CAPTCHA solving, in a race that needs constant work and that the site's owner has not agreed to.

## Decision

- Requests carry webb's name and version in `User-Agent`, in Chromium too, where they follow the browser's own. A user may set other headers for their own requests.
- webb does not disguise the browser, solve CAPTCHAs, or rotate addresses to get past a refusal.
- A page that refuses webb fails as `refused` or `challenge`, with what was seen.
- In the automatic mode, a page that refuses a plain request is tried once in Chromium, under the same name. That is a different capability, not another identity.
- A crawl follows the site's `robots.txt`, unless its user turns that off for a site they are responsible for. Requests to one host are spaced, and `Retry-After` is kept.
- Users may route requests through a proxy, for everything or [by name](../design/reading.md#proxies) for a page, or use a browser running elsewhere. webb uses the one they chose and never tries another.

## Rationale

- Site owners can recognize webb, limit it or allow it.
- A named failure tells the user what to do next. A silent wrong page does not.
- The effort of the race would come out of everything else.

## Alternatives considered

- Presenting as an ordinary browser by default: more pages would open at first, until sites recognize it, and their owners would have no way to address webb.

## Consequences

- Some sites cannot be read with webb alone. The documentation says so.
