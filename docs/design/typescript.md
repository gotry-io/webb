# The library for TypeScript

[`clients/typescript`](../../clients/typescript) is the [HTTP API](api.md) as a package for programs in TypeScript and JavaScript that run on a server. This says what is in it, and why it is no more than that.

```ts
import { Webb } from "@gotry-io/webb";

const webb = new Webb(); // WEBB_URL and WEBB_TOKEN, or { url, token }

const page = await webb.scrape({ url: "https://shop.example.com/lamp", fields: { price: ".price" } });
console.log(page.title, page.fields?.price);
```

## Two parts

| | Made from [`openapi.json`](openapi.md) | Written by hand |
|---|---|---|
| Holds | Each operation as a method, with the name the description gives it; the types of what is sent and answered, with their descriptions | Sending a request, asking again, time limits, the error, going through a list, reading a webhook |
| Changes | With the API | When programs need something else |

- **What webb learns is there at once.** A new option, a new member of a page or a new operation is in the library when its generator has run. A test fails until it has.
- **Options go to the server as they were given, and answers come back as they came.** Nothing in between knows them by name, so none is left out, and names are the API's: `include_paths`, `final_url`. A server newer than the library takes its new options and gives its new members; only their types are missing.
- **It decides nothing about pages.** What a failure means to a program is the program's affair.

Its users would otherwise write both parts themselves. Two programs that did had the same rules for asking again, and types with 9 of the 30 members of a page.

## The methods

The arguments are what stands in the route, then the request's body, then an object with the parameters of the address and [how to ask](#asking):

