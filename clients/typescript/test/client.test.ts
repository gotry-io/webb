import assert from "node:assert/strict";
import { getEventListeners } from "node:events";
import { readFileSync } from "node:fs";
import { inspect } from "node:util";
import { test } from "node:test";

import { isWebb, longest, PAGE_TIMEOUT, pauseBefore, READING, send } from "../src/client.ts";
import { Webb, WebbError } from "../src/index.ts";
import { broken, failure, hurry, json, serve, serveAs } from "./fake.ts";

const token = "a-token-of-a-test";
const page = { url: "https://example.com", final_url: "https://example.com/", status: 200, read_at: "2026-12-01T08:00:00Z" };

async function errorOf(asking: Promise<unknown>): Promise<WebbError> {
  const error = await asking.then(() => undefined, (error: unknown) => error);
  assert.ok(error instanceof WebbError, `expected a WebbError, got ${inspect(error)}`);
  return error;
}

test("a request holds what was given, and nothing else", async (t) => {
  const { url, asked } = await serve(t, json(200, page));
  const request = { url: "example.com", include: [".plans"], an_option_of_tomorrow: { a: 1 }, timeout: undefined };
  assert.deepEqual(await new Webb({ url, token }).scrape(request), page);
  assert.equal(asked[0]!.route, "POST /v1/scrape");
  assert.equal(asked[0]!.headers.authorization, `Bearer ${token}`);
  assert.deepEqual(JSON.parse(asked[0]!.body), { url: "example.com", include: [".plans"], an_option_of_tomorrow: { a: 1 } });
});

test("names and parameters are written so that they stay what they are", async (t) => {
  const { url, asked } = await serve(t, json(200, { changes: [], next_cursor: "1" }));
  const webb = new Webb({ url: url + "/behind/a/proxy/" });
  await webb.getMonitor("a/b?c d");
  await webb.listChanges({ url: "https://example.com/?a=1&b=2", last: 20, cursor: undefined });
  assert.deepEqual(asked.map((a) => a.route), [
    "GET /behind/a/proxy/v1/monitors/a%2Fb%3Fc%20d",
    "GET /behind/a/proxy/v1/changes?url=https%3A%2F%2Fexample.com%2F%3Fa%3D1%26b%3D2&last=20",
  ]);
  for (const name of ["", ".", "..", undefined as unknown as string]) {
    assert.throws(() => webb.deleteMonitor(name), TypeError, `the name ${name}`);
  }
  assert.equal(asked.length, 2);
});

test("the environment says which server is asked, unless the program does", async (t) => {
  const [one, two] = [await serve(t, json(200, page)), await serve(t, json(200, page))];
  const before = { ...process.env };
  t.after(() => (process.env = before));
  process.env["WEBB_URL"] = one.url;
  process.env["WEBB_TOKEN"] = "that-of-the-environment";
  await new Webb().scrape({ url: "example.com" });
  await new Webb({ url: two.url, token }).scrape({ url: "example.com" });
  assert.equal(one.asked[0]?.headers.authorization, "Bearer that-of-the-environment");
  assert.equal(two.asked[0]?.headers.authorization, `Bearer ${token}`);
});

test("an address that is none, or where others read the token, is refused", () => {
  for (const url of ["webb", "webb:9322", "ftp://webb", "http://a:b@webb", "http://webb?a=b"]) {
    assert.throws(() => new Webb({ url }), TypeError, url);
  }
  for (const url of ["http://webb.example.com", "http://192.0.2.7:9322", "http://[2001:db8::1]"]) {
    assert.throws(() => new Webb({ url, token }), /others can read the token/, url);
    new Webb({ url });
  }
  for (const url of ["https://webb.example.com", "http://127.0.0.1:9322", "http://[::1]:9322", "http://100.64.1.2", "http://webb:9322", "http://webb.internal"]) {
    new Webb({ url, token });
  }
});

