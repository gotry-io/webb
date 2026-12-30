import { createHmac, timingSafeEqual } from "node:crypto";

import type { Change, Crawl } from "./api.ts";
import { WebbError } from "./error.ts";

/** What webb sends to a [webhook](https://github.com/gotry-io/webb/blob/main/docs/design/notifications.md#webhooks). A later server may send other types: answer them with 2xx. */
export type WebhookEvent = {
  /** The same at each attempt: one that comes twice has it twice */
  id: string;
  /** When the change was found or the crawl ended */
  timestamp: string;
} & (
  | { type: `page.${Change["kind"]}`; data: Change }
  | { type: "crawl.ended"; data: Crawl }
  /** What `testDestination` has sent */
  | { type: "test"; data: { message: string } }
);

const ALLOWED = 5 * 60; // seconds between the clock of the server and this one

/**
 * Reads what was sent to a webhook, once its signature shows that webb sent it. Otherwise it throws a `WebbError` with
 * the code `not_from_webb`.
 *
 * @param secret The destination's secret, `whsec_…`, as it stands after the `#` of its address
 * @param headers Those of the request: of `node:http`, or `Headers`
 * @param body The request's body as it came, before anything has parsed it
 */
export function readWebhook(
  secret: string,
  headers: Headers | Record<string, string | string[] | undefined>,
  body: string | Uint8Array,
): WebhookEvent {
  const key = Buffer.from(secret.replace(/^whsec_/, ""), "base64");
  if (key.length < 24 || key.length > 64) throw new TypeError("the secret of a webhook is whsec_ and 24 to 64 bytes in base64");
  if (typeof body !== "string" && !(body instanceof Uint8Array)) {
    throw new TypeError("the signature is that of the body as it came, a text or bytes, and not of what was parsed from it");
  }
  const get = (name: string) => {
    if (headers instanceof Headers) return headers.get(name) ?? "";
    const [, value = ""] = Object.entries(headers).find(([key]) => key.toLowerCase() === name) ?? [];
    return String(value);
  };
  const id = get("webhook-id");
  const sent = get("webhook-timestamp");
  const signatures = get("webhook-signature");
  if (!id || !sent || !signatures) throw forged("it has no signature");
  const expected = createHmac("sha256", key).update(`${id}.${sent}.`).update(body).digest();
  const signed = signatures.split(" ").some((signature) => {
    const given = signature.startsWith("v1,") ? Buffer.from(signature.slice(3), "base64") : Buffer.alloc(0);
    return given.length === expected.length && timingSafeEqual(given, expected);
  });
  if (!signed) throw forged("its signature was made with another secret, or for another body");
  // Checked last, so that this is said only of what webb did send.
  if (!(Math.abs(Date.now() / 1000 - Number(sent)) <= ALLOWED)) {
    throw forged("it was signed more than five minutes ago or from now: somebody sends it again, or a clock is wrong");
  }
  return { id, ...(JSON.parse(Buffer.from(body as Uint8Array).toString()) as Omit<WebhookEvent, "id">) } as WebhookEvent;
}

function forged(why: string): WebbError {
  return new WebbError({ code: "not_from_webb", message: `this is not from webb: ${why}` });
}
