# webb for TypeScript

Asks a [webb](https://github.com/gotry-io/webb) server: read a page, a site or a list of pages, watch them, and take what changed. For programs that run on a server, in Node 24 or later. It has no dependencies. A project in TypeScript needs `@types/node` beside it, since the library's types speak of Node's own, such as the headers of a request.

```ts
import { Webb, WebbError } from "@gotry-io/webb";

const webb = new Webb(); // WEBB_URL and WEBB_TOKEN, or { url, token }

try {
  const page = await webb.scrape({ url: "https://shop.example.com/lamp", fields: { price: ".price" } });
  console.log(page.title, page.fields?.price);
} catch (error) {
  if (error instanceof WebbError && error.code === "not_found") console.log("It is gone:", error.status);
  else throw error;
}
```

Each operation of the [API](https://github.com/gotry-io/webb/blob/main/docs/design/api.md) is a method, with the API's own names for options and answers. An editor shows what each means.

```ts
// The pages of a site, as they are read
const crawl = await webb.startCrawl({ url: "https://docs.example.com/guide", limit: 500 });
for await (const page of webb.getCrawlPages(crawl.id)) {
  if ("error" in page) console.log(page.url, page.error.code);
  else console.log(page.url, page.title);
}

// What changed, on and on. Keep the id of a change once the work with it is done, and begin there the next time.
for await (const change of webb.listChanges({ cursor: kept, wait: "1m" })) {
  await work(await webb.getChange(change.id));
  await keep(change.id);
}
```

- **It asks again by itself** when webb is busy or does not answer, up to four times, and only what does nothing twice. `retries` says how often.
- **`signal`** ends a request or a loop: `webb.getMonitor("pricing", { signal: AbortSignal.timeout(5000) })`.
- **An error has a `code`,** the page's `status`, and `webbStatus`, that of webb's answer. `no_answer` says that no webb server answers at the address, and `answer_lost` that one does, but its answer to this request did not come.
- **`readWebhook(secret, headers, body)`** checks that a webhook comes from webb, and gives what it holds.

[How it works, and why](https://github.com/gotry-io/webb/blob/main/docs/design/typescript.md)