test("a failure is what the API says, and codes that are not known yet come through", async (t) => {
  const ways = [{ proxy: "direct", code: "refused", message: "refused", status: 403 }];
  const { url, asked } = await serve(
    t,
    json(422, { error: { code: "not_found", message: "the page does not exist: status 410", status: 410, ways } }),
    json(422, { error: { code: "of_tomorrow", message: "new", retry_at: "2026-12-01T08:00:00Z" } }),
    failure(404, "unknown_cursor"),
  );
  const webb = new Webb({ url });
  let error = await errorOf(webb.scrape({ url: "example.com" }));
  assert.deepEqual({ ...error, message: error.message }, {
    code: "not_found", message: "the page does not exist: status 410", status: 410, ways, webbStatus: 422,
  });
  assert.match(String(error), /^WebbError: the page does not exist/);
  error = await errorOf(webb.scrape({ url: "example.com" }));
  assert.deepEqual({ ...error }, { code: "of_tomorrow", retry_at: "2026-12-01T08:00:00Z", webbStatus: 422 });
  error = await errorOf(webb.listChanges({ cursor: "of-another-server" }));
  assert.deepEqual({ ...error }, { code: "unknown_cursor", webbStatus: 404 });
  assert.equal(asked.length, 3, "none is asked for again");
});

test("webb is asked again where that helps, and does nothing twice", async (t) => {
  hurry(t);
  const reads = (webb: Webb) => webb.scrape({ url: "example.com" });
  const changes = (webb: Webb) => webb.startCrawl({ url: "example.com" });
  for (const [what, reply, reading, changing] of [
    ["busy", failure(429, "busy", { "retry-after": "10" }), 2, 2],
    ["a proxy's limit", (r) => r.writeHead(429).end("slow down"), 2, 2],
    ["a failure of webb's own", failure(500, "internal"), 2, 1],
    ["a proxy whose server is away", (r) => r.writeHead(502).end("<html>"), 2, 1],
    ["a connection that breaks", broken, 2, 1],
    ["a page's failure", failure(422, "timeout"), 1, 1],
    ["a request that is refused", failure(400, "invalid_request"), 1, 1],
    ["something else that answers", (r) => r.writeHead(200).end("<html>Please log in"), 1, 1],
  ] as [string, Parameters<typeof serve>[1], number, number][]) {
    for (const [kind, ask, times] of [["reads", reads, reading], ["changes", changes, changing]] as const) {
      const { url, asked } = await serve(t, reply, json(200, page));
      await ask(new Webb({ url })).catch((error: unknown) => assert.ok(error instanceof WebbError, inspect(error)));
      assert.equal(asked.length, times, `${what}: a request that ${kind}`);
    }
  }
});

test("what never reached webb is sent again, whatever it does", async (t) => {
  const passed = hurry(t);
  const { url } = await serve(t);
  const free = url.replace(/\d+$/, "1"); // a port where nobody listens
  const error = await errorOf(new Webb({ url: free, token }).startCrawl({ url: "example.com" }));
  assert.equal(error.code, "no_answer");
  assert.equal(error.webbStatus, undefined);
  assert.equal(error.message, `no webb server answers at ${free}/: connect ECONNREFUSED 127.0.0.1:1`);
  assert.equal((error.cause as NodeJS.ErrnoException).code, "ECONNREFUSED");
  assert.ok(passed.seconds >= 15 && passed.seconds < 25, `it waited ${passed.seconds} seconds, expected 1, 2, 4 and 8 and a little more`);
  assert.doesNotMatch(inspect(error, { depth: 9 }), new RegExp(token));
});

