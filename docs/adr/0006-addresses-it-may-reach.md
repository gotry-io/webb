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

- The check is made on the address a connection is opened to, after the name is resolved, for every redirect and for every connection Chromium opens. Chromium's only way out is a proxy inside webb that makes this check, and WebRTC, whose UDP would pass it by, sends none.
- **A made-up address is refused as a private one is.** A tunnel on the machine, such as Surge or Clash, can give every name an address of its own from 198.18.0.0/15 and look the name up itself later. webb then sees no difference between a public name and one that leads to this machine. `--allow-private` has it read them, if it may also reach this machine and its network, and `--allow-host` allows one host.
- **Behind `--proxy` webb checks what it can see from here.** The proxy is the user's own and looks names up itself. webb refuses private addresses and names, and a name that this machine resolves to a private address; one that it does not resolve is left to the proxy. What the proxy reaches beyond that is for the proxy to refuse.
- **What the server's environment names may be anywhere,** link-local addresses aside: a [language model](../design/language-models.md) and a [destination](../design/notifications.md#destinations) of messages. Whoever runs the server wrote the address, and often means a program beside it. Who asks the server can have a message sent there, and reads nothing from it. A destination that is written out in a monitor or a crawl comes from whoever can ask, and follows the table.
- The API listens on loopback. To listen elsewhere it needs a token. Without a token it answers only requests whose `Host` is a loopback name, so a web page cannot reach it through a name of its own.

## Rationale

- Checking a name before connecting is not enough: it can resolve differently a moment later.
- An assistant that reads a page with hidden instructions can be led to ask for an internal address, so the MCP server follows the server's rule.

## Alternatives considered

- A list of forbidden names: it cannot be complete.
- Reading made-up addresses all the same where public names have them: whoever owns a name decides where it leads, and `127.0.0.1` has many public names already. The tunnel would connect webb to it.
- `--allow-host` for the places messages go to: it is there for pages. webb would then read those of the program behind it, too, for whoever can ask.
- Asking a public resolver where a name leads when this machine makes its addresses up: the resolver would learn of every site webb is asked to read, and the tunnel may still lead elsewhere.
- Naming the address that was checked to the proxy, in place of the host: proxies choose a way and refuse sites by name, many machines behind one resolve no public names, and the proxy's network may know other addresses for a name than this one.

## Consequences

- A browser named by `--browser-url` takes the same way for what its pages request. That its WebRTC sends no UDP past it is up to [how it was started](../install.md#a-browser-elsewhere), which webb cannot see.
- Behind a tunnel that makes addresses up, a server and an assistant's webb read nothing until their user has decided with `--allow-private`. The failure says so.
- A proxy inside a private network lets a server read whatever that proxy lets it: a name that is private only there passes. Such a proxy needs rules of its own when others may use the server.
- Webhooks to a service on the same machine are sent to a destination that the server's environment names.
