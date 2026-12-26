# 0006. A server reaches the public internet only

- Status: accepted
- Date: 2026-12-26

## Context

A program that fetches any address it is given can be used to reach what its caller cannot: services on the same machine, on the private network, or a cloud's metadata endpoint. An address can lead there directly, through a name, a redirect, or a request a page makes in the browser.

## Decision

| Used as | Private and loopback addresses | Link-local addresses, cloud metadata among them |
|---|---|---|
| Commands (`webb scrape`, `crawl`, `map`) | allowed: the person at the keyboard can reach them anyway | refused |
| `webb serve` and `webb mcp` | refused, unless started with `--allow-private` | refused |

- The check is made on the address a connection is opened to, after the name is resolved, for every redirect and for every connection Chromium opens. Chromium's only way out is a proxy inside webb that makes this check.
- The API listens on loopback. To listen elsewhere it needs a token. Without a token it answers only requests whose `Host` is a loopback name, so a web page cannot reach it through a name of its own.

## Rationale

- Checking a name before connecting is not enough: it can resolve differently a moment later.
- An assistant that reads a page with hidden instructions can be led to ask for an internal address, so the MCP server follows the server's rule.

## Alternatives considered

- A list of forbidden names: it cannot be complete.

## Consequences

- Webhooks to a service on the same machine need `--allow-private`, or that service's host named with `--allow-host`.