test("how often to ask again is said for the client or for a request", async (t) => {
  const passed = hurry(t);
  const { url, asked } = await serve(t, failure(429, "busy", { "retry-after": "10" }));
  const webb = new Webb({ url, retries: 1 });
  const error = await errorOf(webb.getCrawl("1"));
  assert.deepEqual({ ...error }, { code: "busy", webbStatus: 429, retryAfter: 10 });
  assert.equal(asked.length, 2);
  assert.ok(passed.seconds >= 10, `it waited ${passed.seconds} seconds, expected 10`);
  await errorOf(webb.getCrawl("1", { retries: 0 }));
  assert.equal(asked.length, 3);
  await errorOf(webb.getCrawl("1", { retries: NaN }));
  assert.equal(asked.length, 4);
});

test("the pauses grow, are as long as webb asks for, and end at a minute", () => {
  for (const [asked, retryAfter, least] of [[0, undefined, 1], [3, undefined, 8], [100, undefined, 60], [0, 10, 10], [5, 10, 32], [0, 60, 60]] as const) {
    for (let i = 0; i < 100; i++) {
      const wait = pauseBefore(asked, retryAfter)! / 1000;
      assert.ok(wait >= least && wait <= least * 1.25, `after ${asked} attempts and Retry-After ${retryAfter}: ${wait}, expected ${least} and up to a quarter more`);
    }
  }
  assert.equal(pauseBefore(0, 61), undefined, "for longer, the program is told");
});

test("a program is told when webb wants to be left alone for long", async (t) => {
  const { url, asked } = await serve(
    t,
    failure(429, "busy", { "retry-after": "3600" }),
    failure(429, "busy", { "retry-after": new Date(Date.now() + 3600_000).toUTCString() }),
  );
  const webb = new Webb({ url });
  assert.equal((await errorOf(webb.getCrawl("1"))).retryAfter, 3600);
  const byTime = (await errorOf(webb.getCrawl("1"))).retryAfter!;
  assert.ok(byTime > 3500 && byTime <= 3600, `${byTime}`);
  assert.equal(asked.length, 2);
});

test("a request has the time it may take, and half a minute", () => {
  const minutes = (name: string, body?: object, query = {}) => longest({ name, body: body!, query }) / 60_000;
  assert.equal(minutes("getMonitor"), 0.5);
  assert.equal(minutes("listChanges", undefined, { wait: "30s" }), 1);
  assert.equal(minutes("scrape", {}), 1.5);
  assert.equal(minutes("scrape", { timeout: "1m30s" }), 2);
  assert.equal(minutes("scrape", { timeout: "5m", ask: "What does it cost?" }), 10.5);
  assert.equal(minutes("scrape", { summary: true }), 6.5);
  assert.equal(minutes("map", { timeout: "0.5m" }), 1);
  assert.equal(minutes("tryMonitor", { page: { timeout: "5m" } }), 0.5);
  assert.equal(minutes("tryMonitor", { page: { timeout: "5m" } }, { read: true }), 5.5);
  assert.equal(minutes("tryMonitor", {}, { read: true }), 1.5);
  assert.equal(minutes("testDestination"), 2.5);
});

test("an answer that stops coming ends, and one that comes slowly does not", async (t) => {
  const slowly = await serve(t, async (response) => {
    for (const part of ['{"a"', ":", "1", "}"]) {
      response.write(part);
      await new Promise((done) => setTimeout(done, 120));
    }
    response.end();
  });
  const options = { method: "GET", timeout: 1000 };
  assert.equal((await send(new URL(slowly.url), options, undefined, 300, () => {})).body.toString(), '{"a":1}');
  const never = await serve(t, json(200, {}), (response) => void response.write('{"a"'), () => {});
  await send(new URL(never.url), options, undefined, 100, () => {});
  for (const what of ["an answer that has begun", "one that has not"]) {
    await assert.rejects(send(new URL(never.url), options, undefined, 100, () => {}), /^Error: nothing came within 0.1 seconds$/, what);
  }
});

