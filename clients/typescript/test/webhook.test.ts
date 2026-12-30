import assert from "node:assert/strict";
import { createHmac } from "node:crypto";
import { test } from "node:test";

import { readWebhook } from "../src/index.ts";

const key = Buffer.alloc(32, 7);
const secret = "whsec_" + key.toString("base64");
const body = JSON.stringify({ type: "page.changed", timestamp: "2026-12-01T09:00:00Z", data: { id: "5f0c93ae-1024", title: "Café" } });

function signed(body: string, { at = Date.now() / 1000, by = key, id = "change-5f0c93ae-1024" } = {}) {
  const sent = String(Math.floor(at));
  const signature = "v1," + createHmac("sha256", by).update(`${id}.${sent}.${body}`).digest("base64");
  return { "webhook-id": id, "webhook-timestamp": sent, "webhook-signature": signature };
}

test("what webb sent is read, with its id", () => {
  const expected = { id: "change-5f0c93ae-1024", ...JSON.parse(body) };
  const headers = signed(body);
  assert.deepEqual(readWebhook(secret, headers, body), expected);
  assert.deepEqual(readWebhook(secret, headers, Buffer.from(body)), expected);
  assert.deepEqual(readWebhook(secret, new Headers(headers), new TextEncoder().encode(body)), expected);
  const capitals = { "Webhook-Id": headers["webhook-id"], "Webhook-Timestamp": headers["webhook-timestamp"], "Webhook-Signature": headers["webhook-signature"] };
  assert.deepEqual(readWebhook(secret, capitals, body), expected);
  const several = { ...headers, "webhook-signature": `v1a,AAAA v1,AAAA ${headers["webhook-signature"]}` };
  assert.deepEqual(readWebhook(secret, several, body), expected);
});

test("a type that is not known yet is read too", () => {
  const later = JSON.stringify({ type: "of.tomorrow", timestamp: "2026-12-01T09:00:00Z", data: 1 });
  assert.equal(readWebhook(secret, signed(later), later).type as string, "of.tomorrow");
});

test("what is not from webb is refused", () => {
  const headers = signed(body);
  const now = Date.now() / 1000;
  for (const [what, given, of, why] of [
    ["no signature", {}, body, /has no signature/],
    ["another body", headers, body.replace("Café", "Cafe"), /another secret, or for another body/],
    ["another secret", signed(body, { by: Buffer.alloc(32, 8) }), body, /another secret/],
    ["another id", { ...headers, "webhook-id": "change-1" }, body, /another secret/],
    ["another time", { ...headers, "webhook-timestamp": String(Math.floor(now) + 1) }, body, /another secret/],
    ["another kind of signature", { ...headers, "webhook-signature": headers["webhook-signature"].replace("v1,", "v2,") }, body, /another secret/],
    ["an old one", signed(body, { at: now - 302 }), body, /more than five minutes/],
    ["one of later", signed(body, { at: now + 302 }), body, /more than five minutes/],
  ] as const) {
    assert.throws(() => readWebhook(secret, given, of), (error: { code?: string; message: string }) => {
      assert.equal(error.code, "not_from_webb", what);
      assert.match(error.message, why, what);
      return true;
    }, what);
  }
});

test("a mistake of the receiver's own is told as one", () => {
  for (const wrong of ["", "whsec_", "whsec_c2hvcnQ=", undefined as unknown as string]) {
    assert.throws(() => readWebhook(wrong, signed(body), body), TypeError, `the secret ${wrong}`);
  }
  assert.throws(() => readWebhook(secret, signed(body), JSON.parse(body)), /^TypeError: the signature is that of the body as it came/);
});
