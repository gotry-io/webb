# 0004. One API, compatible with Firecrawl v2

- Status: accepted
- Date: 2026-12-26

## Context

An API needs client libraries, integrations and documentation before many people can use it. Firecrawl's v2 API is widely used, has SDKs in nine languages, and is [published as an OpenAPI document](https://docs.firecrawl.dev/api-reference/v2-introduction). It covers scraping, batches, crawling, mapping and, on the hosted service, monitoring.

## Decision

- webb's API is the v2 API, under `/v2`, for the operations webb has. There is no second API of webb's own.
- What v2 has no field for is added as a field beside the others, listed in [design/api.md](../design/api.md).
- An option webb does not have is refused by name with status 400, unless leaving it out cannot be noticed in the result. The options accepted without effect are listed there too.
- A page that could not be read fails. Where Firecrawl returns the error page with its status as content, webb returns `success: false` with a code.
- The implementation follows the published documentation only. Firecrawl's source is under AGPL-3.0, and none of it is copied or translated into webb.

## Rationale

- Existing code, SDKs and integrations work after changing one address.
- Monitoring in the same shape gives Firecrawl's hosted feature to people who run their own server.
- One API is one thing to learn, document and test.

## Alternatives considered

- An API of webb's own with a compatible layer: two contracts for the same operations, one of which few people would use.

## Consequences

- The shape of the API follows a project webb does not control. webb implements v2 as documented; a later version of Firecrawl's API is a decision of its own.
- Fields about credits are present where an SDK reads them, and are zero.
- "Firecrawl" is used only to say what webb is compatible with. The projects are not affiliated.
