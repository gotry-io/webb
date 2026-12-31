import * as http from "node:http";
import * as https from "node:https";
import { BlockList, isIP } from "node:net";
import timers from "node:timers/promises";

import type { Failure, Health } from "./api.ts";
import { WebbError } from "./error.ts";

/** Which server is asked, and how. */
export interface WebbOptions {
  /** The server's address: that in `WEBB_URL`, or `http://127.0.0.1:9322`, unless it is given */
  url?: string | undefined;
  /** The server's token: that in `WEBB_TOKEN` unless it is given */
  token?: string | undefined;
  /**
   * How many times to ask again when webb is busy or does not answer
   *
   * @default 4
   */
  retries?: number | undefined;
}

/** What each method takes beside its parameters. */
export interface RequestOptions {
  /** Ends the request, the pauses between attempts, and the loop over a list */
  signal?: AbortSignal | undefined;
  /** How many times to ask again when webb is busy or does not answer: as often as the client does unless it is given */
  retries?: number | undefined;
}

/** A list that comes in parts: awaited, it is one of them, and in `for await` it is each item of all. */
export interface Parts<Part, Item> extends Promise<Part>, AsyncIterable<Item> {}

/** What a method asks for. */
interface Operation {
  name: string;
  method: string;
  path: string;
  query?: Query;
  body?: object;
  as: "json" | "text" | "file" | "nothing";
}

type Query = Record<string, string | number | boolean | undefined>;

/** What came of asking once. */
interface Outcome {
  value?: unknown;
  /** What went wrong. Where webb's own answer did not come, this is what holds when webb is gone */
  error?: WebbError;
  /** What holds instead when webb is there */
  lost?: WebbError | undefined;
  /** Whether it may be asked for again */
  again?: boolean;
}

interface Answer {
  status: number;
  headers: http.IncomingHttpHeaders;
  body: Buffer<ArrayBuffer>;
}

const SECOND = 1000;
const MINUTE = 60 * SECOND;

// For a connection, and for an answer beside the time its request may take.
const PATIENCE = 30 * SECOND;
// What a page may take, as the API's description says, and a language model after it.
export const PAGE_TIMEOUT = "1m";
const MODEL = 5 * MINUTE;
// For webb to say that it is there.
const GREETING = 10 * SECOND;
// For a destination to take a test message.
const ATTEMPT = 2 * MINUTE;
// An answer holds up to 10 MB and one item more.
const LARGEST = 64 << 20;

// The operations besides those with GET that change nothing on the server.
export const READING = new Set(["scrape", "map", "tryMonitor"]);

// What may pass: a server that starts again, a network that was away.
const PASSING = new Set([
  "ECONNREFUSED", "ECONNRESET", "EPIPE", "ETIMEDOUT", "EHOSTUNREACH", "ENETUNREACH", "ENOTFOUND", "EAI_AGAIN",
]);

/** Sends requests, and asks again. */
export abstract class Client {
  readonly #url: URL;
  readonly #token: string | undefined;
  readonly #retries: number;

  constructor(options: WebbOptions = {}) {
    this.#url = serverAt(options.url || process.env["WEBB_URL"] || "http://127.0.0.1:9322");
    this.#token = options.token || process.env["WEBB_TOKEN"];
    this.#retries = options.retries ?? 4;
    if (this.#token && overheard(this.#url)) {
      throw new TypeError(
        `${this.#url.hostname} is asked over http, where others can read the token; give its https address, or that of a tunnel to it`,
      );
    }
  }

