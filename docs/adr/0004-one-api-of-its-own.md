# 0004. One API of webb's own

- Status: accepted
- Date: 2026-12-26

## Context

Programs reach webb over HTTP. Comparable tools, in December 2026, share no format that a new one could follow:

| Tool | Shape |
|---|---|
| Firecrawl v2 | Routes for each operation, camelCase, `success` in every answer, credits; an error page is content with its status beside it |
| Crawl4AI 0.9 | `POST /crawl` with the names and parameters of its Python classes; `success` for each page |
| Jina Reader | An address after the service's own, options in request headers, an answer in text or JSON |
| Tavily Extract | A list of addresses, snake_case, pages under `results` and failures under `failed_results` |
| changedetection.io | Resources with `GET`, `POST`, `PUT` and `DELETE`, snake_case |

Taking over the format of one of them gives webb its client libraries. It also gives webb its credits and teams, options that webb would have to accept without doing anything, and answers that leave open whether a page was read.

## Decision

- webb has one API, designed for what webb does, under `/v1` ([design/api.md](../design/api.md)).
- **The status says whether it worked.** An answer with 2xx holds what was asked for, and any other holds an `error` with a code. A page that could not be read is an error, alone and in a crawl, in the same form.
- **One name for each thing.** An option is called the same in the API, on the command line and in a monitor: `include_paths` is `--include-paths`.
- **Nothing is ignored.** An option webb does not know, or that cannot work with the others, is refused by name.
- **A crawl is a resource,** whether it follows a site or reads a list of addresses. Its pages come in one list, those that could not be read among them.

## Rationale

- A program that acts on what a page says has to know that the page was read. The form of an answer is the first place to say so.
- The same words everywhere mean that what was tried on the command line can be copied into a request or a monitor.
- The API is JSON over HTTP, which any HTTP client can use without a library.

## Alternatives considered

- **The format of an existing tool:** see above. It would also change when that project decides.
- **An API of its own and a compatible one beside it:** two contracts for the same operations, both to be documented, tested and kept.

## Consequences

- No client library exists that webb could take over. A [description in OpenAPI](../design/openapi.md) is what clients are made from, for any language.
- For TypeScript webb has [a library of its own](../design/typescript.md): the operations and their types made from that description, and by hand what each program would have to write again, such as when to ask a second time. For another language there is one when somebody needs it.
- From the first release on, `/v1` changes [by addition](../design/release.md#what-stays-as-it-is).
