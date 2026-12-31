# 0008. A change is what two reads agree on

- Status: accepted
- Date: 2026-12-26

## Context

Pages differ from one read to the next without having changed: a server under test shows another variant, a block fails to load, a counter moves, a clock goes on. A watcher that reports every difference teaches its user to ignore it. One that leaves out a real change is worse: its user believes that nothing happened.

## Decision

- When a monitor finds a page different from what it holds, it reads the page once more. The change is what two of the three say: the two reads, and what is held. Where each read says something else, what is held stays.
- What comes and goes waits, and is told once it has stayed for a day. That is what the page has twice stopped saying within 7 days, and a place in which two reads each had something of their own. That one read has it and the other says what is held is no sign yet: a site whose servers take over a change one by one looks the same. What a [condition](../design/monitoring.md#conditions) is about does not wait: its user has said that it matters.
- What the page's scripts add is known by Chromium alone. Where a plain answer stands in for a page of which Chromium showed much less, what it lacks waits for a day in the same way, and does so for a condition too: the page may never have stopped saying it.
- A line in which only whole numbers grow is told once a day after the third time within 7 days. Both reads agree on such a number, and it tells its reader the same each time.
- Of an [entry of a list](../design/monitoring.md#entries-of-a-list) both reads have to say that what somebody waits for is so. The values may differ: a count that moves by the minute would never be told otherwise, and it is above 100 in both.
- What only moved, and a clock that names the same moment, is no change ([monitoring.md](../design/monitoring.md#what-does-not-count)).
- **Whenever in doubt, it is a change.** What is not told is listed with its reason.
- A failed read is never a change. It is reported as a failure, and what the monitor holds stays.

## Rationale

- One more read, only when something differs, costs little and removes most false alarms.
- The rules need no knowledge of the page and no settings by its user.
- Two of three is a majority for each line, so a part that is different on every read does not hide a price beside it that changed.
- Variants that are the same in both reads look like changes. Only time tells the two apart: a change stays.

## Alternatives considered

What others do is taken from their documentation in December 2026.

- **Waiting for the next scheduled read:** a day late for a daily monitor.
- **Judging each difference with a language model,** as Firecrawl and Visualping do: see [ADR 0007](0007-optional-language-models.md).
- **Telling only what is none of the last states,** as urlwatch offers with `compared_versions` and Distill with a condition on previous texts: a price that returns to what it was would never be told.
- **Ignoring order, or lines seen before,** as Firecrawl does and changedetection.io offers: two plans that exchange their prices would be the same.
- **Settings for the user,** such as patterns to ignore or how much has to change: the noise would have to be known beforehand, and a changed price is a tiny share of a long page. `include` and `exclude` are there for what is known.

## Consequences

- A page that shows something different on every read never reports that part. Its monitor lists it as unstable.
- The third time that a page moves between the same two states within a week is told a day late. A product that sells out and comes back twice is told of at once each time.
- A number that somebody waits for and that grows several times a week is told up to a day late, unless a condition names it.
- A change that lasts for less than one check is never seen, as with any schedule.
