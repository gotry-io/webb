# Sessions

Some pages are there only for who is logged in. A session is such a login, made once by a person and then used by webb: in one request, in a crawl, or in a monitor that reads for months.

```bash
webb session login https://app.example.com --output work.json
webb scrape https://app.example.com/reports --session work.json
```

The first opens a window of the browser. The person logs in there, with a second factor or whatever the site asks for, and presses Enter in the terminal. webb never sees the password.

## What a session is

What a browser keeps so that a site knows its visitor again, and the hosts it is for:

```json
{
  "hosts": ["https://app.example.com"],
  "cookies": [
    {"name": "sid", "value": "…", "domain": "app.example.com", "path": "/", "expires": 1798761600, "httpOnly": true, "secure": true, "sameSite": "Lax"}
  ],
  "origins": [
    {"origin": "https://app.example.com", "localStorage": [{"name": "token", "value": "…"}]}
  ]
}
```

- **`hosts`** are those the user named, each with its scheme, and its port when that is not the scheme's own. Without one it is [understood](api.md#reading-a-page) as in any address.
- **`cookies`** and **`origins`** are written as [Playwright](https://playwright.dev/docs/auth) writes them. A cookie whose `expires` is `-1` has no end. One whose `domain` begins with a dot is for the hosts below it too, of which only those in `hosts` get it.
- What is for none of the hosts is not kept, nor is what has expired. A session that then holds nothing is refused.
- 1 to 20 hosts, and 4 MB in all.

Some sites keep the login in the browser's local storage and not in a cookie. Only a browser can hand that over, so a page of a host with local storage in the session is read in Chromium at once, unless `browser` is `"never"`. Without a Chromium, it is read with the cookies alone and carries a warning.

## Where one comes from

| Command | Makes a session of |
|---|---|
| `webb session login <url>... --output <file>` | what a person did in a window. The first address is opened, and the others name more hosts |
| `webb session import <file> <url>... --output <file>` | a `cookies.txt`, as browser extensions and curl write it, or a storage state of Playwright |

- Both keep only what is for the hosts of the addresses named. A `cookies.txt` often holds every login of its browser, and none but those asked for should leave it.
- `login` adds the host the window stands on in the end, when it is of the same domain: `example.com` often leads to `www.example.com`. It says which hosts the session is for, and which others of the domain the pages asked, in case [these are needed too](#other-hosts-of-the-domain).
- The window is the browser's own, under its own name and with an empty profile that is deleted afterwards. It is a private one, of the kind that pages are later read in: they go through webb, [nothing else](reading.md#chromium) leaves it, and what works for a site in the one works in the other. A login that needs a cookie of another site, set in a frame, is up to the browser in both: Chrome takes such cookies, and Debian's Chromium does not. A person is at work there and not webb. It still says to sites that a program started it, and a few let nobody log in then. A login made in one's own browser, exported from there and imported, is the way for those.
- **An answer to a [consent banner](consent.md)** given in that window is kept with the login. For a site that shows its pages only after one, a session may hold nothing else.
- A page that is read by a [proxy](reading.md#proxies) needs a login made by the same one, as with `--proxy berlin` for both: sites tie a login to where it was made.
- The file can be read by its user only. A command that reads with it [renews it](#a-session-that-is-renewed) in place.

There is no third way for now. [Actions](actions.md) that fill in a password would have to run on every read, and some sites block an account that logs in every hour. A second factor ends that way altogether.

### On a server

A server mostly has no screen. The session is made on a laptop and given to it under a name:

```bash
webb session set work work.json --server https://webb.example.com
webb monitor add reports https://app.example.com/reports --session work --schedule "every 1h" --server https://webb.example.com
```

The server keeps it in its database. `webb session list` shows the names it has, and [the API](api.md#sessions) takes them wherever a page is asked for. Logging in again is the same two steps under the same name, and what a monitor holds of its pages stays. The commands `scrape` and `crawl` read by themselves and take the file. `webb monitor add --session work` takes the server's name for it, since the server does the reading.

The two copies live apart from then on. Some sites give a new cookie at each use and take the old one no more, and there only one of the two lasts. A login for each place is better.

## Where it is sent

The rule is that of [`headers`](reading.md#requests): **to the schemes and hosts its user named, and nowhere else.** `hosts` names them. It holds for the page, for its redirects, and for all that the page loads in Chromium.

- Of a named host, a cookie goes where the cookie says: to its `path`, and a `secure` one by `https`. A cookie for all of `example.com` goes to `https://app.example.com` when that is named, and not to `https://api.example.com` or `http://app.example.com`.
- **A plain request** to any other host is made without the session, as after a redirect.
- **In Chromium,** hosts of other domains get none of the session's cookies and are asked as always. The other hosts of the same domain, and a named one by another scheme or port, are [asked as a stranger would](#other-hosts-of-the-domain). The page itself may not go to one of them: it has failed then ([below](#whose-page-it-is)).
- What is in local storage can be read by the scripts of a named host's pages, and goes where those send it. That is how such a site works, and webb has no part in it.
- `robots.txt` and sitemaps are read without a session.
- `insecure` with a session is refused: without the certificate nobody can say who gets it. So is a `Cookie` among the `headers`, since a page has one or the other.

### Other hosts of the domain

Many pages behind a login load their files from `static.example.com` and their data from `api.example.com`. The files are the same for everybody and need no login. The data does, and its host has to be named.

webb asks such a host without the session, and takes no cookie from it: one for the whole domain would take the place of the login. A frame with a page of such a host runs its scripts, and these see no cookie and set none: the host may be run by somebody else. What becomes of the page depends on what it wanted there:

| The page, from a host that is not named | |
|---|---|
| loads scripts, styles, images, fonts or media | It gets them, and nothing is said |
| loads a script or a style, or asks for data, and the host answers 401 or 403 | It fails as `session`. The message names the host and says to add it to those of the session |
| asks for data or shows a frame, and is answered; or opens a WebSocket, or has a worker ask, which is not possible | It is read, and a [warning](reading.md#warnings) names the host |
| does so, and has next to nothing on it in the end | It fails as `session` |
| does so, and fails for another reason, such as a `wait_for` that never comes | The failure's message names the host too |

```
the page also wants data from api.example.com, where it was a stranger, since the session does not
name this; if something is missing, add it to the hosts of the session
```

**With a warning alone, a page can lack its main part.** The host may have answered with an empty list, and the page may show its frame and "nothing here yet". No rule can see that this is not what its user would get. `wait_for` and required fields can, as they do for [other pages for strangers](#a-session-that-ran-out). So a monitor with a session should have one of the two. The monitor shows the warning with the page, as `webb monitor show --pages` prints it, and sends nobody a message about it.

How it is done: Chromium adds the cookies to a request after the last moment at which a program can change it, so they cannot be taken out there. webb has the request go on to a name that no site has, `0.webb.invalid`, for which Chromium holds no cookies. The page still sees the address it asked for. [webb's proxy](reading.md#chromium), the page's only way out, knows which host is meant, and asks it without `Cookie` and passes on no `Set-Cookie`. A script could still read those that are for the whole domain and not `HttpOnly`, so the proxy adds `Content-Security-Policy: sandbox allow-scripts allow-forms` to each answer: a frame's page then has an origin of its own, without cookies and local storage. To a script, a style or an image it means nothing. WebSockets and what a worker asks for cannot be led to another name in this way. The proxy does not connect them.

## Whose page it is

A page is another one for each who asks. So whoever gets a page has to know whose it is.

| The page | |
|---|---|
| named, and on a host of the session | It is read with the session, and the answer says so: `"session": "work"` |
| named, and on another host: an address to scrape, one of a list, the start of a crawl | The request is refused as `invalid_request`. The user expects a page of theirs and would get everybody's |
| found by a crawl on another host, by `scope` or `external_links` | It is read without the session, as anybody sees it, and its answer has no `session` |
| on a host of the session, but led to another host by a redirect, a script or an action | It fails as `session`. Nothing of the session went there. It is a login page more often than not, and never the page that was asked for |

So each page with `session` in it was read from start to end from hosts the session is for. A page that moved to another host for good is read again once the session names that host too.

Which of these a page is depends on nothing but its host and those of the session. So as long as the session's hosts stay, a monitor reads each page as the same person on every check, and never compares one with that of somebody else. When a login for other hosts takes the session's place, the pages this concerns can be told as changed, once.

## A session that ran out

It fails as `session`, a code of its own, since only a person can help. It is never content, and never "nothing changed": a monitor lists its pages as `failed`, keeps what they said, and [tells it](monitoring.md#a-check) as it tells any page that cannot be read.

These are the signs, each of which says so on any site:

| Sign | |
|---|---|
| The site answers 401 | It asks for a login by the protocol. 403 is `refused`: the account may not see this page |
| The page led to another host | as above. Companies log in on a host of its own |
| Another host of the domain lets nobody in, or next to nothing is on the page that wanted data from one | [as above](#other-hosts-of-the-domain): the login may be good, and the host has to be named |
| The page led to another path, which is a login's: `/login`, `/sign-in`, `/users/sign_in.php` | unless it was asked for |
| The page led to another path, whose page has a field for the current password | |
| Every cookie has passed its end, and there is no local storage | Nothing is asked of the site then |
| The server holds no session of this name | It was deleted while a monitor or a crawl used it |

**What no sign shows** is a site that answers at the same address with a page for strangers: its start page, or a form without a redirect. No rule can tell that page from the real one on every site. Its user can, with one thing that only a logged-in reader is shown:

- `wait_for` names an element: `"wait_for": ".account-menu"`. Without it the page fails, and is no content.
- A [required field](extraction.md#fields) does the same without Chromium.

**Read without a session,** a page that led to a login's path is given with a [warning](reading.md#warnings). Its reader may have wanted the login page, and webb cannot know that another was meant. The warning says where a session comes from.

## A session that is renewed

Sites give a new cookie before the old one ends, some at each answer. webb keeps what they change, or a monitor would end after the first cookie's days.

- What a page changed is kept once it was read: cookies set and cleared, and entries of local storage, by the session's hosts only. The file of a command is replaced as a whole.
- **Not of a page that failed as `session`, `refused` or `challenge`.** What a site gives a stranger would take the place of a login that is still good. After other failures it is kept, since the old cookie may have been used up. When a plain request is taken for a stranger's and [Chromium tries once more](reading.md#two-ways-to-read), it begins with the session as it was.
- **Pages read at the same time** each begin with the session as it is then, and change in it only what the site changed for them. The last to set a cookie counts. A crawl reads its start page alone, so what is renewed at the first visit is there for the others.
- A session that was written anew meanwhile keeps nothing from pages that began with the old one.
- When it cannot be kept, because it would be over 4 MB or the disk is full, the page carries a warning.

## In a crawl

A crawl with a session goes where a person who is logged in could, and follows links as they never would.

- **It does not log itself out.** Addresses that say `logout`, `sign-out` or the like in their path or query are not followed.
- Other links that do something when they are opened are the site's mistake, and webb cannot know them. `exclude_paths` leaves them out. An account that may only read is the better answer.

## It is a credential

Whoever has a session is its user, for the site. So:

- **On disk** it is in the server's [data directory](../architecture.md#storage), or in a file, that only webb's user can read. It is not encrypted. The key would have to lie next to it for a server that starts by itself. A copy of the data directory holds it.
- **No answer has it.** `GET /v1/sessions/work` says for which hosts it is, how many cookies and entries it holds, when it was made and renewed, and when it ends. No failure, warning, log or notification has a value or a cookie's name in it, and the kept original of a change is the page's body without its headers.
- **What was read with it** is kept and sent like any other page: in a crawl's results, a monitor's history, and the messages to its destinations.
- **A [language model](language-models.md#naming-a-model)** is given what such a page says where the same request or monitor asks it something, and the login never.
- **Deleted is gone,** by `DELETE` or by a new login in its place: from the database at once, and from its files within ten minutes.
- An [assistant](mcp.md) is not offered sessions. A page could talk it into reading, and passing on, what only its user may see. One that is given a server's monitors does see what those found, those with a session too.

**Who has the server's token** can read, as the session's user, every page of its hosts, and with [actions](actions.md) click there as that user. They can also delete a session or put another in its place. That is the power of the login itself, so a server should have an account that can do no more than it needs. They cannot take the session with them: no answer has it, it cannot be sent to a host its user did not name, and writing one replaces it whole, its hosts and its cookies together. When the token is changed, their access ends.

A site can still show a visitor's own cookie on one of its pages. webb does not search pages for it.

## Why this form

What comparable tools do, by their documentation in December 2026:

| Tool | A login comes from | It is kept as | Goes to | Renewed |
|---|---|---|---|---|
| [Playwright](https://playwright.dev/docs/auth) | a script that logs in | a file: cookies, local storage | where a browser sends it | by logging in again |
| [Firecrawl](https://docs.firecrawl.dev/features/interact) | its remote browser, by hand or by prompt | a profile with a name | where a browser sends it | when the browser is closed, unless it was opened for reading only; one at a time may write |
| [changedetection.io](https://changedetection.io/tutorial/website-content-change-detection-behind-logins-easy) | steps that log in on every check, or headers | the watch's options | | |
| [Crawl4AI](https://docs.crawl4ai.com/advanced/identity-based-crawling/) | a window, and a key pressed in the terminal | a browser's profile directory | where a browser sends it | by the browser |
| [curl](https://curl.se/docs/http-cookies.html) | `-b`, a file | `cookies.txt` | by the cookies' domains | `-c`, to a file |

- **A window for the person** is Crawl4AI's way, and the only one that works for each login there is.
- **Playwright's format,** because it holds both cookies and local storage as readable JSON, and other tools write it. A profile directory is the browser's, changes with its version, and cannot be used by a plain request.
- **Hosts that are named** are webb's own addition ([ADR 0010](../adr/0010-a-session-is-for-named-hosts.md)).
- **A name on the server, a file for the commands.** The commands keep nothing but this file, and a server's state is in one place. A directory that both write would need two processes to agree on it.

Left out:

- **IndexedDB and session storage.** Sites that log in with Firebase keep the login in IndexedDB, and cannot be read with a session so far. Playwright leaves both out as well, unless it is asked for the first.
- **Encryption with a password** that is typed at the start: a server has to start by itself after a power cut.
- **HTTP authentication and client certificates.** `Authorization` goes in the `headers`.
