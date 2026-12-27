# 0010. A session is for the hosts its user named

- Status: accepted
- Date: 2026-12-26

## Context

A [session](../design/sessions.md) lets webb read what only a logged-in person sees. It holds cookies, and a cookie says itself where it goes: often to every host of a domain. Browsers follow that, and so do the tools that keep a browser's state.

webb is not used as a browser is. A server reads what anyone with its token asks for, for months, without anybody watching. The other secret a request can hold, its `headers`, goes to the scheme and host the user named and nowhere else.

## Decision

- A session names its hosts, each with its scheme. What it holds is sent to these, whatever its cookies allow, in a plain request and in Chromium alike.
- A page that is named and is on another host is refused. One that ends on another host has failed.
- A session is written whole, hosts and cookies together, and no answer gives a value back.

## Rationale

- One rule for all credentials can be remembered, and checked.
- Whose page an answer is can always be said. With the browser's rule, a page of another host is the user's or a stranger's, as the cookies happen to be.
- A token's holder cannot have a session sent to a host of their own choice, such as a forgotten one on the same domain.
- Whoever imports the cookies of a whole browser gives webb one login and not all of them.

## Alternatives considered

- **The browser's rule, by the cookies' domains:** nothing to name, and pages that load from several hosts of a domain work at once. It gives a login to each host of the domain, the ones run by others among them.
- **The host of the page alone, as for `headers`:** nothing to name either. A page that takes its data from `api.example.com` could then never be read.
- **Leaving Chromium to its own rule** and keeping to the hosts in plain requests only: the same request would then send the login to more hosts on one day than on another.
- **Not asking the other hosts of the domain at all** while a session is used: simpler, and nobody is taken for a stranger. Most pages behind a login would then lack their scripts, styles and images, which need no login, until their user had named each host.

## Consequences

- Chromium decides itself which cookies it sends, and cannot be told to leave them out. So webb has to [lead its requests](../design/sessions.md#other-hosts-of-the-domain) to the other hosts of the domain through a name for which there are none.
- A user has to name a second host where a page takes its data from one. webb names it when it sees the need: as a failure where that is certain, and in the page's `warnings` where it is not.
