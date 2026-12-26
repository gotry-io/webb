# 0007. Language models are optional and the user's own

- Status: accepted
- Date: 2026-12-26

## Context

A language model can turn a page into fields without a selector, summarize a change, and judge whether it matters. It also costs money per page, sends the page to a third party, and gives a different answer from one run to the next.

## Decision

- webb works fully without a language model. Reading, extraction with selectors, and finding changes never use one.
- A user may configure a model with their own key, at any provider with an OpenAI-compatible or Anthropic API, a local one among them. Then `json` and `summary` formats, change summaries and judgments become available.
- Nothing is sent to a model unless the request or the monitor asks for a feature that needs one.
- A model's output is marked as such and never replaces what the page said.

## Rationale

- Monitors run thousands of times. What decides whether a page changed must be repeatable and free.
- Users choose the price, the quality and who sees their pages.

## Alternatives considered

- A model as the default way to extract: easier to start with, and unpredictable in cost and result.

## Consequences

- Without a model, a request for `json` or `summary` is refused with a message that says how to configure one.