| | |
|---|---|
| `webb.scrape({ url })` | A page |
| `webb.startCrawl({ url, limit: 500 })` | A crawl |
| `webb.getCrawl(id, { wait: "1m" })` | The crawl, once it has ended or after a minute |
| `webb.putMonitor("pricing", { urls, schedule: "every 30m" })` | The monitor, and what writing it did |
| `webb.listChanges({ monitor: "pricing", cursor })` | The changes after a cursor |
| `webb.getOriginal(change.id)` | A file: a [`Blob`](https://nodejs.org/api/buffer.html#class-blob) with its type |

`url` is where the server is, `http://127.0.0.1:9322` unless it is given or `WEBB_URL` says otherwise. `token` is `WEBB_TOKEN` unless given. As on the command line, a token is refused for an `http` address on the public internet, where others could read it.

### Lists

A list that comes in parts can be awaited for one part, as the API answers it, or gone through item by item:

```ts
const { changes, next_cursor } = await webb.listChanges({ last: 20 });

for await (const page of webb.getCrawlPages(crawl.id)) {
  if ("error" in page) console.log(page.url, page.error.code);
}
```

- **It asks for the next part when all of this one was taken,** and ends where the API says that the list does.
- **The pages of a crawl** come until the crawl has ended, those not read yet too. The server is asked with `wait`, and so answers when there are more.
- **The changes** end with the newest there is. With `wait` they go on: the loop takes each new one until it is left or its `signal` ends it.

A program that follows changes keeps its place itself, once it has done its work with a change. The `id` of a change is a cursor:

```ts
for await (const change of webb.listChanges({ cursor: kept, wait: "1m" })) {
  await work(change);
  await keep(change.id);
}
```

A library that kept the cursor would have to know when the work is done. Killed in between, the program gets this one change again and misses none.

## Asking

Each method takes these beside its parameters:

| | |
|---|---|
| `signal` | An [`AbortSignal`](https://nodejs.org/api/globals.html#class-abortsignal) that ends the request, the pauses and the loop over a list. The promise is rejected with the signal's reason |
| `retries` | How many times to ask again: 4 unless said otherwise, for the whole client in `new Webb({ retries })` |

### Asking again

| What happened | A request that reads | One that changes something |
|---|---|---|
| No connection: refused, no such name, no route, nothing within 30 seconds | again | again |
| 429: the server is `busy`, or a proxy before it is | again | again |
| The connection broke, 500, 502, 503 and 504 | again | not |
| No answer in [the time there is](#time-limits) | not | not |
| Everything else: a page that cannot be read, a request that is refused, a certificate | not | not |

- **What reads** are all operations with `GET`, and `scrape`, `map` and `tryMonitor`. What a page is sent may be [sent again and again](reading.md#forms-and-search-apis).
- **What changes something** is asked for again only when the server certainly did not do it. A crawl that was started before the connection broke would run twice, and a monitor that was deleted would be unknown. A new operation of the API counts as one of these until somebody says that it reads.
- **A page's failure** has been dealt with by the server, which reads again [where that helps](reading.md#failures).
- **The pauses** are 1, 2, 4 and 8 seconds, so that a server can be restarted meanwhile, or as long as `Retry-After` says, and up to a quarter more, so that programs that were sent away together do not come back together. When `Retry-After` asks for more than a minute, the program gets the error, with the seconds in `retryAfter`: it knows better what to do meanwhile.

A loop that is to outlast any failure of the server says so with `retries: Infinity`. It is not so by itself, since nobody would hear of a server that is gone.

### Time limits

The server limits how long everything takes, so the library limits only how long nothing is heard from it: 30 seconds to connect, and then as long as the request may take by itself, and 30 seconds:

| | May take |
|---|---|
| `scrape`, `map`, `tryMonitor` with `read` | Their `timeout`, or its default. With `ask` or `summary` [5 minutes](language-models.md#bounds) more |
| What has a `wait` | As long as that |
| `testDestination` | [2 minutes](notifications.md#an-attempt) |

- **There is no option for it.** A program that wants to wait less has `signal: AbortSignal.timeout(5000)`, and to wait longer would bring nothing.
- **The limit holds for the answer's body too,** and begins again with each piece of it, so a large answer over a slow line comes through, and one that stops coming does not hold the program forever.
- **`node:http` and not `fetch`:** the one in Node gives up when an answer has not begun after 300 seconds, which only a package besides Node could change ([undici's documentation](https://undici.nodejs.org/#/docs/api/Client.md), tried with Node 26.15). A page may take 5 minutes, and a language model 5 more.

## Errors

Everything that goes wrong is a `WebbError`, but for what the `signal` ended and what the program itself did wrong, such as an address that is none, which is a `TypeError`:

```ts
try {
  await webb.scrape({ url });
} catch (error) {
  if (error instanceof WebbError && (error.status === 404 || error.status === 410)) return remove(url);
  throw error;
}
```

| | |
|---|---|
| `code`, `message`, `status`, `retry_at`, `ways` | [As the API gives them](api.md#errors), a code the library does not know too. `status` is the page's own |
| `webbStatus` | The status of webb's answer |
| `retryAfter` | The seconds after which webb is to be asked again, when it said so |

The library has three codes of its own, and a test sees to it that the API has none of them:

- `no_answer`: no webb server answers at the address. There is no connection, or something else answers, such as a proxy or a login page.
- `answer_lost`: webb is there, and its answer to this request did not come. The connection broke, the time was over, or a proxy on the way gave up. What was to be changed may have been.
- `not_from_webb`: a [webhook](#webhooks) has no valid signature.

In the first two, `cause` is what Node said, and `webbStatus` is there when something did answer.

**Whether webb is there, webb says.** A connection does not: a tunnel, a proxy and the published port of a container take one for a server that is gone, and then it breaks as it does when one answer is lost. So once a request that had a connection is given up, the library asks for [`GET /health`](api.md#operations) over a new one, and says `answer_lost` when webb answers within 10 seconds. A program that stops when webb is away, and goes on with the next page when one is lost, goes by the code.

`status` is the page's status, since that is its name in every answer of the API, in a crawl and in a change too. The libraries of others call the server's status so, and need no second one: their server is what was asked for.

## Webhooks

```ts
const event = readWebhook(secret, request.headers, body);
if (event.type === "crawl.ended") console.log(event.data.id, event.data.state);
```

`readWebhook` checks the [signature](notifications.md#webhooks) and that it was made in the last five minutes, the time that the standard's own libraries allow, and gives what webb sent: `id`, by which one that comes twice is known, `type`, `timestamp` and `data`, whose type follows from `type`. `body` is what came over the line. A body that a framework has parsed already is refused at once with a `TypeError`: written again, it is other bytes with another signature, which is what users of such functions ask about most.

## What is left out

- **A browser's page as a user:** the token would be public, and webb refuses requests from other sites' pages.
- **Methods for several steps,** such as one that starts a crawl and collects its pages in a list: a crawl can have 100,000, and the loop is two lines.
- **Checks of what is sent.** The server's are complete and say what was probably meant.
- **Hooks, logging, a `fetch` of the program's own:** none was needed so far.

## The package

- **An ES module for Node 24 and later,** JavaScript with declarations. Node does not read TypeScript within `node_modules`. The sources use only types that Node can strip, so the tests run on them as they are.
- **No dependencies.** TypeScript and Node's types are needed to build it.
- **It is not published.** `package.json` says `private`, so that nobody does it by accident. `npm pack` in `clients/typescript` makes the file that `npm install` takes.
- **What its users build on** changes by addition from the first release on, as [the rest](release.md#what-stays-as-it-is) does.

### The generator

[`clients/typescript/generate`](../../clients/typescript/generate) writes `src/api.ts`: `go generate ./clients/typescript/generate`. Its test, which runs with all others and without Node, compares the file with what the description says now.

| December 2026 | openapi-typescript 7.13 | @hey-api/openapi-ts 0.99 | A generator of webb's own |
|---|---|---|---|
| Writes | Types | Types, methods and an HTTP client | Types and methods |
| Names | `components["schemas"]["Page"]` | `Page`, among 221 types: each request and answer has some of its own | `Page` |
| Sets of values that may grow | Closed | Closed | Closed in what is sent, open in what is answered |
| Lists, and what may be asked for again | By hand, for each | By hand, for each | From the description, and one list of names |
| Needs | 32 packages, and TypeScript 5: not 7, which builds the package | 51 packages, and TypeScript | Go, which the repository has |

The description uses a small part of OpenAPI, and what the generator does not know in it is an error.

## Compared

Libraries for APIs like this one, from their packages, and what their users report, in December 2026:

| | Here |
|---|---|
| **Firecrawl** (`firecrawl` 4.61, with axios and zod) writes its requests option by option. Its users keep finding options that the API knows and the library drops [without a word](https://github.com/firecrawl/firecrawl/issues/3940), or [does not have](https://github.com/firecrawl/firecrawl/issues/4535) | Options are passed on as they are |
| Its first errors were texts [without a status](https://github.com/firecrawl/firecrawl/issues/725) | `code`, `status` and `webbStatus` |
| It asks again after a 502 only. **OpenAI** (7.82) and **Anthropic** (1.25) ask again twice, after half a second and another one, after 408, 409, 429, 5xx and no connection. **Stripe** (23.4) sends each change with a key, by which its server knows a repeated one, and [does not ask again after a 429](https://github.com/stripe/stripe-node/issues/1885) | By what the request does. Keys would need the server to keep them, and only `startCrawl` would gain |
| Anthropic's waits as long as `Retry-After` says, [for hours if need be](https://github.com/anthropics/anthropic-sdk-typescript/issues/1332); OpenAI's ignores more than a minute and asks too early | Over a minute, the program is told |
| Those of OpenAI and Anthropic tell a time that was over from any other failure of the connection, and Stripe's has one error for both. None says whether the server is there | `answer_lost` and `no_answer` |
| OpenAI's limit covered the head of an answer and not its body, and [a program hung for 37 minutes](https://github.com/openai/openai-node/issues/1825) | The limit covers both |
| OpenAI's package takes [over 20 MB](https://github.com/openai/openai-node/issues/2897), for source maps, sources and a second form for `require` | One form, without maps. Node can `require` it too |
| Those of OpenAI, Anthropic and Stripe have a list be awaited or gone through | The same |
