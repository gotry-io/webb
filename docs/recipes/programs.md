# Use webb from a program

webb gives a program what it gives a person: over HTTP, with [the same options](../design/api.md). These use a [server that runs](../guide.md#5-run-a-server) on the same machine without a token. With one, send `Authorization: Bearer <token>`.

## Read a page

It is one request, and no library is needed.

**Python,** `read.py`:

```python
import json, sys, urllib.error, urllib.request

options = json.dumps({"url": sys.argv[1]}).encode()
try:
    with urllib.request.urlopen("http://127.0.0.1:9322/v1/scrape", options, timeout=90) as answer:
        page = json.load(answer)
except urllib.error.HTTPError as error:
    failure = json.load(error)["error"]
    raise SystemExit(f"{failure['code']}: {failure['message']}")
print(page["title"], page["markdown"], sep="\n\n")
```

**Node,** `read.mjs`:

```js
const answer = await fetch("http://127.0.0.1:9322/v1/scrape", {
  method: "POST",
  body: JSON.stringify({ url: process.argv[2] }),
});
const { error, ...page } = await answer.json();
if (error) throw new Error(`${error.code}: ${error.message}`);
console.log(page.title + "\n\n" + page.markdown);
```

A page that could not be read is an answer with an `error`, whose `code` is one of a [short list](../design/reading.md#failures). [The other options](../design/api.md#reading-a-page), such as `fields`, stand beside `url`.

## An index that stays current

What a search index or a model knows of a site is to follow the site. A monitor reads it again and again, and says which pages are new, changed or gone:

```bash
webb monitor add docs https://docs.example.com/guide --site --limit 500 --schedule "daily at 4:00"
```

This program takes what came since it last ran. The first time that is every page, so it fills the index as well. Run it after the first check, and then whenever you like, `index.py`:

```python
import json, pathlib, urllib.request

KEPT = pathlib.Path("cursor")


def webb(path):
    with urllib.request.urlopen("http://127.0.0.1:9322/v1" + path, timeout=90) as answer:
        return json.load(answer)


cursor = KEPT.read_text() if KEPT.exists() else ""
while True:
    part = webb(f"/changes?monitor=docs&cursor={cursor}")
    for change in part["changes"]:
        if change["kind"] in ("initial", "new", "changed"):
            page = webb(f"/changes/{change['id']}").get("after")
            if page:  # what an old change held may be gone, and a newer one has it
                print("write", change["url"], len(page["markdown"]))
        elif change["kind"] == "removed":
            print("delete", change["url"])
    cursor = part["next_cursor"]
    KEPT.write_text(cursor)
    if not part["changes"]:
        break
```

```text
write https://docs.example.com/guide 1204
write https://docs.example.com/guide/install 3377
…
```

Put your index in place of the two `print`. Changes are kept for 30 days, or as long as `--keep-days` says, so run it more often than that. `webb monitor show --pages docs` lists the pages with why one could not be read.

## Receive changes

A webhook is sent each change as it is found, one after the other. The receiver and webb share a secret, by which the receiver knows that a change comes from webb. Make one, and keep it in a file:

```bash
echo "WEBHOOK_SECRET=whsec_$(openssl rand -base64 32)" > webhook.env
```

The receiver checks the [signature](../design/notifications.md#webhooks), works on the change, and answers with 2xx. After any other answer webb sends the same change again, later. Neither program needs a library.

**Python,** `receiver.py`:

```python
import base64, hmac, json, os, time
from http.server import BaseHTTPRequestHandler, HTTPServer

KEY = base64.b64decode(os.environ["WEBHOOK_SECRET"].removeprefix("whsec_"))


def is_from_webb(headers, body):
    sent = headers.get("webhook-timestamp", "")
    if not sent.isdigit() or abs(time.time() - int(sent)) > 300:
        return False
    signed = f"{headers.get('webhook-id')}.{sent}.".encode() + body
    expected = "v1," + base64.b64encode(hmac.digest(KEY, signed, "sha256")).decode()
    return any(hmac.compare_digest(expected, s) for s in headers.get("webhook-signature", "").split())


class Receiver(BaseHTTPRequestHandler):
    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("content-length", 0)))
        if not is_from_webb(self.headers, body):
            self.send_response(401)
        else:
            event = json.loads(body)
            data = event["data"]
            if event["type"] == "test":
                print(data["message"], flush=True)
            elif event["type"] == "crawl.ended":
                print(data["id"], data["state"], data["read"], flush=True)
            else:
                print(data["id"], data["monitor"], data["kind"], data["url"], flush=True)
            self.send_response(204)
        self.end_headers()


HTTPServer(("127.0.0.1", 8000), Receiver).serve_forever()
```

**Node,** `receiver.mjs`:

```js
import { createHmac, timingSafeEqual } from "node:crypto";
import { createServer } from "node:http";

const key = Buffer.from(process.env.WEBHOOK_SECRET.replace(/^whsec_/, ""), "base64");

function isFromWebb(headers, body) {
  const sent = Number(headers["webhook-timestamp"]);
  if (!(Math.abs(Date.now() / 1000 - sent) <= 300)) return false;
  const expected = createHmac("sha256", key).update(`${headers["webhook-id"]}.${sent}.`).update(body).digest();
  return (headers["webhook-signature"] ?? "").split(" ").some((signature) => {
    const given = Buffer.from(signature.replace(/^v1,/, ""), "base64");
    return given.length === expected.length && timingSafeEqual(given, expected);
  });
}

createServer(async (request, response) => {
  const parts = [];
  for await (const part of request) parts.push(part);
  const body = Buffer.concat(parts);
  if (!isFromWebb(request.headers, body)) return response.writeHead(401).end();
  const { type, data } = JSON.parse(body);
  if (type === "test") console.log(data.message);
  else if (type === "crawl.ended") console.log(data.id, data.state, data.read);
  else console.log(data.id, data.monitor, data.kind, data.url);
  response.writeHead(204).end();
}).listen(8000, "127.0.0.1");
```

Start one of them:

```bash
set -a; . ./webhook.env; set +a
python3 receiver.py    # or: node receiver.mjs
```

and webb in another terminal:

```bash
. ./webhook.env
export WEBB_NOTIFY_PROGRAM="http://127.0.0.1:8000/#$WEBHOOK_SECRET"
webb serve
```

See whether they find each other, and then watch something:

```bash
webb destination test program
webb monitor add lamp https://shop.example.com/lamp --fields price=.price \
  --schedule "every 1h" --notify program
```

The receiver prints a line for the test, and one for each change:

```text
This is a test. What the monitors of this server find is sent here.
5f0c93ae-3 lamp changed https://shop.example.com/lamp
```

- `data` of a change is what [`GET /v1/changes`](../design/api.md#changes) gives, with the values before and now in `difference`.
- A change can come twice, when your answer to the first was lost. Its `webhook-id` is then the same.
- The libraries of [Standard Webhooks](https://www.standardwebhooks.com) check the signature too, and there is one for most languages. In Python, `pip install standardwebhooks`, and in `do_POST`:

  ```python
  from standardwebhooks import Webhook

  event = Webhook(os.environ["WEBHOOK_SECRET"]).verify(body, dict(self.headers))
  ```

## Read a site, and learn when it is done

A crawl goes on by itself, and after a restart too. `notify` names who is told when it has ended, a program as [above](#receive-changes) or a person:

```bash
curl http://127.0.0.1:9322/v1/crawls -d '{"url": "https://docs.example.com/guide", "limit": 500, "notify": ["program"]}'
```

The receiver prints:

```text
01990a2e-7c1b-7d3a-9a53-0c4e8a7f1b20 completed 337
```

A script needs no receiver. With `?wait=1m` the server answers when the crawl has ended, or as it stands after a minute, and the pages come in parts:

```bash
SERVER=http://127.0.0.1:9322
id=$(curl -s $SERVER/v1/crawls -d '{"url": "https://docs.example.com/guide", "limit": 500}' | jq -r .id)
while [ "$(curl -s "$SERVER/v1/crawls/$id?wait=1m" | jq -r .state)" = running ]; do :; done
cursor=
while [ "$cursor" != null ]; do
  curl -s "$SERVER/v1/crawls/$id/pages?cursor=$cursor" > part.json
  jq -r '.pages[] | [.url, .title // .error.message] | @tsv' part.json
  cursor=$(jq -r .next_cursor part.json)
done
```

- `state` is `completed`, `failed` or `cancelled`: a crawl that failed is told of as well. [Why](../design/crawling.md#its-end) there is one message, and none for each page.
- The pages are kept for 24 hours after the end.

## Follow changes without a webhook

A program that cannot be reached from the server asks for the changes itself. It gets each one once and in order, however long it was away, by keeping the cursor of the last answer:

```python
import json, pathlib, time, urllib.error, urllib.request

SERVER = "http://127.0.0.1:9322"
KEPT = pathlib.Path("cursor")

cursor = KEPT.read_text() if KEPT.exists() else ""
while True:
    try:
        with urllib.request.urlopen(f"{SERVER}/v1/changes?wait=30s&cursor={cursor}", timeout=60) as answer:
            page = json.load(answer)
    except urllib.error.HTTPError as error:
        raise SystemExit(error.read().decode())
    except OSError as error:
        print("webb does not answer:", error)
        time.sleep(10)
        continue
    for change in page["changes"]:
        if change["kind"] == "initial" or change.get("held_back"):
            continue
        print(change["at"], change["monitor"], change["kind"], change["url"], flush=True)
    cursor = page["next_cursor"]
    KEPT.write_text(cursor)
```

```text
2026-12-26T09:45:28.609Z lamp changed https://shop.example.com/lamp
```

`wait=30s` has the server answer as soon as there is something new. In a shell it is one command, `webb changes --follow --json`.

## A client in Python

The server describes its API, and [`openapi-python-client`](https://github.com/openapi-generators/openapi-python-client) writes a package from that. With [uv](https://docs.astral.sh/uv/):

```bash
curl -s http://127.0.0.1:9322/v1/openapi.json -o webb.json
uvx openapi-python-client generate --path webb.json
```

`read.py`:

```python
from webb_client import Client
from webb_client.api.reading import scrape
from webb_client.models import ErrorAnswer, ScrapeRequest

webb = Client(base_url="http://127.0.0.1:9322", timeout=90)

request = ScrapeRequest.from_dict({
    "url": "https://shop.example.com/lamp",
    "fields": {"price": ".price"},
})
page = scrape.sync(client=webb, body=request)
if isinstance(page, ErrorAnswer):
    raise SystemExit(f"{page.error.code}: {page.error.message}")
print(page.title, page.fields["price"])
```

```bash
uv run --with ./webb-client python read.py
```

```text
Desk lamp Arc €64.00
```

- Without the `timeout` the client gives up after five seconds, and a page with scripts can take longer.
- The generator warns that it leaves out the answer of one route, `/v1/changes/{id}/original`, which is a file. The others are complete.

## A client in TypeScript

[`openapi-typescript`](https://openapi-ts.dev) writes the types, and `openapi-fetch` sends the requests:

```bash
npm install openapi-fetch
npm install --save-dev openapi-typescript
npx openapi-typescript http://127.0.0.1:9322/v1/openapi.json --default-non-nullable=false --output webb.ts
```

`read.mts`:

```ts
import createClient from "openapi-fetch";
import type { paths } from "./webb.js";

const webb = createClient<paths>({ baseUrl: "http://127.0.0.1:9322" });

const { data, error } = await webb.POST("/v1/scrape", {
  body: { url: "https://shop.example.com/lamp", fields: { price: ".price" } },
});
if (error) throw new Error(`${error.error.code}: ${error.error.message}`);
console.log(data.title, data.fields?.price);
```

```bash
npx tsx read.mts
```

```text
Desk lamp Arc €64.00
```

Without `--default-non-nullable=false`, every option that has a default would have to be given.

For other languages, [these generators were tried](../design/openapi.md#tools).