  protected async ask<A>(operation: Operation, options: RequestOptions = {}): Promise<A> {
    const { signal, retries = this.#retries } = options;
    for (let asked = 0; ; asked++) {
      signal?.throwIfAborted();
      const { value, error, lost, again } = await this.#once(operation, signal);
      if (!error) return value as A;
      const wait = pauseBefore(asked, error.retryAfter);
      if (!again || !(asked < retries) || wait === undefined) {
        throw lost && (await isWebb(this.#at("/health"), this.#headers(), signal)) ? lost : error;
      }
      await timers.setTimeout(wait, undefined, { signal }).catch(() => signal?.throwIfAborted());
    }
  }

  protected list<Part extends object, Item>(
    operation: Operation,
    options: RequestOptions,
    { items, endless, waits }: { items: keyof Part & string; endless: boolean; waits: boolean },
  ): Parts<Part, Item> {
    const first = this.ask<Part>(operation, options);
    const ask = (query: Query) => this.ask<Part>({ ...operation, query: { ...operation.query, ...query } }, options);
    const wait = operation.query?.["wait"] ?? (waits && !endless ? "1m" : undefined);
    return Object.assign(first, {
      async *[Symbol.asyncIterator]() {
        for (let part = await first; ; ) {
          const taken = part[items] as Item[];
          yield* taken;
          const { next_cursor: cursor } = part as { next_cursor?: string };
          if (cursor === undefined || (endless && wait === undefined && taken.length === 0)) return;
          // `last` says where to begin, and does not go with a cursor.
          part = await ask({ cursor, last: undefined, wait });
        }
      },
    });
  }

  #at(path: string): URL {
    const url = new URL(this.#url);
    url.pathname = url.pathname.replace(/\/$/, "") + path;
    return url;
  }

  #headers(): http.OutgoingHttpHeaders {
    return { accept: "*/*", ...(this.#token ? { authorization: `Bearer ${this.#token}` } : {}) };
  }

  async #once(operation: Operation, signal: AbortSignal | undefined): Promise<Outcome> {
    const reads = operation.method === "GET" || READING.has(operation.name);
    const url = this.#at(operation.path);
    for (const [name, value] of Object.entries(operation.query ?? {})) {
      if (value !== undefined && value !== null) url.searchParams.set(name, String(value));
    }
    const headers = this.#headers();
    const body = operation.body && JSON.stringify(operation.body);
    if (body !== undefined) headers["content-type"] = "application/json";

    let answer: Answer;
    let connected = false;
    try {
      const request = { method: operation.method, headers, signal, timeout: PATIENCE };
      answer = await send(url, request, body, longest(operation), () => (connected = true));
    } catch (cause) {
      signal?.throwIfAborted();
      const { code, message } = cause as NodeJS.ErrnoException;
      const { error, lost } = this.#noAnswer(message || code || String(cause), { cause });
      return {
        error,
        lost: connected ? lost : undefined,
        again: PASSING.has(code ?? "") && (reads || !connected),
      };
    }
    const { status } = answer;
    if (status >= 200 && status < 300) {
      try {
        return { value: read(answer, operation.as) };
      } catch (cause) {
        return this.#noAnswer(`something else answered, with status ${status}`, { cause, webbStatus: status });
      }
    }
    const retryAfter = seconds(answer.headers["retry-after"]);
    const more = { webbStatus: status, ...(retryAfter !== undefined && { retryAfter }) };
    const failure = failureIn(answer.body);
    return {
      ...(failure ? { error: new WebbError(failure, more) } : this.#noAnswer(`something else answered, with status ${status}`, more)),
      again: status === 429 || (reads && [500, 502, 503, 504].includes(status)),
    };
  }

  #noAnswer(why: string, more: ConstructorParameters<typeof WebbError>[1]): { error: WebbError; lost: WebbError } {
    const at = this.#url.href;
    return {
      error: new WebbError({ code: "no_answer", message: `no webb server answers at ${at}: ${why}` }, more),
      lost: new WebbError({ code: "answer_lost", message: `webb is at ${at}, but its answer did not come: ${why}` }, more),
    };
  }
}

/** A name as a part of a route. */
export function segment(name: string): string {
  // These would lead to another route, such as from a monitor to the list of them.
  if (typeof name !== "string" || /^\.{0,2}$/.test(name)) throw new TypeError(`there is nothing with the name ${JSON.stringify(name)}`);
  return encodeURIComponent(name);
}

function serverAt(address: string): URL {
  const url = URL.canParse(address) ? new URL(address) : undefined;
  if (!url || !/^https?:$/.test(url.protocol) || url.username || url.password || url.search || url.hash) {
    throw new TypeError("the address of a webb server is written as http://127.0.0.1:9322");
  }
  return url;
}

const PRIVATE = new BlockList();
for (const [network, prefix] of [["10.0.0.0", 8], ["100.64.0.0", 10], ["127.0.0.0", 8], ["172.16.0.0", 12], ["192.168.0.0", 16], ["198.18.0.0", 15]] as const) {
  PRIVATE.addSubnet(network, prefix, "ipv4");
}
PRIVATE.addAddress("::1", "ipv6");
PRIVATE.addSubnet("fc00::", 7, "ipv6");

/** Whether others can read what is sent to an address, since it leads through the internet and is not https. */
function overheard({ protocol, hostname }: URL): boolean {
  if (protocol === "https:") return false;
  const host = hostname.replace(/^\[|\]$/g, "");
  const family = isIP(host);
  if (family) return !PRIVATE.check(host, family === 4 ? "ipv4" : "ipv6");
  return host.includes(".") && !/\.(localhost|local|internal|home\.arpa)$/.test(host);
}

const UNITS: Record<string, number> = { ns: 1e-6, us: 1e-3, ms: 1, s: SECOND, m: MINUTE, h: 60 * MINUTE };

/** A duration as the API writes it, such as "1m30s", in milliseconds. The server refuses one that is none. */
function duration(text: unknown): number {
  let sum = 0;
  for (const [, number, unit] of String(text ?? "").matchAll(/([\d.]+)(ns|us|ms|s|m|h)/g)) sum += Number(number) * UNITS[unit!]!;
  return sum;
}

/** How long the server may take until its answer begins, and between two pieces of it. */
export function longest({ name, query, body }: Pick<Operation, "name" | "query" | "body">): number {
  let sum = PATIENCE + duration(query?.["wait"]);
  if (name === "testDestination") sum += ATTEMPT;
  if (READING.has(name) && (name !== "tryMonitor" || query?.["read"])) {
    const asked = body as { page?: object };
    const page = (name === "tryMonitor" ? asked.page ?? {} : asked) as { timeout?: string; ask?: unknown; summary?: boolean };
    sum += duration(page.timeout ?? PAGE_TIMEOUT);
    if (page.ask || page.summary) sum += MODEL;
  }
  return sum;
}

/** How long to wait after so many attempts, or undefined when webb wants to be left alone for longer than a minute. */
export function pauseBefore(asked: number, retryAfter = 0): number | undefined {
  if (retryAfter * SECOND > MINUTE) return undefined;
  return Math.max(retryAfter * SECOND, Math.min(2 ** asked * SECOND, MINUTE)) * (1 + Math.random() / 4);
}

/** What a `Retry-After` says: a number of seconds, or a time as a proxy may write it. */
function seconds(header: string | undefined): number | undefined {
  if (header === undefined) return undefined;
  const number = /^\d+$/.test(header) ? Number(header) : (Date.parse(header) - Date.now()) / SECOND;
  return Number.isNaN(number) ? undefined : Math.max(0, Math.ceil(number));
}

function failureIn(body: Buffer): Failure | undefined {
  try {
    const { error } = JSON.parse(body.toString()) as { error?: Partial<Failure> };
    if (typeof error?.code === "string" && typeof error.message === "string") return error as Failure;
  } catch {
    // Something else than webb answered.
  }
  return undefined;
}

function read({ headers, body }: Answer, as: Operation["as"]): unknown {
  switch (as) {
    case "json":
      return JSON.parse(body.toString());
    case "text":
      return body.toString();
    case "file":
      return new Blob([body], { type: headers["content-type"] ?? "" });
    case "nothing":
      if (body.length > 0) throw new Error("an answer without content was expected");
  }
  return undefined;
}

/**
 * Whether it is webb that says it is well. That a connection comes about does not tell: a tunnel or a proxy takes one
 * for a server that is gone.
 */
export async function isWebb(health: URL, headers: http.OutgoingHttpHeaders, signal?: AbortSignal, within = GREETING): Promise<boolean> {
  const ends = AbortSignal.any([AbortSignal.timeout(within), ...(signal ? [signal] : [])]);
  try {
    const answer = await send(health, { method: "GET", headers, signal: ends, agent: false }, undefined, within, () => {});
    return answer.status === 200 && (read(answer, "json") as Partial<Health> | null)?.status === "ok";
  } catch {
    signal?.throwIfAborted();
    return false;
  }
}

/**
 * Sends a request and reads the whole answer. `options.timeout` is for the connection, and `idle` for how long nothing
 * may come after that.
 */
export function send(url: URL, options: http.RequestOptions, body: string | undefined, idle: number, connected: () => void): Promise<Answer> {
  return new Promise((resolve, reject) => {
    let open = false;
    const request = (url.protocol === "https:" ? https : http).request(url, options);
    request.on("socket", (socket) => {
      const ready = () => {
        open = true;
        socket.setTimeout(idle);
        connected();
      };
      if (socket.connecting) socket.once(url.protocol === "https:" ? "secureConnect" : "connect", ready);
      else ready();
    });
    request.on("timeout", () => {
      const late = `nothing ${open ? "came" : "connected"} within ${(open ? idle : options.timeout!) / SECOND} seconds`;
      request.destroy(open ? new Error(late) : Object.assign(new Error(late), { code: "ETIMEDOUT" }));
    });
    request.on("error", reject);
    request.on("response", (response) => {
      const parts: Buffer[] = [];
      let size = 0;
      response.on("data", (part: Buffer) => {
        parts.push(part);
        size += part.length;
        if (size > LARGEST) request.destroy(new Error(`the answer is larger than ${LARGEST >> 20} MB`));
      });
      response.on("end", () => resolve({ status: response.statusCode!, headers: response.headers, body: Buffer.concat(parts) }));
      response.on("error", reject);
    });
    request.end(body);
  });
}
