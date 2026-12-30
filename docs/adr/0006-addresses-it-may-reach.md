# 0006. A server reaches the public internet only

- Status: accepted
- Date: 2026-12-26

## Context

A program that fetches any address it is given can be used to reach what its caller cannot: services on the same machine, on the private network, or a cloud's metadata endpoint. An address can lead there directly, through a name, a redirect, or a request a page makes in the browser.

## Decision

| Used as | Private and loopback addresses | Link-local addresses, cloud metadata among them |
|---|---|---|
| Commands (`webb scrape`, `crawl`, `map`) | allowed when an address on the command line is one: the person at the keyboard can reach it anyway | refused |
| `webb session login` | allowed: the person is in the window, and a login can lead from a public site to a private network's | refused |
| `webb serve` and `webb mcp` | refused, unless started with `--allow-private` | refused |

- The check is made on the address a connection is opened to, after the name is resolved, for every redirect and for every connection Chromium opens. Chromium's only way out is a proxy inside webb that makes this check, and WebRTC, whose UDP would pass it by, sends none.
- **Clouds serve a machine's credentials and setup outside the link-local blocks too:** Azure at the public address 168.63.129.16, Alibaba Cloud at 100.100.100.200, and AWS, Google Cloud, Oracle Cloud and others at private IPv6 addresses. These are refused as link-local ones are, by a list in [`internal/address`](../../internal/address/address.go). On Azure the machine's names come from that address as well, which the system asks and no page can.
- **A page on the internet leads no command into a private network,** by a redirect, a link or a script. An address on the command line is in a private network by its name, such as `localhost` or `wiki.internal`, or by where its name leads, when that is nowhere else. Then everything the command reads may be in one. This is found out once, as the command starts, and a name that led into a private network then leads to no public address later.
- **A made-up address is refused as a private one is.** A tunnel on the machine, such as Surge or Clash, can give every name an address of its own from 198.18.0.0/15 and look the name up itself later. webb then sees no difference between a public name and one that leads to this machine. `--allow-private` has it read them, if it may also reach this machine and its network, and `--allow-host` allows one host. A command reads them, and still refuses the private addresses it can see.
- **Behind `--proxy`, or a proxy that the environment [names](../design/reading.md#proxies), webb checks what it can see from here.** The proxy is the user's own and looks names up itself. webb refuses private addresses and names, and a name that this machine resolves to a private address; one that it does not resolve is left to the proxy. What the proxy reaches beyond that is for the proxy to refuse.
- **What the server's environment names may be anywhere,** link-local addresses aside: a [language model](../design/language-models.md) and a [destination](../design/notifications.md#destinations) of messages. Whoever runs the server wrote the address, and often means a program beside it. Who asks the server can have a message sent there, and reads nothing from it. A destination that is written out in a monitor or a crawl comes from whoever can ask, and follows the table.
- The server listens on loopback, for the API and for assistants. To listen elsewhere it needs a token. Without a token it answers only requests whose `Host` is a loopback name, so a web page cannot reach it through a name of its own.

## Rationale

- Checking a name before connecting is not enough: it can resolve differently a moment later.
- A page's scripts are not the person who asked for it. Chrome keeps those of a public page from a private network ([Local Network Access](https://developer.chrome.com/blog/local-network-access)), and does not where all of its requests go through a proxy, as they do here. Without the rule, any page that is read could send requests to a router or to a program on this machine, and one whose name leads elsewhere a moment later could read their answers.
- A name that leads into a private network could answer with a public address the next time it is asked, whose page would then have the way of a private one.
- An assistant that reads a page with hidden instructions can be led to ask for an internal address, so the MCP server follows the server's rule.

## Alternatives considered

- A list of forbidden names: it cannot be complete.
- Reading made-up addresses all the same where public names have them: whoever owns a name decides where it leads, and `127.0.0.1` has many public names already. The tunnel would connect webb to it.
- The rule for each page that a command reads, by where that page itself is: a crawl would then follow a link from the internet into a private network, which nobody named.
- `--allow-private` for commands: who names a private address has said it.
- `--allow-host` for the places messages go to: it is there for pages. webb would then read those of the program behind it, too, for whoever can ask.
- Asking a public resolver where a name leads when this machine makes its addresses up: the resolver would learn of every site webb is asked to read, and the tunnel may still lead elsewhere.
- Naming the address that was checked to the proxy, in place of the host: proxies choose a way and refuse sites by name, many machines behind one resolve no public names, and the proxy's network may know other addresses for a name than this one.

## Consequences

- A browser named by `--browser-url` takes the same way for what its pages request. A program can speak the DevTools protocol and pass over the proxy that a page is given, without a word, so webb [tries it](../install.md#a-browser-elsewhere) each time it connects, and opens no page in one that fails. That its WebRTC sends no UDP past it is up to [how it was started](../install.md#a-browser-elsewhere), which webb cannot see.
- Behind a tunnel that makes addresses up, a server and an assistant's webb read nothing until their user has decided with `--allow-private`. The failure says so.
- A proxy inside a private network lets a server read whatever that proxy lets it: a name that is private only there passes. Such a proxy needs rules of its own when others may use the server.
- A public address that forwards into a private network is refused, and the message says to name the private one. So is a public page that logs its reader in at a private network's site.
- A command that is given addresses of both kinds reaches private ones for all of them.
- Webhooks to a service on the same machine are sent to a destination that the server's environment names.
