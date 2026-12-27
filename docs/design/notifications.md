# Notifications

What a [monitor](monitoring.md) found is sent to the destinations in its `notify`: to a program as a signed webhook, to a person as a message by email, Slack, Telegram, Discord, ntfy or Gotify, or by way of an [Apprise server](#any-other-service) through any other service. So is the end of a [crawl](crawling.md#its-end) that names some. Who would rather look when it suits them subscribes to [a feed](#a-feed). This says how a destination is named, what is sent there, and what becomes of an attempt.

## Destinations

A destination is one text, the same on the command line, in a file and in the API. It is a name the server has, or an address:

| To | Address |
|---|---|
| a program, as a [webhook](#webhooks) | `https://example.com/hook#whsec_…`, with the secret it is signed with after the `#` |
| Slack | that of an incoming webhook, as Slack gives it: `https://hooks.slack.com/services/…` |
| Discord | that of a webhook, as Discord gives it: `https://discord.com/api/webhooks/…` |
| Telegram | `telegram://<the bot's token>@<chat>`; the chat is its number, as in `-1001234567890`, or a public channel's name |
| ntfy | `ntfy://ntfy.sh/<topic>`, or with a login `ntfy://<user>:<password>@…` or `ntfy://:<access token>@…`; `ntfy+http://` for a server without TLS |
| Gotify | `gotify://gotify.example.com/<token>`, with the token of an application there; `gotify+http://` for a server without TLS |
| [any other service](#any-other-service), by way of an Apprise server | `apprise://apprise.example.com/<key>`, where they are needed with `?tag=<tag>` and a login, as in `apprise://<user>:<password>@…`; `apprise+http://` for a server without TLS |
| email | `smtps://<user>:<password>@smtp.example.com/?from=webb@example.com&to=me@example.com` |

- Slack's and Discord's are known by their host, so what was copied there is pasted here.
- A character that has a meaning in addresses is written with its percent code, such as `%2F` for a `/` in a password.
- **Email:** `smtps` speaks TLS from the start, at port 465 unless another is given, and `smtp` turns to it once connected, at port 587. A password is sent over TLS only. Without a login, as for a relay on the same network, `smtp` uses TLS if the server offers it and takes its certificate as it is, since the server might as well offer none. `from` may be left out when the user name is an email address. `to` holds one address or several with commas; a message goes to all of them or, when the server refuses one, to none.
- A mistake is answered with how the kind that was probably meant is written, such as `ntfy://ntfy.sh/<topic>` for `https://ntfy.sh/<topic>` or for Apprise's `ntfys://`, and with nothing of what was given.
- A monitor or a crawl has at most 20 destinations, and none twice.
- A destination stays the same one, with [what it is still to be told](#what-is-still-to-be-told), when another address is put behind its name, or when only the password, token or signing secret in its address changes.

### Any other service

[Apprise](https://github.com/caronc/apprise) knows how to write to more than 200 services: Matrix, Microsoft Teams, Mattermost, Pushover, Signal, Home Assistant. Its [API server](https://github.com/caronc/apprise-api) is a small program that its user runs, [beside webb for example](../recipes/watching.md#to-any-other-service). webb hands it a message, and it hands that on.

- **Where it goes** is said on that server. `apprise://apprise.example.com` alone sends to the services in its environment, `APPRISE_STATELESS_URLS`. With a key, `apprise://apprise.example.com/family` sends to those it holds under it, and `?tag=phone` chooses among these, in the words Apprise has for it. Without a tag it leaves out the services that have one.
- **One service behind each destination** is best. Apprise answers when it has asked all of them, and says only that one did not take the message. It is then [tried again](#an-attempt), and comes once more to those that did.
- **webb writes text,** and says so. Apprise brings it into the form of each service, and escapes there what the form would take for more. A message has at most 4,000 characters, which most services take. For one that takes less, such as Pushover with 1,024, its address on the Apprise server says `?overflow=split`; without it, Apprise sends the whole and the service refuses it.
- **`type`,** by which Apprise chooses a sign or a color, is `failure` when pages cannot be read or a crawl failed, `success` when they can be again or it was completed, and `info` for the rest.
- **Who can reach it** should be webb alone. An Apprise server that holds keys shows what is behind them, unless it has a login (`APPRISE_AUTH_REQUIRED`) or hides it (`APPRISE_CONFIG_LOCK`). One that only has its environment, with `APPRISE_STATEFUL_MODE=disabled`, shows nothing.

**Which have a kind of their own,** from their documentation in December 2026, Apprise API 2.4 and Gotify 3.2 also tried:

| | What it takes | |
|---|---|---|
| Gotify | A title, a text and an address to open, as ntfy | A kind of its own. It takes a few lines here. An Apprise server for it alone takes 330 MB of disk and 180 MB of memory, and webb at rest less than 50 |
| Matrix | An access token of a user who has joined the room, a number for each message, HTML, and in an encrypted room the encryption | By way of Apprise |
| Mattermost, Rocket.Chat | The `text` and `attachments` of Slack's webhooks, but not the blocks webb writes to Slack, so only the title would come. In `text` each has a Markdown of its own, and nothing in their addresses says that they are no program's webhook | By way of Apprise |
| Microsoft Teams | Cards, for a workflow that its user sets up | By way of Apprise |

### Secrets

Whoever has such an address can write to the chat behind it, so it is a secret. There are two ways to give one:

- **By name,** the better one: the server's environment holds the address, as in `WEBB_NOTIFY_TEAM=https://hooks.slack.com/services/…`, and the monitor says `"notify": ["team"]`. Files with monitors then hold no secret, and an address changes in one place. A name has lower-case letters, digits and `_`. When a server starts whose environment lacks one that monitors name, its log says which, before anything is lost.
- **As it is,** in the monitor. The server keeps it in its data directory, which only its user can read.

An address is shown without what is secret in it: with its kind and host, and for Telegram and email with who receives it, as in `https://hooks.slack.com/…` or `telegram://…@-1001234567890`. An address with the mark `…` is refused, so that one that was shown is not taken for the real one. Errors and logs show no more than that. What a server answers is searched for the address's secrets before it is repeated.

### Why this form

Compared in December 2026, from their documentation:

| | A destination is | Secrets |
|---|---|---|
| Apprise 2.1, and changedetection.io through it | an address, with a scheme for each of its many services | in the address |
| Shoutrrr 0.8 | an address | in the address |
| Gatus | a block of settings for each kind | `${NAME}` from the environment, anywhere in its file |
| Grafana | a contact point with a name, whose settings depend on its kind | `$NAME` from the environment in its files; exports say `[REDACTED]` |

One address is the only form that fits an option, a line in a file and a field of the API alike, and a name keeps it out of all three. Replacing `${NAME}` anywhere in an address was left out: whoever may write a monitor, an assistant led astray by a page among them, could then send any variable of the server's environment to a host of their choice.

### Which there are, and whether they work

```
$ webb destination list
NAME   KIND
phone  ntfy
team   slack

$ webb destination test phone team
sent  phone
webb: team: undelivered: hooks.slack.com answered with status 404: no_team
```

- **The names and kinds** are what a monitor's writer needs, on the command line as from [`GET /v1/destinations`](api.md#destinations). An [assistant](mcp.md#monitors) sees them where it lists the monitors. Nothing of an address is among them.
- **A test** sends a message that says it is one, by the way every message takes, and waits for the answer. It is one attempt: a wrong token shows at once and in the words of who refused it, and not days later, when something has changed and the attempts have run out.
- A program is sent an event of the type `test`, signed like the others. It is no change, so it has none of a change's fields: `{"type": "test", "timestamp": "…", "data": {"message": "…"}}`.
- What can be tested has a name. An address that stands in a monitor is tested by its first change.

Compared in December 2026, from their documentation: urlwatch sends a test with `--test-reporter <name>`. GitHub's API has a webhook sent a `ping`, an event of its own type. Healthchecks.io lists the places it sends to with `name` and `kind`, and without their addresses. changedetection.io's API gives and takes the addresses themselves.

## Messages

When a check has ended, a person is sent one message with every change they have not been told of. Its title says the monitor and what happened: `pricing: Plans and prices changed`, or `pricing: 2 changed, 1 cannot be read`. When all that changed on a page are [entries](monitoring.md#entries-of-a-list) of its list, it says how many: `jobs: Jobs has 2 new entries`, or `shop: Shop has 1 new entry, 2 changed, 1 gone`. For each change follow the page, with its address, the time in the monitor's time zone, and the difference or the reason why it cannot be read. Where the monitor has [conditions](monitoring.md#conditions), those that were met come before the difference, each with its value, and with the one before where that was another. A value told there is not told again below:

```text
laptop: Example Laptop changed

https://example.com/laptop · 1 Dec 2026, 09:00 CET
price falls by 5%: $1,299.00 → $1,199.00
stock: In stock → Only 3 left
```

A new entry is told by its title, which leads where the entry's `url` does, since that is where its reader wants to go. Its other values stand below, but for those that repeat its title or its address:

```text
jobs: Jobs has 1 new entry

https://example.com/jobs · 1 Dec 2026, 09:00 CET
title has 'engineer'
+ Frontend engineer (https://example.com/jobs/127)
  place: Hamburg
  and 1 other entry that meets no condition
```

One that changed has `~` in place of the `+`, and its values before and after: `price: $10 → $5`. One that is gone has `-`, and its address leads nowhere the reader wants to go, so the page's leads instead.

What [cannot be judged](monitoring.md#numbers) is told in the same way: `price falls by 5%: there is no number in “Contact us”`. A change that is [held back](monitoring.md#what-is-held-back) is in no message.

Where a [language model](language-models.md#a-monitor) was asked, its summary and its reason come next, each with the model's name, and the difference stands below them:

```text
Summary by claude-opus-5-6: The Pro plan costs $25 a month instead of $20.
It matters, says claude-opus-5-6: a price has changed.
```

When it could not judge a change, a line says why: `Not read by a language model: …`.

The end of a crawl is a message of its own, with what it has read, why it failed if it did, and where its pages are:

```text
crawl of https://docs.example.com/guide: completed

https://docs.example.com/guide · 1 Dec 2026, 08:03 UTC
337 pages read, 2 could not be read, 1 left out by robots.txt
GET /v1/crawls/01990a2e-7c1b-7d3a-9a53-0c4e8a7f1b20/pages gives them until 2 Dec 2026, 08:03 UTC
```

| | Form | At most |
|---|---|---|
| Slack | rich text blocks | 4,000 characters |
| Telegram | HTML | 4,096 characters |
| Discord | Markdown, below the title in an embed | 4,096 characters |
| ntfy | plain text; a click opens the page when there is one change, and the entry when it is about one that is there | 4,096 bytes |
| Gotify | plain text, with the same click; its priority is 5, at which the app gives a sound. An application there has 0 unless its user says otherwise, and with that no notice is shown | 4,000 characters |
| Apprise | [plain text](#any-other-service) | 4,000 characters |
| Email | plain text and HTML, one beside the other | 100,000 characters each |

A message that is longer is cut, with `… (shortened)` where something is missing. The longest differences are cut first, at the end of a line, so that every change is told of as long as there is room. A title has at most 200 characters.

**A page's text is only text, and so is a model's.** It makes no format, no link, no mention and no header. A message is put together from pieces that each know what they are, and every destination's form escapes them:

- Slack's rich text says of each piece what it is, so nothing in it is parsed. Its older format, `mrkdwn`, has no way to write a `*` or a `_` that is only itself.
- For Telegram and email, `<`, `>`, `&` and quotes are escaped. Telegram takes `@name` for a mention by itself, so a character that is not seen stands behind such an `@`.
- For Discord every ASCII punctuation mark is escaped, and `allowed_mentions` allows none.
- For ntfy, Gotify and Apprise, title and address are fields of a JSON object and not headers, and the text is said to be plain.
- In email, the title is on one line and encoded as a header demands.
- Links lead to `http` and `https` addresses only, and control characters are left out.

Telegram and mail programs make links of addresses they find in a text. These show where they lead.

### Pictures

When a page [looks different](screenshots.md), the message holds a picture of it: [before above after](screenshots.md#what-a-person-is-shown), cut to where it differs. A monitor of texts or values with `notify_screenshot` has [what changed marked on the page](screenshots.md#beside-a-change-of-what-a-page-says).

| | Where it stands | The text beside it, at most |
|---|---|---|
| Email | Below the HTML text, as a part of the same mail | as above |
| Telegram | A photo, with the message as its caption | 1,024 characters |
| Discord | In the embed, below the text | as above |
| ntfy | An attachment, which the app shows below the text | 4,096 bytes with title and click, and fewer in other scripts than Latin, since they stand in the request's address |
| Apprise | An attachment, for the services that take one | as above |

- **One picture a message,** of the first of its changes that has one. Where a message tells of several, that one says `The picture shows this page.` The others have theirs [over the API](api.md#changes).
- **Slack's webhooks and Gotify take no picture** but by an address that anyone can open, which webb has none of. There, and in a program's webhook, the difference lists the places that differ.
- **Where one was asked for and there is none,** a line beside the change says why, as in `No picture: example.com refused the request: status 403`. Only destinations that take pictures are told.
- **No message is lost for its picture.** One that a destination refuses for good, as an ntfy server does that keeps no files, is sent once more without it at once. When three attempts have failed, the next ones go without it.

## Webhooks

A program is sent one change at a time, in order, and none that is [held back](monitoring.md#what-is-held-back). A webhook follows [Standard Webhooks](https://www.standardwebhooks.com), so that a receiver checks it with a library that exists for its language:

```
POST /hook
content-type: application/json
webhook-id: change-5f0c93ae-1024
webhook-timestamp: 1796115600
webhook-signature: v1,K5oZfzN95Z9UVu1EsfQmfVNQhnkZ2pj9o9NDN/H/pI4=

{"type": "page.changed", "timestamp": "2026-12-01T09:00:00Z", "data": {"id": "5f0c93ae-1024", "monitor": "pricing", …}}
```

- `data` is the change as [`GET /v1/changes`](api.md#changes) gives it, and `type` its `kind` after `page.`. A difference over 100 KB is left out, since many servers refuse such a body; one of its `warnings` then says where to ask for it.
- The end of a crawl has the `type` `crawl.ended`, and its `data` is the crawl as [`GET /v1/crawls/{id}`](api.md#a-crawl) gives it: `{"type": "crawl.ended", "timestamp": "…", "data": {"id": "01990a2e-…", "state": "completed", "read": 337, …}}`.
- Later versions may send other types. A receiver answers one that it does not know with 2xx, or webb takes it for not received and tries again.
- `webhook-id` is the same at each attempt, so a receiver that gets a change twice can tell. It holds the `id` of the change or of the crawl, which is never that of another server's. `webhook-timestamp` is the attempt's, in seconds.
- The signature is the HMAC-SHA256 of `<id>.<timestamp>.<body>`, in base64. Its key is the secret after `whsec_`: 24 to 64 random bytes in base64, as `openssl rand -base64 32` makes them.
- **The secret belongs to the destination,** as the standard has it, and stands in its address after `#`, a part of an address that is never sent. The receiver of many monitors needs one secret, and not one of each. A webhook without a secret is refused, since its receiver could not tell webb from anyone else.

Asymmetric signatures and signing with two secrets at once, which the standard also has, are left out: whoever runs webb runs the receiver, or can change its secret there.

## A feed

`GET /v1/changes.atom` gives the same changes to a feed reader: those of all monitors, or with `?monitor=pricing` of one, whether or not it has a destination. It is Atom, which every reader knows. A reader keeps what it has seen, sorts it and shows it on every device, so webb needs [no page of its own](../adr/0003-no-web-console.md) for that.

- **Each change is an entry,** and not each check, as in a message: a reader marks one as read, or keeps it. The changes of a monitor's first check and those [held back](monitoring.md#what-is-held-back) are left out, as everywhere where people are told.
- **An entry says what a message says of one change,** and leads where that does. Its category is the monitor, for readers that sort by it. It has no picture: a reader asks for one without its login, and in the feed itself 500 of them would be too much. What a screenshot shows is told in words.
- **The page's text is only text.** An entry's content is the HTML that an email has, so every reader shows it, with the same pieces, each escaped, and escaped once more as the feed's. A server never sends it as HTML, which a browser would run as a page of the server's.
- **Its number makes its `id`,** together with the name webb gave its data directory and the time of the change. It stays the same after a restart, on another machine and in both feeds, so that nothing comes twice. After a return to an older copy of the data, new changes get used numbers again, and the time tells them from those the reader knows.
- **It holds the newest 500 changes,** or as many as come to 4 MB, for as long as [their monitors keep them](api.md#monitoring). A reader that comes once a week misses none of 70 a day. When there are older ones, the feed's subtitle says so, and `webb changes` has them. Miniflux takes feeds of up to 15 MB.
- **Asking often costs little.** An answer has an `ETag`, and is 304 without a body as long as nothing new was found. There is no `Last-Modified`: it counts in seconds, and a second change within one would stay unseen.

### Its login

A reader cannot send a [token of the API](api.md#reaching-it). What nearly all of them can is HTTP Basic, a user name and a password beside the feed's address. The password is a token of its own that the server's environment holds, `WEBB_FEED_TOKEN`, and the user name may be any.

- **It opens the feed and nothing else.** `WEBB_TOKEN` can do everything: read pages with the server's [logins](sessions.md), and delete monitors. Readers are often run by others, send passwords from one device to the next and write them into exports. So the feed does not take `WEBB_TOKEN` as its password, and says how to set the other one.
- **Not in the address,** as in `?token=…`: an address stands in the logs of every proxy, in exported lists of feeds, and in the messages of a reader that cannot reach it. For a reader that knows no login, a proxy in front of webb can add the header.
- **Only the feed takes Basic.** A browser keeps such a login and sends it along with every later request, also with those another site's page asks for. A feed can only be read, and not by such a page.
- Without `WEBB_TOKEN` a server answers this machine only, and asks no reader on it for a login either.

Compared in December 2026, from their documentation, and tried with FreshRSS 1.31:

| | |
|---|---|
| FreshRSS, Miniflux, Feedbin, Inoreader (Pro) | Take a user name and a password for a feed |
| Feedly | Takes no login for a feed |
| changedetection.io, GitHub for private activity | Have a token in the feed's address |

## An attempt

A host has 10 seconds to answer, or 30 when it is sent a [picture](#pictures). An Apprise server, which answers when its services have, gets a minute, and a mail server that for the whole exchange. Then the message is delivered, is to be tried again, or has failed:

| | When |
|---|---|
| Delivered | 2xx, or the mail server took the message |
| Again later | No answer, 408, 425, 429 or 5xx; from a webhook any status but 2xx and 410; from Apprise 424, with which it says that a service did not take the message; from a mail server a 4xx code |
| Failed | 410; from a service any other 3xx or 4xx; from a mail server a 5xx code; an address webb may not reach |

- A webhook is tried again after answers such as 404, since its receiver may be a program that is being set up. A chat that says 404 stays gone, and Discord blocks who keeps asking.
- **The pauses** between attempts are those the standard gives as an example: 5 seconds, 5 minutes, 30 minutes, then 2, 5, 10, 14, 20 and 24 hours. After the tenth attempt, about three days after the first, the delivery has failed. A destination that asks for a longer pause, by `Retry-After` or as Telegram does in its answer, gets it, up to a day.
- **A delivery can arrive twice,** when its answer is lost on the way, or when the server is killed or stops before the answer is there. A webhook then has the same `webhook-id`, and an email that holds the same changes the same `Message-ID`.

## What is still to be told

A monitor's changes have numbers that only grow, and the server keeps for each destination the last one it was told of. What comes after it is still to be told, once the check that found it has ended.

- A program gets the next one, and the one after that when it has taken this one. A person gets all of them in one message, so one that is tried again also tells what was found since.
- When a delivery has failed for good, its changes are given up: the log says so, and the monitor shows the reason until something is delivered. The changes can still be read with [`GET /v1/changes`](api.md#changes).
- A destination that is added is told of what is found from then on.
- The end of a [crawl](crawling.md#its-end) is told to each of its destinations once, and is tried again as long as the crawl is kept, for 24 hours.

## The way out

Notifications leave by the same way as everything else ([ADR 0006](../adr/0006-addresses-it-may-reach.md)): `internal/fetch` sends the request, or opens the connection to a mail server. It refuses addresses webb may not reach, uses the proxy when there is one, spaces requests to a host and keeps its `Retry-After`. A redirect is not followed: a message goes to the host it was meant for, and to no other.

**A destination that the environment names may be on the same machine or in a private network:** whoever runs the server wrote its address, as that of a [language model](language-models.md#naming-a-model). It is asked without the proxy when its address says that it is there. An address in a monitor or a crawl comes from whoever can ask the server, and leads to the public internet only.

A mail server is reached through the proxy too. When the proxy lets only web traffic through, the message is not sent around it, and the reason says so.
