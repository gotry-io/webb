# 0007. Language models are optional and the user's own

- Status: accepted
- Date: 2026-12-26

## Context

A language model can turn a page into fields without a selector, summarize a change, and judge whether it matters. It also costs money per page, sends the page to a third party, and gives a different answer from one run to the next.

## Decision

- webb works fully without a language model. Reading, extraction with selectors, and finding changes never use one.
- A user may configure a model with their own key, at any provider with an OpenAI-compatible or Anthropic API, a local one among them. Then answers about a page (`ask`), summaries of pages and of changes, and judgments of changes become available ([design](../design/language-models.md)).
- Nothing is sent to a model unless the request or the monitor asks for a feature that needs one.
- A model's output is marked as such and never replaces what the page said: it stands under a member of its own, `model`, and not among the formats and values.
- A model may decide whether a change is sent. The change is recorded in any case, and one that could not be judged is sent.

## Rationale

- Monitors run thousands of times. What decides whether a page changed must be repeatable and free.
- Users choose the price, the quality and who sees their pages.
- Formats are made by rules, cost nothing and are the same each time. Whoever asks a model for something should have to say so by another word, and find the answer in another place.
- A page can hold text that is written for a model. What such a text can win must not be more than a wrong judgment is.

## Alternatives considered

- A model as the default way to extract: easier to start with, and unpredictable in cost and result.
- `json` and `summary` as formats beside `markdown`, as Firecrawl has them: a model's answer would stand among what the page says, and a crawl's cost would hang on one word in a list.

## Consequences

- Without a model, a request for `ask` or `summary`, and a monitor with `notify_about` or `notify_summary`, are refused with a message that says how to configure one.
- A monitor does not compare what a model read in a page. It compares what rules give, and a model is asked about what they found.