test("an answer that is too large is given up", async (t) => {
  const { url } = await serve(t, (response) => response.end(Buffer.alloc((64 << 20) + 1)));
  await assert.rejects(send(new URL(url), { method: "GET", timeout: 1000 }, undefined, 1000, () => {}), /^Error: the answer is larger than 64 MB$/);
});

test("a signal ends a request, a pause and a loop, with its reason", async (t) => {
  const hangs = await serve(t, () => {});
  const reason = new Error("the program ends");
  const never = AbortSignal.abort(reason);
  await assert.rejects(new Webb({ url: hangs.url }).getCrawl("1", { signal: never }), reason);
  assert.equal(hangs.asked.length, 0);

  let controller = new AbortController();
  const asking = new Webb({ url: hangs.url }).getCrawl("1", { signal: controller.signal });
  setTimeout(() => controller.abort(reason), 50);
  await assert.rejects(asking, reason);
  await assert.rejects(new Webb({ url: hangs.url }).getCrawl("1", { signal: AbortSignal.timeout(50) }), { name: "TimeoutError" });

  const busy = await serve(t, failure(429, "busy", { "retry-after": "60" }));
  controller = new AbortController();
  setTimeout(() => controller.abort(reason), 50);
  await assert.rejects(new Webb({ url: busy.url }).getCrawl("1", { signal: controller.signal }), reason);

  let id = 0;
  const changes = await serve(t, (response, asked) => json(200, { changes: [{ id: `${++id}` }], next_cursor: `${id}` })(response, asked));
  controller = new AbortController();
  const seen: string[] = [];
  const following = async () => {
    for await (const change of new Webb({ url: changes.url }).listChanges({ wait: "1m", signal: controller.signal })) {
      if (seen.push(change.id) === 40) controller.abort(reason);
    }
  };
  await assert.rejects(following(), reason);
  assert.equal(seen.length, 40);
  assert.equal(getEventListeners(controller.signal, "abort").length, 0, "nothing holds on to the signal");
});

test("a list is awaited for a part, or gone through", async (t) => {
  const part = { monitors: [{ name: "a" }, { name: "b" }], next_cursor: "b" };
  const { url, asked } = await serve(t, json(200, part), json(200, part), json(200, { monitors: [{ name: "c" }] }));
  const webb = new Webb({ url });
  assert.deepEqual(await webb.listMonitors(), part);
  const names: string[] = [];
  for await (const monitor of webb.listMonitors()) names.push(monitor.name);
  assert.deepEqual(names, ["a", "b", "c"]);
  assert.deepEqual(asked.map((a) => a.route), ["GET /v1/monitors", "GET /v1/monitors", "GET /v1/monitors?cursor=b"]);
});

test("the next part of a list is asked for when this one was taken", async (t) => {
  const { url, asked } = await serve(t, json(200, { monitors: [{ name: "a" }, { name: "b" }], next_cursor: "b" }));
  for await (const monitor of new Webb({ url }).listMonitors()) {
    if (monitor.name === "b") break;
  }
  assert.equal(asked.length, 1);
});

test("the pages of a crawl come until it has ended", async (t) => {
  const { url, asked } = await serve(
    t,
    json(200, { pages: [], next_cursor: "0" }),
    json(200, { pages: [{ url: "a" }], next_cursor: "1" }),
    json(200, { pages: [], next_cursor: "1" }),
    json(200, { pages: [{ url: "b", error: { code: "timeout", message: "it took too long" } }] }),
  );
  const seen: string[] = [];
  for await (const page of new Webb({ url }).getCrawlPages("c1")) seen.push("error" in page ? page.error.code : page.url);
  assert.deepEqual(seen, ["a", "timeout"]);
  assert.deepEqual(asked.map((a) => a.route), [
    "GET /v1/crawls/c1/pages",
    "GET /v1/crawls/c1/pages?cursor=0&wait=1m",
    "GET /v1/crawls/c1/pages?cursor=1&wait=1m",
    "GET /v1/crawls/c1/pages?cursor=1&wait=1m",
  ]);
});

