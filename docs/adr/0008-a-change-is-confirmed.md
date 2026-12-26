# 0008. A change is what two reads agree on

- Status: accepted
- Date: 2026-12-26

## Context

Pages differ from one read to the next without having changed: a server under test shows another variant, a block fails to load, a counter moves. A watcher that reports every difference teaches its user to ignore it.

## Decision

- When a monitor finds a page different from what it holds, it reads the page once more. The change is recorded only if both reads agree on it.
- Differences between the two reads themselves are dropped. When nothing else is left, the page counts as unchanged.
- A failed read is never a change. It is reported as a failure, and what the monitor holds stays.

## Rationale

- One more read, only when something differs, costs little and removes most false alarms.
- The rule needs no knowledge of the page.

## Alternatives considered

- Waiting for the next scheduled read: a day late for a daily monitor.
- Judging each difference with a language model: see [ADR 0007](0007-optional-language-models.md).

## Consequences

- A page that shows something different on every read never reports that part. Its monitor lists it as unstable.
