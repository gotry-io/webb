import * as http from "node:http";
import type { AddressInfo } from "node:net";
import type { TestContext } from "node:test";

/** What a fake server was asked. */
export interface Asked {
  route: string;
  headers: http.IncomingHttpHeaders;
  body: string;
}

type Reply = (response: http.ServerResponse, asked: Asked) => void;

export function json(status: number, body: unknown, headers: http.OutgoingHttpHeaders = {}): Reply {
  return (response) => response.writeHead(status, { "content-type": "application/json", ...headers }).end(JSON.stringify(body));
}

export function failure(status: number, code: string, headers?: http.OutgoingHttpHeaders): Reply {
  return json(status, { error: { code, message: `it is ${code}` } }, headers);
}

/** What a server does that is killed. */
export const broken: Reply = (response) => response.socket!.destroy();

/** Starts a server that gives these replies one after the other, and the last one from then on. */
export async function serve(t: TestContext, ...replies: Reply[]): Promise<{ url: string; asked: Asked[] }> {
  const asked: Asked[] = [];
  const server = http.createServer(async (request, response) => {
    let body = "";
    for await (const part of request) body += part;
    const one = { route: `${request.method} ${request.url}`, headers: request.headers, body };
    asked.push(one);
    replies[Math.min(asked.length, replies.length) - 1]!(response, one);
  });
  await new Promise<void>((ready) => server.listen(0, "127.0.0.1", ready));
  t.after(() => {
    server.close();
    server.closeAllConnections();
  });
  return { url: `http://127.0.0.1:${(server.address() as AddressInfo).port}`, asked };
}

/** Lets the pauses between attempts pass at once, and counts their seconds. */
export function hurry(t: TestContext): { seconds: number } {
  const passed = { seconds: 0 };
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const real = setInterval(() => {
    t.mock.timers.tick(250);
    passed.seconds += 0.25;
  }, 1);
  t.after(() => clearInterval(real));
  return passed;
}