test("the changes end with the newest, and go on with wait", async (t) => {
  const parts = [
    json(200, { changes: [{ id: "7" }, { id: "8" }], next_cursor: "8" }),
    json(200, { changes: [], next_cursor: "9" }),
    json(200, { changes: [{ id: "10" }], next_cursor: "10" }),
  ];
  let { url, asked } = await serve(t, ...parts);
  const seen: string[] = [];
  for await (const change of new Webb({ url }).listChanges({ monitor: "m", last: 2 })) seen.push(change.id);
  assert.deepEqual(seen, ["7", "8"]);
  assert.deepEqual(asked.map((a) => a.route), ["GET /v1/changes?monitor=m&last=2", "GET /v1/changes?monitor=m&cursor=8"]);

  ({ url, asked } = await serve(t, ...parts));
  for await (const change of new Webb({ url }).listChanges({ cursor: "6", wait: "30s" })) {
    seen.push(change.id);
    if (change.id === "10") break;
  }
  assert.deepEqual(seen, ["7", "8", "7", "8", "10"]);
  assert.deepEqual(asked.map((a) => a.route), [
    "GET /v1/changes?wait=30s&cursor=6", "GET /v1/changes?wait=30s&cursor=8", "GET /v1/changes?wait=30s&cursor=9",
  ]);
});

test("a loop goes on where webb was away for a moment", async (t) => {
  hurry(t);
  const { url } = await serve(t, json(200, { changes: [{ id: "1" }], next_cursor: "1" }), broken, broken, json(200, { changes: [{ id: "2" }], next_cursor: "2" }));
  const seen: string[] = [];
  for await (const change of new Webb({ url }).listChanges({ wait: "1m" })) {
    if (seen.push(change.id) === 2) break;
  }
  assert.deepEqual(seen, ["1", "2"]);
});

test("a file is what it was, with its type", async (t) => {
  const bytes = Buffer.from([0x3c, 0xe9, 0x00, 0xff]);
  const { url, asked } = await serve(t, (response) => response.writeHead(200, { "content-type": "text/html; charset=latin1" }).end(bytes));
  const webb = new Webb({ url });
  const file = await webb.getOriginal("5f0c93ae-1024");
  assert.equal(file.type, "text/html; charset=latin1");
  assert.deepEqual(Buffer.from(await file.arrayBuffer()), bytes);
  await webb.getScreenshot("5f0c93ae-1024", "difference");
  assert.deepEqual(asked.map((a) => a.route), [
    "GET /v1/changes/5f0c93ae-1024/original", "GET /v1/changes/5f0c93ae-1024/screenshots/difference",
  ]);
});

test("a lost answer is told from a webb that is gone", async (t) => {
  hurry(t);
  const well = json(200, { status: "ok" });
  const gaveUp = (status: number): typeof broken => (response) => response.writeHead(status).end("<html>");
  for (const [what, health, reply, code, message, webbStatus] of [
    ["one answer breaks", well, broken, "answer_lost", "webb is at URL, but its answer did not come: socket hang up", undefined],
    ["a tunnel to a server that is gone", broken, broken, "no_answer", "no webb server answers at URL: socket hang up", undefined],
    ["a proxy that waited too short", well, gaveUp(504), "answer_lost", "webb is at URL, but its answer did not come: something else answered, with status 504", 504],
    ["a proxy whose server is gone", gaveUp(502), gaveUp(502), "no_answer", "no webb server answers at URL: something else answered, with status 502", 502],
    ["another server, that is well", json(200, { status: "up" }), gaveUp(404), "no_answer", "no webb server answers at URL: something else answered, with status 404", 404],
  ] as const) {
    const { url, asked, health: visits } = await serveAs(t, health, reply);
    const error = await errorOf(new Webb({ url, token, retries: 2 }).scrape({ url: "example.com" }));
    assert.deepEqual([error.code, error.message, error.webbStatus], [code, message.replace("URL", `${url}/`), webbStatus], what);
    assert.equal((error.cause as NodeJS.ErrnoException | undefined)?.code, webbStatus ? undefined : "ECONNRESET", what);
    assert.equal(asked.length, webbStatus === 404 ? 1 : 3, `${what}: how often it was asked`);
    assert.equal(visits.length, 1, `${what}: webb's health is asked for once, at the end`);
  }
  const { url, health } = await serve(t, failure(422, "timeout"), failure(500, "internal"));
  await errorOf(new Webb({ url }).scrape({ url: "example.com" }));
  await errorOf(new Webb({ url }).scrape({ url: "example.com" }));
  assert.equal(health.length, 0, "an answer of webb's says that it is there");
});

