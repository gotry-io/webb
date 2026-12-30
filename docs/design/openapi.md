# The API's description in OpenAPI

[`internal/api/openapi.json`](../../internal/api/openapi.json) describes the [HTTP API](api.md) for programs: clients are generated from it, [webb's own for TypeScript](typescript.md) among them, tools import it, and the [website's reference](website.md#the-api-reference) is made of it. This says how it is kept true, and what it is made for.

## Where it is

- A server gives it at `GET /v1/openapi.json`: that of the version that answers, whichever it is. The message to a route that nobody knows names it. It takes the token, as every route but `/health` does.
- It leaves out `/mcp`, where the server answers [AI assistants](mcp.md#by-address): what is sent there is described by the protocol, and the tools by the answer to `tools/list`.
- The repository holds it, so that a client can be generated without a server, for a release from the release's tag.

It is a file next to the code that answers, and built into the program.

## Where each fact is

Names, types, defaults and limits are decided in the code, and meanings in the design documents. The description repeats both, so tests compare it with both. [`openapi_test.go`](../../internal/api/openapi_test.go) compares it with the code and the documents, and [`description_test.go`](../../internal/api/description_test.go) with a running server. None of these can change alone:

| In the description | Is held to | How |
|---|---|---|
| Routes, parameters | the server's | The two lists are the same |
| Options and their types | the Go types requests are read into | Member by member |
| Defaults | the values a request is read over | As JSON |
| Limits, sets of values, the examples of options | what the server takes | They are taken, and so are the first and the last value that is allowed. The ones beyond are refused, by the option's name |
| Answers: members, types, which are always there | the Go types they are written from | Member by member |
| Answers as they are | a running server | Every answer in the tests of `internal/api` is validated, a member the description does not know being a mistake |
| Errors: codes and their status | the constants, and the function that answers with them | Each has an example under its status |
| Sets of values in answers, such as `state` | the constants | The two lists are the same |
| What an option or a code means | the tables of [api.md](api.md) and [reading.md](reading.md#failures) | The text begins with that of the table, word for word, links included |
| Examples | their schemas and a running server | Requests are sent, with a site of the test's own for `example.com` |

So a new option is written in the table of `api.md`, in its Go type and in the description, and the tests name what is missing.

### Written by hand

Two arrangements were compared:

| | Generated from the Go types | Written by hand, and compared |
|---|---|---|
| Comes by itself | Names, types, defaults, which members are always there | Nothing |
| Is written by hand all the same | Meanings, limits, sets of values, examples, errors, statuses, parameters: over four fifths of the file, in Go or in comments | Everything, in the form it is read in |
| Needs besides | A generator, with exceptions for durations, for options with two forms and for types within functions; the file it writes; the tests for limits, errors and examples | The tests, which read the types as a generator would |
| When it goes wrong | A wrong type gives a wrong description | A difference between the two is a failing test |

Generating would save the smaller part and need most of the tests as well. It would also describe an accident, such as a member that got the wrong type, as if it were meant.

Comparable tools, in December 2026: changedetection.io writes its description by hand and asks contributors to keep it in step. Firecrawl does too, and its repository held one of the version before until [October](https://github.com/firecrawl/firecrawl/pull/5303). Without a test, that is what happens to a file nobody runs.

### JSON

The API speaks JSON, Go reads it without a library, and every tool takes it. YAML would be easier to write, and need a library to be read and a second form to be served.

## What it says

- **OpenAPI 3.1,** whose schemas are JSON Schema 2020-12, so that any validator can use them. 3.2 has nothing the API needs, and openapi-generator does not read it yet:

  | December 2026 | 3.0 | 3.1 | 3.2 |
  |---|---|---|---|
  | [oapi-codegen](https://github.com/oapi-codegen/oapi-codegen) 2.9 | yes | yes | partly |
  | [openapi-generator](https://github.com/OpenAPITools/openapi-generator) 7.29 | yes | "beta" | no |
  | [openapi-typescript](https://openapi-ts.dev) 7.13 | yes | yes | partly |
  | [Scalar](https://scalar.com/scalar/scalar-api-references/openapi), [Redoc](https://github.com/Redocly/redoc) | yes | yes | yes |

- **Requests are closed, answers are open.** An option webb does not know is refused, and the schemas of requests say so. An answer may get members, and those of answers leave room for them: `/v1` changes by addition.
- **Sets of values are listed,** those of answers too, though they may grow. A client that is to outlive an addition is generated to let through what it does not know (`enumUnknownDefaultCase` of openapi-generator).
- **Defaults are values that can be sent,** since some clients send them: `max_depth` is -1 unless said otherwise.
- **Some rules are in words only:** that a crawl names one of `url` and `urls` and a monitor one of `site` and `urls`, that options exclude each other, how long a duration may be. JSON Schema could say the first with `oneOf`, and generators make two types of it.
- **An error is one schema,** `ErrorAnswer`, whatever the status, so that a client has one type to handle. Each response has an example for each code that comes with it.
- **Its version** is that of `/v1`, in the three numbers package managers ask for.

**Webhooks** are left out. OpenAPI has a place for them, and generators make a function of each that sends one to webb; that of openapi-generator for TypeScript does not compile. What a [webhook](notifications.md#webhooks) is sent holds a change as `GET /v1/changes` gives it, so its receiver has the type.

## Tools

The description was tried with these, against a running server:

| Tool | Result |
|---|---|
| oapi-codegen, Go client | Works. A crawl's page is one of two types: one with an `error` was not read |
| openapi-generator, Python client | Works |
| openapi-generator, TypeScript with `fetch` or axios | Compiles |
| openapi-typescript with openapi-fetch | Works with `--default-non-nullable=false`. Without it, every option that has a default is required |
| Redocly's `lint`, Redoc, Scalar | Valid; both show it whole |

What they need of a description: names of parameters that no schema has, since both become types; one tag for each operation; and plain text for a server's name.

## The validator

The tests use [`github.com/santhosh-tekuri/jsonschema`](https://github.com/santhosh-tekuri/jsonschema) 6 (Apache-2.0), which also checks [what a language model answers](language-models.md#how-it-is-asked). Compared:

| | For | Against |
|---|---|---|
| santhosh-tekuri/jsonschema | Passes the whole test suite of JSON Schema 2020-12; checks `format`, so that a time is one; needs no module that webb does not have | |
| google/jsonschema-go | No dependencies | Does not check `format` |
| kin-openapi, libopenapi | Know OpenAPI itself, and match requests to operations | Six and more modules; their validators leave room for unknown members, which is what the tests look for |

What of OpenAPI the file uses, the tests read strictly into types of their own, so a keyword that is misspelled fails too.
