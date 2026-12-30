// The library and webb itself: a server is built and started, and reads a page of this machine.

import assert from "node:assert/strict";
import { execFileSync, spawn } from "node:child_process";
import * as http from "node:http";
import { mkdtempSync, rmSync } from "node:fs";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { after, before, test } from "node:test";

import { readWebhook, Webb, WebbError } from "../src/index.ts";
import type { Change, MonitorRequest, WebhookEvent } from "../src/index.ts";

const directory = mkdtempSync(join(tmpdir(), "webb-typescript-"));
const token = "a-token-of-a-test";
const secret = "whsec_" + Buffer.alloc(32, 7).toString("base64");

let price = "€64.00";
const events: (WebhookEvent | Error)[] = [];
const site = http.createServer(async (request, response) => {
  if (request.url === "/hook") {
    const parts: Buffer[] = [];
    for await (const part of request) parts.push(part);
    try {
      events.push(readWebhook(secret, request.headers, Buffer.concat(parts)));
    } catch (error) {
      events.push(error as Error);
    }
    response.writeHead(204).end();
  } else if (request.url === "/lamp") {
    response.writeHead(200, { "content-type": "text/html; charset=utf-8" });
    response.end(`<html lang=en><title>Desk lamp</title><main><h1>Desk lamp</h1><p>A lamp for every desk there is.</p><p class=price>${price}</p></main>`);
  } else {
    response.writeHead(request.url === "/gone" ? 410 : 404).end();
  }
});

let webb: Webb;
let address: string;
let server: ReturnType<typeof spawn>;

before(async () => {
  await new Promise<void>((ready) => site.listen(0, "127.0.0.1", ready));
  address = `http://127.0.0.1:${(site.address() as AddressInfo).port}`;
  const program = join(directory, "webb");
  execFileSync("go", ["build", "-o", program, "./cmd/webb"], { cwd: new URL("../../..", import.meta.url), stdio: "inherit" });
  const free = http.createServer();
  await new Promise<void>((ready) => free.listen(0, "127.0.0.1", ready));
  const listen = `127.0.0.1:${(free.address() as AddressInfo).port}`;
  await new Promise((closed) => free.close(closed));
  const { PATH, HOME } = process.env;
  server = spawn(program, ["serve", "--listen", listen, "--data", join(directory, "data"), "--allow-host", "127.0.0.1"], {
    env: { PATH, HOME, WEBB_TOKEN: token, WEBB_NOTIFY_PROGRAM: `${address}/hook#${secret}` },
    stdio: "ignore",
  });
  webb = new Webb({ url: `http://${listen}`, token });
  await webb.getHealth(); // asked again until the server has started
});

after(async () => {
  server?.kill();
  await new Promise((ended) => (server?.exitCode === null ? server.once("exit", ended) : ended(undefined)));
  site.close();
  rmSync(directory, { recursive: true, force: true });
});

async function errorOf(asking: Promise<unknown>): Promise<WebbError> {
  const error = await asking.then(() => undefined, (error: unknown) => error);
  assert.ok(error instanceof WebbError, `expected a WebbError, got ${error}`);
  return error;
}

test("a page is read, and one that is gone is an error with the page's status", async () => {
  const page = await webb.scrape({ url: `${address}/lamp`, browser: "never", formats: ["markdown", "links"], fields: { price: ".price" } });
  assert.equal(page.title, "Desk lamp");
  assert.match(page.markdown!, /A lamp for every desk/);
  assert.deepEqual([page.fields, page.links], [{ price: "€64.00" }, []]);
  const error = await errorOf(webb.scrape({ url: `${address}/gone`, browser: "never" }));
  assert.deepEqual([error.code, error.status, error.webbStatus], ["not_found", 410, 422]);
});

test("a request that webb refuses says why", async () => {
  // @ts-expect-error The types know the options too.
  let error = await errorOf(webb.scrape({ url: address, format: ["markdown"] }));
  assert.deepEqual([error.code, error.status, error.webbStatus], ["invalid_request", undefined, 400]);
  assert.match(error.message, /formats/);
  error = await errorOf(webb.getMonitor("none"));
  assert.deepEqual([error.code, error.webbStatus], ["unknown_monitor", 404]);
  error = await errorOf(webb.listChanges({ cursor: "00000000-7" }));
  assert.deepEqual([error.code, error.webbStatus], ["unknown_cursor", 404]);
  error = await errorOf(new Webb({ url: `http://127.0.0.1:${(site.address() as AddressInfo).port}`, token }).getHealth());
  assert.deepEqual([error.code, error.webbStatus], ["no_answer", 404]);
});

test("a crawl's pages come as they are read", async () => {
  const crawl = await webb.startCrawl({ urls: [`${address}/lamp`, `${address}/none`], page: { browser: "never" } });
  const seen: string[] = [];
  for await (const page of webb.getCrawlPages(crawl.id)) seen.push("error" in page ? page.error.code : page.title!);
  assert.deepEqual(seen.sort(), ["Desk lamp", "not_found"]);
  assert.equal((await webb.getCrawl(crawl.id, { wait: "1m" })).state, "completed");
  assert.equal((await errorOf(webb.cancelCrawl(crawl.id))).code, "ended");
});

test("changes are followed, and a webhook tells of the same", { timeout: 60_000 }, async () => {
  await webb.testDestination("program");
  const lamp: MonitorRequest = { urls: [`${address}/lamp`], page: { browser: "never" }, schedule: "every 1h", notify: ["program"] };
  assert.equal((await webb.tryMonitor("lamp", lamp, { read: true })).reading?.title, "Desk lamp");
  assert.equal((await webb.putMonitor("lamp", lamp)).outcome, "created");
  let kept = "";
  for await (const change of webb.listChanges({ monitor: "lamp", wait: "30s" })) {
    kept = change.id;
    if (change.kind === "initial") {
      price = "€59.00";
      while ((await webb.getMonitor("lamp")).state !== "active") await new Promise((done) => setTimeout(done, 50));
      await webb.checkMonitor("lamp");
    } else {
      assert.equal(change.kind, "changed");
      break;
    }
  }
  const change = await webb.getChange(kept);
  assert.match(change.before!.markdown!, /64\.00/);
  assert.match(change.after!.markdown!, /59\.00/);
  const original = await webb.getOriginal(kept);
  assert.equal(original.type, "text/html; charset=utf-8");
  assert.match(await original.text(), /<p class=price>€59\.00/);
  assert.deepEqual((await webb.listChanges({ cursor: kept })).changes, []);
  assert.match(await webb.getFeed({ monitor: "lamp" }), /<feed/);

  while (events.length < 2) await new Promise((done) => setTimeout(done, 50));
  const [tested, told] = events as WebhookEvent[];
  assert.equal(tested?.type, "test", String(tested));
  assert.equal(told?.type, "page.changed", String(told));
  assert.equal(told.id, `change-${kept}`);
  assert.equal((told.data as Change).url, `${address}/lamp`);

  await webb.deleteMonitor("lamp");
  assert.deepEqual((await webb.listMonitors()).monitors, []);
});