test("a server that says nothing of its health is not waited for", async (t) => {
  const silent = await serveAs(t, () => {}, broken);
  const drips = await serveAs(t, (response) => void setInterval(() => response.write(" "), 10).unref(), broken);
  for (const { url } of [silent, drips]) assert.equal(await isWebb(new URL(`${url}/health`), {}, undefined, 100), false);

  const reason = new Error("the program ends");
  const controller = new AbortController();
  const asking = new Webb({ url: silent.url }).startCrawl({ url: "example.com" }, { signal: controller.signal });
  setTimeout(() => controller.abort(reason), 100);
  await assert.rejects(asking, reason);
  assert.equal(silent.health.length, 2);
  assert.equal(getEventListeners(controller.signal, "abort").length, 0, "nothing holds on to the signal");
});

test("what answers in webb's place is no answer", async (t) => {
  const other = await serve(t, json(200, page));
  const { url } = await serveAs(
    t,
    (response) => response.writeHead(200, { "content-type": "text/html" }).end("<html>Please log in"),
    (response) => response.writeHead(200, { "content-type": "text/html" }).end("<html>Please log in"),
    (response) => response.writeHead(302, { location: other.url }).end(),
    (response) => response.writeHead(200).end("<html>Please log in"),
    (response) => response.writeHead(204).end(),
  );
  const webb = new Webb({ url, token });
  let error = await errorOf(webb.scrape({ url: "example.com" }));
  assert.deepEqual([error.code, error.webbStatus], ["no_answer", 200]);
  error = await errorOf(webb.scrape({ url: "example.com" }));
  assert.deepEqual([error.code, error.webbStatus], ["no_answer", 302]);
  assert.equal(other.asked.length, 0, "the token goes to no other server");
  error = await errorOf(webb.deleteMonitor("m"));
  assert.deepEqual([error.code, error.webbStatus], ["no_answer", 200]);
  assert.equal(await webb.deleteMonitor("m"), undefined);
});

test("a client that is shown does not show its token", () => {
  assert.doesNotMatch(inspect(new Webb({ token }), { depth: 9, showHidden: true }), new RegExp(token));
});

test("what is written by hand agrees with the API's description", () => {
  const { paths, components } = JSON.parse(readFileSync(new URL("../../../internal/api/openapi.json", import.meta.url), "utf8"));
  const operations = Object.values<Record<string, { operationId: string }>>(paths).flatMap((path) => Object.values(path).map((o) => o.operationId));
  for (const name of [...READING, "testDestination"]) assert.ok(operations.includes(name), `there is no operation ${name}`);
  const { PageOptions, MapRequest, FailureCode } = components.schemas;
  const ofMap = MapRequest.allOf.find((part: { properties?: { timeout?: object } }) => part.properties?.timeout);
  assert.equal(PageOptions.properties.timeout.default, PAGE_TIMEOUT);
  assert.equal(ofMap.properties.timeout.default, PAGE_TIMEOUT);
  for (const own of ["no_answer", "answer_lost", "not_from_webb"]) assert.ok(!FailureCode.enum.includes(own), `the API has the code ${own} too`);
});
