# Reading a page

One page is read for an address and options, and gives formats, [values and entries](extraction.md), or a [failure](#failures). Commands, API requests, crawls and monitors all read this way.

## Two ways to read

| | A plain request | Chromium |
|---|---|---|
| Reads | what the server sent | the page after its scripts ran |
| Cost | milliseconds, little memory | seconds, about 200 MB |
| Enough for | files, feeds, pages without scripts | every page |

`auto`, the default, starts with a plain request. What follows depends on what comes back:

| The answer | Then |
|---|---|
| a page that holds scripts, or a [frame of its own](#frames) | it is read in Chromium too, [beside the request](#side-by-side), and the [fuller one](#the-fuller-answer) is given ([ADR 0009](../adr/0009-read-both-ways.md)) |
| a page with neither, or anything that is not a page | that is the answer |
| `refused`, `challenge`, `http_error` or `network` | Chromium tries once. If it fails too, the first failure is reported |
| nothing for 10 seconds, or a third of `timeout` when that is less | Chromium reads the page [beside the request](#a-host-that-is-slow-to-answer), and the first of the two that has it gives the answer |
| any other failure | that is the answer |

An option that needs Chromium ([`actions`](actions.md), `wait_for`, `wait`, `mobile`, `viewport`, a screenshot) skips the plain request, and so do `always` and a [session](sessions.md#what-a-session-is) that is kept in the browser's local storage. `never` does without Chromium, and so does `auto` where none is found, and for [what is asked for with POST](#forms-and-search-apis); a page that is empty until its scripts ran then carries a warning.

A [crawl](#what-a-crawl-learns) reads some of a site's pages plainly once it knows their kind. A [monitor](monitoring.md#without-chromium) reads a page both ways unless the server sends again what Chromium has shown to be all of it.

### The fuller answer

Chromium's is given, unless the plain one holds more of what was asked for. The first of these that tells them apart decides:

1. how many of the `fields` hold something, and of the values of a [`product`](products.md);
2. how many `entries` there are, when one has over a quarter more;
3. the text of the content, when the plain answer has over a quarter more.

So a value that both hold is given as Chromium shows it: until the scripts ran, a price can be a placeholder.

When Chromium fails, and the plain answer holds what was asked for, that is given with a warning. When the plain one does not, because the page is empty, no field matched, a required one is missing or a list has no entries, the answer is Chromium's, or its failure. Chromium has 30 seconds for a page of which there is a plain answer.

### Side by side

The site is asked for a page by Chromium only when the page needs it, but Chromium does not wait for that to be sure. A tab is opened when the request is sent, which takes about as long as an answer does. The page is asked for in it once the answer's first script has come, while the rest still arrives, or after the whole answer when that has a frame and no script. When it has neither, the tab is closed, and the site was asked once.

- **No tab is opened ahead** in a crawl or for a [monitor](monitoring.md), where nobody waits for the single page, for an address that ends as a file does (`/prices.json`), for a host whose last page needed no Chromium, and with a [session](sessions.md), which the plain answer may renew. This decides when the tab is opened and nothing else: the answer is the same.
- **A command that reads one page** begins to start the browser in the same way. For a page with scripts it is done 0.6 seconds sooner. For one without, the answer comes at the same moment, and the command ends 0.2 seconds after it, when the browser is closed again.
- **It costs no other page its place.** A tab is opened ahead only when a place is free at once, and while it waits, it gives its place to the first page that needs one. Its own page has a tab opened later then.
- **The two requests are 250 ms apart,** as [any two](#requests) to one host are.
- **A request that breaks off, or never ends,** after its first script had come, leaves Chromium's page as the answer.

### A host that is slow to answer

Some sites hold a request that is not a browser's, without a word, and refuse it after a minute or never. The page's time would be over by then, though the site shows the page to Chromium, which names itself as webb too. So Chromium does not wait for the end of a request that nothing comes of. The request is not given up either: a report that takes a server 20 seconds to make comes to whoever asks, and Chromium does not read what is no page.

### What a crawl learns

Reading every page of a site in Chromium takes a crawl most of its time, and many sites hold the same both ways. The pages of one site are of several kinds, though: the articles of a manual can be whole as they are sent, while the reference beside them is written by a script. Both can load the same scripts.

So a crawl notes what the pages are built of that were the same both ways, the text within 2 % and each value and entry: the scripts they load, the classes of their elements, and which elements stand empty. Numbers in a class are set aside, as in `postid-1234`. After five such pages, one that is built of nothing new is read plainly, but for one in ten. A page with anything else is read both ways. When it is the same, what it is built of is known from then on. When it is not, the next ones like it are read both ways too. When a page differs that has nothing new, nothing is known of the site any more, and it begins again.

Of 454 pages of eight sites, seven with documentation and one with news, each read both ways in December 2026, 34 differed, on five of the sites. What a crawl would have read plainly, by what it learns from, as the mean of 200 orders in which the pages could have come:

| Learns by | Read plainly | Of these, incomplete |
|---|---|---|
| the site as a whole | 342 | 21 |
| scripts, and what stands empty | 297 | 1 |
| scripts and classes | 224 | 0 |
| scripts, classes, and what stands empty | 215 | 0 |

A class that is new tells a page with a part of its own. A place that stands empty where others are filled tells one whose content is still to come, and which has no class that the full ones lack. The longer a crawl is, the less is new.

### A page that is sent in pieces

React, and what is built on it such as Next.js, can send a page before all of it is ready. What comes later stands hidden at the end, and a script puts it into its place, where "Loading…" was shown until then. In a plain answer the page is thus out of order and seems to be hidden in part. webb puts the pieces into their places itself, by the names React gives them (`S:1` for a piece, `B:1` or `P:1` for its place), before anything else is made of the page. `raw` stays as it was sent.

Of 109 pages of documentation, prices and news, read plainly in December 2026, 12 were sent in this way. Without this, three of them lacked an eighth, a quarter and half of their text, and the `main` of another was empty. With it, six held what Chromium shows to the letter, and four more within 1 %.

## Requests

- **Identity:** `User-Agent: Mozilla/5.0 (compatible; webb/<version>; +https://github.com/gotry-io/webb)`. In Chromium, `webb/<version>` follows the browser's own, whatever part of the page asks: a frame, a window it opens, a worker. `headers` in the options are sent to the scheme and host the page's address names, and not on to others after a redirect. In Chromium, they go with what the pages of this host ask of it. A page of another host, to which the first one led or that stands in a frame of it, asks there as anybody would. A [session](sessions.md#where-it-is-sent) goes to the hosts it names, and no others.
- **Spacing:** requests to one host start at least 250 ms apart. A crawl keeps its [`delay`, and the site's `Crawl-delay`](crawling.md#order-and-limits), between its pages. After `429` or `503` with `Retry-After`, the host is left alone until then, for at most 7 days, whether a plain request or Chromium was told so. A request that has the time waits for it; one that has not is `rate_limited` at once, with `retry_at`. One that is given up while it waits has no turn, and those behind it move up.
- **Retries:** a connection that failed before an answer came is tried once more, but for [a POST](#forms-and-search-apis), which the site may have acted on. An answer is never asked for again.
- **Limits:** 10 redirects, 32 MB of body, 60 seconds for the whole page unless `timeout` says otherwise, and [what is made of the page](#limits). In a crawl or a monitor, waiting for Chromium while it shows other pages is not part of it: a page is not slow because webb is busy. Whoever asks for one page over the API waits for the answer, so there it is. A `robots.txt` or a sitemap has 60 seconds too.
- **Addresses:** [ADR 0006](../adr/0006-addresses-it-may-reach.md).
- **Language:** `languages` sets `Accept-Language`, and in Chromium also the languages that a page's scripts are told. An `Accept-Language` among the `headers` changes the request alone, and a page that chooses by script goes by the browser's own.
- **Form:** HTML is asked for before anything else, as a browser does, and [Markdown that a site has beside it](#markdown-that-a-site-offers) only where `headers` say so.

### Proxies

`--proxy`, or `WEBB_PROXY` in the environment, is the way out for everything. Some pages need another one: a shop shows each country its own prices, and a site is closed to data centers but not to a line at home. The environment holds such a proxy under a name:

```bash
WEBB_PROXY_BERLIN='http://user:password@proxy.example.net:3128'
WEBB_PROXY_HOME='socks5://192.168.1.20:1080'
```

`"proxy": "berlin"` among a page's options has it read that way, once, in a crawl or by a monitor.

- **Everything the page needs goes through it,** in place of `--proxy`: its redirects, whatever it asks for in Chromium, and the `robots.txt` and the sitemaps of its crawl. Messages, and what a language model is asked, take the way of the server.
- **A request names a proxy and never holds its address.** Who may ask a server would otherwise choose where its traffic goes, and could have it reach into a network by a proxy that stands there. What a proxy's address holds is a secret, too: webb shows its name only.
- **A name that the environment does not hold** is an `invalid_request`, which lists those it does. A monitor whose proxy was taken away cannot read its page from then on, and says so. Its page is not read another way, which could show another price.
- **`direct` in the place of an address is no proxy.** Under a proxy for everything, some sites are better asked from where the server stands: those of its own country, or one closed to the proxy. `WEBB_PROXY_HERE=direct` lets a page ask for that with `"proxy": "here"`. It takes the variable, for whoever runs the server may have set a proxy so that nothing goes around it.
- **webb does not choose one.** A page is read by the proxy that its options name, the first time and each time after. With a [list of names](refusals.md#several-ways-out) it goes on to the next when it is refused.
- **The time between two requests to a host** is kept for each way it is asked by.
- **Sites tie a login to where it was made.** Log in by the proxy that the page is read by: `webb session login https://example.com/orders --proxy berlin`.
- **A proxy that does not answer, or does not let webb through,** is a failure `network` that names it.
- **A proxy that leads out in many places** keeps to one for each page where its login has [`{session}`](refusals.md#one-address-that-leads-out-in-many-places).
- **On the command line,** `--proxy` takes an address, a name, or several names with commas. With `webb monitor add`, they are names that the server knows.

What comparable tools do, by their documentation in December 2026: changedetection.io keeps its proxies in a file or its settings, and a watch or a group chooses one by name, or none. Crawl4AI and Zyte take an address in each request, and Crawl4AI also a list of them to rotate through when a page is refused. Firecrawl chooses among its own.

### Forms and search APIs

The answer to a form or a search API has no address of its own when it is asked for with POST. `body` holds what to send:

```json
{"url": "https://example.com/search", "body": "q=desk+lamp&sort=price"}
{"url": "https://api.example.com/search", "body": "{\"query\": \"desk lamp\"}"}
```

- **A request with a `body` is a POST,** and `"method": "POST"` sends one without. The body has up to 64 KB, and is sent as it is written.
- **What kind it is** is said for it: `application/json` when it is an object or a list of JSON, and else `application/x-www-form-urlencoded`, as a form sends it. A `Content-Type` in the `headers` goes before.
- **It is for what may be sent again and again.** A POST can also order, book, vote or write to somebody, and webb does not see the difference. It is sent with each reading: by a monitor at every check, once more before a change is told, and again after a failure or a restart. A search is made for that.
- **There is GET and POST, and no other method.** PUT, PATCH and DELETE are there to change something, and HEAD and OPTIONS bring no page.
- **When the answer leads elsewhere,** after 302 or 303, webb asks for that address with GET, as browsers do: many sites put the result of a form there. After 301, 307 and 308 the page itself has moved, and the same is sent to its new address. (Browsers ask with GET after a 301 as well, and show the form again.)
- **The body goes to the scheme and host that the address names,** as the `headers` do. A page that has moved to another is an `http_error` that says where it is now, and so is a 302 that changes nothing else, as from `http` to `https`.
- **A connection that failed is not tried again** by the same reading, since the site may have had the request.
- **It is read without Chromium,** which opens addresses. A page whose content its scripts build has a warning, or is `empty`. For such a one, open the form's page and send it there, with the [`actions`](actions.md) `fill` and `click`. An option that needs Chromium is refused beside a body.
- **In a crawl it is for `urls`,** each of which is sent the same. A site is read by its links, which are followed with GET.
- **A body can hold a key or a password.** It is treated as the values of headers are: no answer, message or log has it.

What comparable tools do, by their documentation in December 2026: changedetection.io sends GET, POST, PUT or DELETE with a body of up to 5,000 characters, without a browser. urlwatch takes a method and data, Zyte both for its requests without a browser only. Firecrawl's scrape has neither.

### Markdown that a site offers

Many sites with documentation give a page as Markdown to whoever sends `Accept: text/markdown`. Some hold it ready, for others the service that hosts them [makes it from the page](https://blog.cloudflare.com/markdown-for-agents/). webb asks for the page. Whoever wants the other text asks for it, and gets it as the site sends it:

```bash
webb scrape https://docs.example.com/install --headers "Accept: text/markdown"
```

`content_type` says which of the two came. Markdown has no elements to choose with `include`, no `title` beside it and no `links`, so a crawl finds its way by the sitemap only. [Values and entries](extraction.md#markdown) are taken from it by rules. A monitor that asks for it compares the whole page with the whole text on the day the site stops or begins to answer so.

**Why webb does not ask by itself:** what comes is another text, and not the page in another form. Asked in December 2026 were 35 sites that were likely to have it, each for one page in both forms. One no longer had the page, 4 sent HTML both times, and 30 sent Markdown. Beside webb's own from the same page's HTML, these 30 were:

| | Of 30 |
|---|---|
| Text for programs and AI agents that the page does not show: where an index is, how to search | 23 |
| Among them, orders to an agent: run a command, install something, send feedback, make its user an offer | 7 |
| Lacks more than 5% of the page's words | 10 |
| A text of its own, written for agents in the place of the page's | 2 |
| Tags and marks of the program that made the site, such as `<TabItem label="Basic">`, `[card]` or `{% step %}`, or tables in HTML | 16 |
| Front matter | 16 |
| No title but the one in the front matter | 5 |
| Links without their site, which lead nowhere once the text is elsewhere | 11 |
| Has examples that the page shows only after a click, such as the same command for another program | 5 |

- **What webb gives is what a reader of the page sees.** A site can tell a program that asks for Markdown something that it tells no person, and most do. That is their right, and nothing an answer should hold unless somebody asked for it. An [assistant](mcp.md) that is told by a page what to do is what webb's answers are made to guard against.
- **A page reads the same way each time.** Whether a site answers with Markdown changes with its settings and with the service that hosts it, and a monitor would tell that as a change of the whole page.
- **It is seldom better.** The words are mostly the same, and the text is longer by 13% in the median. It has the better of it in the last row alone, where an action that [goes through the tabs](actions.md#tabs-one-after-the-other) brings the example too.
- **It has no option of its own,** since the header is one already, and says to anybody who knows it what it does. Assistants have no `headers`. They can read the address that many such sites have for the text, which is the page's with `.md` behind it.

[Firecrawl](https://docs.firecrawl.dev/features/scrape) takes a `sourcePreference` for its Markdown, a list in which `markdown-direct` asks the site for its own.

## Chromium

- webb uses the Chromium or Chrome it finds on the machine, or the one named by `--browser-path`. `--browser-url` connects to [one running elsewhere](../install.md#a-browser-elsewhere), such as a container.
- An address is opened as it was given: Chrome's own changes of `http` to `https`, and its warning in place of a public site that does not speak it, are turned off.
- It is started for the first page that needs it, within the time that page has and in 30 seconds at most, and stopped after a minute without one. The very first start, and the first after an update, is only to learn the browser's own name: webb's is put behind it when the browser starts, since what a page opens beside itself is named by that. webb keeps the name in `~/.cache/webb`, on macOS in `~/Library/Caches/webb`, so that a command does not start the browser twice. Each page has a context of its own, without cookies from another. With a [session](sessions.md) it begins with that one's.
- What webb asks of a page is asked beside the page's scripts: it has the same document, and nothing of what they have put in the place of the browser's own functions.
- What a browser that webb started tells by itself of a page is in the page's words, such as an address it asks for or what it sends there. A text of it is cut after 64 KB, and what is over 256 KB even so is left out.
- The page's requests go through a proxy inside webb, its only way out. What Chrome would ask Google by itself, such as for updates, goes nowhere.
- No page starts another program. Chrome asks before it does, and nobody is there to answer. Only an address for a mail program (`mailto:`) it hands on at once, even when a script opens it, and a window of the user's mail program would come up. webb starts Chrome with such addresses blocked. A headless shell, which the image has, knows no other program: a page that leaves for one stays, and is read as it is.
- What is read is the page once it is [ready](#when-a-page-is-ready). Then the [`actions`](actions.md) are done, `wait_for` waits for a selector to match, and `wait` for a time to pass.
- A page that leads on by itself, by a script or a refresh, is read where it ends. When it ends nowhere, that is its failure and not a page: `address_not_allowed` for an address webb may not reach, `network` for one that cannot be opened or a page that is cut short, `browser` for `about:blank`, a mail (`mailto:`) in Chrome, or a page that a script made up under an address of its own (`blob:`). One that leaves for a download is read as it was.
- A page that fails on the way is the failure it is at once, whatever was being done. One whose scripts take everything out of it has 3 seconds to put something in its place; then it is `empty`.
- When the browser gives a page up, as it does when the machine is short of memory, the page fails with `browser` at once. A browser that has ended, or answers nothing when a page's time is over, is replaced: the next page is shown in a new one.
- A server [keeps the scripts and styles](#what-is-kept-of-a-page) of pages for the next ones, as far as their sites allow.
- Images, fonts and media are loaded only for a screenshot, for which the page is also made to [hold still](screenshots.md#a-picture-that-holds-still).
- Two pages are open at a time, or as many as `--browser-pages` says. On a server others wait in two lines: the pages that somebody waits for (`POST /v1/scrape`, and an assistant's), and those of crawls and monitors. While both wait, every other place goes to each, so that neither waits for the whole of the other.

### What is kept of a page

Each page begins with nothing in Chromium, so a server that reads the same sites again and again would load the same scripts each time. Of 42 pages that a server watches, each of another site, scripts were 76 % and styles 6 % of all that came (January 2027). So a server keeps both in its data directory, in `scripts`, and gives them to the next page that asks for them. A command, which reads and ends, keeps nothing.

What a site says of a script decides, by the rules for a browser's own cache ([RFC 9111](https://www.rfc-editor.org/rfc/rfc9111)):

| The site says | The next page |
|---|---|
| It may be used for 30 days or more, or it never changes (`immutable`): a new one has another address | has it from webb, for 7 days at most |
| Less, or nothing, and a mark of this version (`ETag`, `Last-Modified`) | has the site asked whether it is still the same. When it is, the site sends a line in place of the script |
| Less, or nothing, and no mark; `no-store`; `private`; a cookie that comes with it; that it differs by something webb does not see (`Vary`) | loads it |

- **A page is the same with it.** 30 days are where sites stop to speak of a script that may change. One that is allowed for a day is asked about each time, since a page that was changed meanwhile would be shown with the script of the day before.
- **What was kept cannot make news.** The [second reading](monitoring.md#a-check) of a change, by which it is confirmed, has everything from the sites. And when a page does not hold what was asked for, the scripts that it was given are forgotten, so that the next reading has them anew.
- **Each site has its own.** A script is given to pages of the same scheme and host as the one that it was loaded for, by the same way out, in the same languages and for the same kind of window. So no page finds out what another site's pages load.
- **Not for what is a user's own:** nothing is kept or given in a page with a [session](sessions.md), with `insecure`, or for a request that goes with the user's `headers`.
- **It is given as it came.** One whose text Chromium hands over with another number of bytes than came, as with a mark at its beginning or in another encoding, is not kept. A file that was damaged is known by its sum and forgotten.
- **Up to 500 MB,** compressed. When there is more, what was not used for the longest time goes. A script over 16 MB is not kept. The files can be deleted at any time, and [a copy](cli.md#a-copy-of-its-data) of the data is without them.
- **Data is not kept,** whatever a site allows: it is what a page is read for. A script that the page asks for as data and runs itself, as pages do that are put together from several applications, is one where its address ends in `.js` or `.css` and the site says that it is. What a worker or the frame of another site loads is not kept.

How others do it (January 2027): Firecrawl's service for pages opens a context for each and keeps nothing of it. Playwright turns Chromium's own cache off as soon as requests are looked at, as webb does to leave images out, so a cache has to stand where that is done. Nothing about it is in the documentation of changedetection.io. A profile shared between pages would bring a cache by itself, and with it the cookies and the storage of one page to another.

### Keeping hosts out

Part of what a page's scripts do is not for who reads it: they measure visits, show advertisements, record errors, offer a chat. `block` keeps the hosts that this comes from out of the page:

```json
{"url": "https://example.com/pricing", "block": ["trackers", "widgets.example.net"]}
```

- **A host** is kept out with those below it: `example.net` with `cdn.example.net`.
- **`trackers`** is a list that webb brings: some 70 hosts of services for measuring, advertisements, error reports and chats. Nothing that a page says comes from them.
- **A list of your own** has a name in the environment, as a [proxy](#proxies) has: with `WEBB_BLOCK_ADS=/etc/webb/ads.txt`, `"block": ["ads"]` keeps out what the file names. It is a list for advertisement blockers, a hosts file, or one with a host in each line. webb reads it when a page first asks for it, and again once it has changed.
- **From a list for advertisement blockers** webb takes the rules about whole hosts (`||ads.example.com^`, also with `$third-party`) and the exceptions to them (`@@||…^`). Others are passed over: those for a part of an address, for one kind of file, for one site, and those that hide elements.
- **The page's own site is not kept out by a list,** which is about what a page has from others. A host named by itself is, unless it is the page's own, or above it: that is an `invalid_request`.
- **Nothing in the page gets around it.** The page's only way out is webb's own proxy, which does not connect to such a host: not for a script or a frame, nor for a worker or a WebSocket.
- **What was kept out is said.** `blocked` in the answer lists the hosts that the page asked for, up to 100. An address that leads to one is a failure that names the option.
- **It is for Chromium.** A plain request asks for the page alone.
- **For a [monitor](monitoring.md)** it is another way to ask for the page, as another proxy is: when it is set or taken away, the page is read as if for the first time.

It is off unless somebody asks for it. In December 2026, 118 public pages were read without `trackers`, with it, and again without. 76 of them asked for a host in it, and took a tenth less time with it. None lost anything of its content: what differed was a clock, a choice made at random, and on two pages the notice about cookies, which came with a tag manager or in its place. So it spares something and not much, since most of a page's work is that of the site's own scripts, which also write its text. And no list can promise that a site will not bring a part of its text by one of these hosts one day.

What comparable tools do, by their documentation in December 2026: Firecrawl's `blockAds` keeps out advertisements and cookie popups, and is on. Crawl4AI's `avoid_ads` keeps out some well-known hosts, and Lightpanda reads lists for advertisement blockers that its user names; both are off. The best-known lists are not in webb: they are long, need somebody who keeps them, and have licenses of their own ([EasyList](https://easylist.to/pages/licence.html) GPL 3 or CC BY-SA 3).

### When a page is ready

A page is ready when its document is complete, its requests have been quiet for 500 ms and its scripts are at rest, for at most 10 seconds. Scripts that came last can be at work for seconds without a request, while they build the page.

Only requests count that can add to what is read:

| Counts | Does not |
|---|---|
| documents, scripts, styles and data that the page or a [frame of its own](#frames) asks for | images, fonts and media, and what the frames of other sites ask for |
| what goes to the page's sites, and what their scripts ask of anybody. The page's sites are its own and those from which its HTML loads scripts or styles | what a script of somebody else's asks of somebody else: a tag manager's measuring, advertisements, chats |
| | data that the page asks for with low priority: what a visitor may want next |
| | what has the lowest priority: a style for print, and the script of a worker, whose end Chromium tells nobody |
| a request while it brings something | one that brought nothing for 4 seconds, such as one a page keeps open to be told news, or that was answered with an error |

There are two exceptions. A page that shows under 200 letters without what does not count waits for that too, since a script of somebody else's may write it: a shop's catalog, a status page. When such a page is still brought a script, data or a frame's page after the 10 seconds, it gets up to 30, since it would be read without its content: an application's script of 2.5 MB took a server 4 to 10 seconds on a slow line (December 2026). And for a screenshot, or after an [action](actions.md), everything counts, images and fonts and the frames of other sites included in a screenshot.

**A page whose parts did not come is not an empty one.** A script, data or a frame's page may fail: the connection breaks, no answer comes, or the server says 429 or a status from 500 on. When the page then holds nothing of what was asked for, the failure is `network` and names the hosts, each with what became of it. So it is when an action does not find its element and a part has failed; one that may still come is no reason, since [an action waits](actions.md#an-element-that-is-ready) by itself. The page is then [read again soon](monitoring.md#after-a-failure-that-may-pass) in a monitor, and by the [next way out](refusals.md#several-ways-out) where there is one. A page that holds nothing while all came and its scripts were still at work after the 10 seconds is a `timeout`. A page that shows hardly any text has a [warning](#warnings). Hosts that only measure, advertise or chat, those of [`trackers`](#keeping-hosts-out), are not named, and neither is what the page itself forbids.

This was chosen by a recording of 115 pages of documentation, prices, shops and news in December 2026, each watched for 5 seconds longer than it was waited for. Their text was there 2.8 seconds (median) before every request had ended.

| What is waited for | Median | Mean | One in ten takes over | Pages that lose text |
|---|---|---|---|---|
| every request for documents, scripts, styles and data | 4.7 s | 5.1 s | 10.2 s | |
| the same without low priority and without other sites' own | 3.1 s | 4.1 s | 8.4 s | none but widgets: a chat, a banner that asks for consent, an advertisement |
| no request | 1.3 s | 1.6 s | 2.8 s | 48 |

A [monitor](monitoring.md) waits by the same rule, though it compares a page with itself. Of 92 pages of prices, news, projects and shops that it watched, each read three times by each rule in turns, 18 differed from themselves by this one, and 19 by the one that waits for every request. No page showed the same three times by each of them and yet something else by the other. What differed was the sites' own: rankings, clocks, and versions of a page that take turns.

Quiet for 200 or 300 ms in place of 500 lost text on three pages.

A page is waited for longer than its text needs: in 264 recordings of 252 pages by 1.2 seconds (median), and by over 4 for one in ten. Such a page asks for one thing after the other that shows nothing, each from another host: settings for consent, experiments, measuring, a video player. Nothing in a request tells it from one that brings the content, and these rules were tried and left out:

| A page is also taken | Mean of 3.7 s becomes | What it loses |
|---|---|---|
| once its text stood still for 4 seconds, whatever it asks for | 3.5 s | all prices of a page whose scripts put it in the place of another one, on which nothing had changed for 7 seconds |
| once its text stood still for 7 seconds | 3.7 s | nothing |
| without data from other sites, once its text stood still for 2 seconds | 3.5 s | all results of a search for packages, and the whole description of an API: each came from another company's service, 3 seconds after the page's frame |

What comparable tools do, by their documentation in December 2026: Playwright has the 500 ms without any request too, as `networkidle`, and discourages it: whoever tests a page is to wait for what it should hold. A reader does not know that. Crawl4AI takes a page when its document is complete, and Firecrawl after a time of its own choosing; whoever misses something names a selector or a time to wait. Jina Reader waits, when asked for content, until what affects it has come and half a second was quiet.

## Main content

Unless `content` is `all`, the Markdown, the HTML and the links are those of the page without its frame:

1. the page's `main` element, or `role="main"`;
2. else its one `article`;
3. else the body without `header`, `footer`, `aside` and the elements with the roles banner, contentinfo, complementary and search, unless they belong to an article or a section.

The first two count when they hold text, and at least a quarter of what the third would give: some pages mark a corner of themselves as `main`. `include` takes the elements its [selectors](extraction.md#selectors) match instead, as they are, and `exclude` leaves elements out of either.

A [consent banner](consent.md) is in none of it, nor in `"content": "all"`.

The rules read what the page itself declares, in its elements, their roles and the addresses of its links, and one of them counts how much of a text is in links. They rate no text, look for no words of a language and know no site, so the same page gives the same answer, and a surprising one can be explained.

### The title

Many pages have their title above their `main`. When what was chosen holds no `h1`, the `h1` elsewhere on the page with which the page's `<title>` begins is put in front of it. A site's name does not: it stands at the end of a `<title>`.

### What stands within it

A page's `main` holds more than its content. Left out of it, in each case above, is:

| | Because |
|---|---|
| Navigation: `nav` and its role, with the heading that names it in `aria-labelledby`, or that stands before it and is only heard (`sr-only`, `visually-hidden`) | it leads to other pages |
| What opens over the page: `dialog`, the roles `dialog`, `alertdialog` and `menu`, `popover`, and a tooltip that is the name of a control or is hidden from assistive technology | nobody sees it before something is pressed or pointed at |
| What has the attribute `hidden` | nobody sees it, such as a message for a form that was sent |
| What Chromium does not show and shows elsewhere, [the same for another window](#the-same-for-another-window) | it is said already |
| The list of the page's other languages: the element around links that name a language each in `hreflang`, which holds nothing else but links, labels and buttons | it is the same page once more |
| A link that opens the page's own source for editing, by its address (`action=edit` with the page's name, or `/edit/` before the name of a file), when it stands in a heading or in a block of its own | it is for the page's authors. One within a sentence stays, and so does one to a page that a wiki is still to have |
| The buttons to share the page: links that each hand its address to another site in their query, where there are several and they stand on lines without anything else. `?share=` on the page's own address is one too | they are for a reader in a browser, and their addresses are longer than the paragraphs beside them |
| The [lists around an article](#around-an-article), and those [before the title](#before-the-title) | they lead to other pages, and change while the article stays |
| On a page without a `main`, the links before everything else that lead further down on it | they skip a menu that is not there |

Losing content is worse than keeping some of the frame. So each rule has its limits:

- **What opens in its place is content:** a tab, an answer below its question. A `hidden` element stays when it is a `tabpanel` or `until-found`, when a control (`aria-controls`, `data-target`) or a link of the page names it, or when it follows an element with `aria-expanded`. One hidden by a style stays too, since that alone does not tell an answer from a message.
- **A link to share the page is one that a button could be.** One with a sentence to be passed on is text, and one that also names a page of another site is a way to a shop, which learns where its readers come from.
- **None but that for navigation takes most of a page.** When what a rule would leave out is more than nine tenths of the text, the rule is not for this page: one that its scripts are to show is hidden whole, and an index of translations is a list of languages.
- **What only words tell is kept,** such as "Was this page helpful?" or the comments below an article. So is an `aside` within the content: it is a note as often as an advertisement. `exclude` is for those.

### Around an article

"Most read", "More on this topic", a menu without a `nav`: around a news story or a post stand lists that often hold more words than it does. They cost a language model its attention, and a monitor of the story reports them every hour.

No page says which of its lists these are. But most say that they are an article, for search engines and for the previews in messengers, and where one does, a list of links beside its text is about other pages. So the rule is for pages that **say that they are an article and when it was published**: with `og:type`, or a type of [schema.org](https://schema.org/Article) in JSON-LD, and one of the names there are for the date. Front pages, categories and topics often call themselves articles by mistake; they have no such date.

On such a page:

- **The text** is the smallest element that holds more than half of all letters that are in no link.
- **A list** is an element with three links or more to other pages of the same site, in which these make up more than half of the letters, and at least 100 of them. Links to files count for no list, since they may be what the article is about, and neither do links to other sites, which may be its sources.
- **The lists after the text and before the title are left out.**

And its limits:

- **What stands between the title and the text stays:** who wrote it, when, and when it was last changed. Where no heading is the title, all that is before the text stays.
- **What is in the text stays,** whatever it links to: a list of sources, or the ten posts that a post recommends.
- **A list that is longer than the text stays:** the page may be there for it.
- **The entries of a list stay or go together.** Where three elements side by side have links, none is taken apart: a title would go, and the sentence below it stay.
- **Tags and small lists stay,** those of fewer than 100 letters. They cost little, and tell what the article is about.

### Before the title

Manuals and reference pages are seldom marked as articles, and some have the menu of the whole manual in plain elements before their text: at one cloud provider 128,000 of a page's 134,000 characters. So on any page but the first one of a site, the lists that stand before its title are left out, by the same measure and however long they are. **The title** is the first `h1` whose words stand in the page's `<title>`, next to one another: "Billing" in "Example Cloud: Manual - Billing". One with which the `<title>` begins comes first, since the site's name can be a heading too. Without such a heading all stays, and so does whatever comes after it: an index is a title and a list of links.

Of 343 public pages in December 2026, 9 became shorter by it, and none lost anything but menus.

### Compared

In December 2026, from their documentation:

| | How it finds the content |
|---|---|
| Mozilla Readability, and Jina Reader with it | scores the elements by their text, commas, links and class names; fails or falls back when nothing scores enough |
| trafilatura | its own rules, then two other algorithms when they find little; one can favor precision or recall |
| Defuddle | removes what matches lists of selectors and of parts of class names, what is hidden, and what scores low |
| Firecrawl | leaves out headers, navigation, footers and the like; more on request, by a language model |
| Turndown, Pandoc | do not: they convert what they are given |

And measured on the 181 pages of a [public benchmark](https://github.com/scrapinghub/article-extraction-benchmark), all of them articles. Precision is how much of what a program gives is in the article's body, recall how much of the body it gives:

| | Precision | Recall |
|---|---|---|
| webb | 0.730 | 0.993 |
| Firecrawl, by the list of selectors in its source | 0.696 | 0.982 |
| Mozilla Readability | 0.914 | 0.982 |
| trafilatura | 0.938 | 0.978 |
| html-text, which gives all of the text | 0.500 | 0.994 |

Part of what webb gives beyond the body is wanted: the title, the author and the date, the captions of pictures and the comments are no part of the body for the benchmark. The rest is what only words tell.

Scores and lists of names find more of the frame on the pages they were made with. They also drop a short paragraph or a table now and then, and whoever watches a page would be told of a change when a score moves over its bound.

## Frames

A page can show other pages within it, in an `iframe` or, on old sites, in a `frame` each: a video, a map, a table of prices, a player. Advertisements, consent dialogs and what counts visitors stand in frames too. In the place of each, webb writes:

| A frame | In its place |
|---|---|
| that is the page's own: from the same scheme, host and port, or written out in the page (`srcdoc`) | What it holds, as if it stood in the page |
| of another site, or that shows another page of the site as a whole | A link to it, on a line of its own. Its text is what the frame calls itself (`title`, `aria-label`), or else its host |
| that nobody sees, or that is none of the content | Nothing |

- **The last are** frames that hide themselves or are under 10 pixels wide or high; those that stand over the page and do not scroll with it, as [consent banners](consent.md) do that nothing else tells; those that declare themselves decoration (`role="presentation"`, `aria-hidden`) or stand in a form, such as captchas and fields for a card; those of another site in exactly one of the [sizes for advertisements](https://www.iab.com/newadportfolio/); and those without an address, which scripts fill: they mostly hold advertisements. A form around most of a page is no form for this.
- **Another page of the site as a whole** is known by its navigation: at least half of the links in it stand in the page's own navigation too. A course that shows how frames work by the site's start page would else hold that one with all its menus. A table or a form that is made for the frame has no such navigation, and one to turn its own pages leads elsewhere. With `"content": "all"`, or when `include` names something, such a page is as any other of the page's own.
- **A frame in a hidden part of the page,** such as a tab that is not open, stays when it has a name, as the text beside it does. One beside the page does not, where captchas keep theirs until they are wanted.
- **What a frame of another site shows is not read.** The link says that there is something, and is the address to read it by: `webb scrape`, or a monitor of its own. A page that holds nothing beside such a frame is `empty`, and the failure names the address.
- **The page's own frames are filled by Chromium.** A plain request brings the page without them, so in `auto` a page that has one is read in Chromium too, even without scripts. With `never`, they are links.
- **To the options, a frame is an element** that holds what stands in its place: `"exclude": ["iframe"]` leaves all of them out, `"include": ["iframe[title='Prices']"]` takes one, and a [rule](extraction.md) for `.price` finds one in the page's own frames as well. The [main content](#main-content) is looked for in the page and not in its frames.
- **Its links are the page's,** in `links` and for a [crawl](crawling.md), and so is the link in the place of a frame.
- **`raw`** has the page's own frames in it, as Chromium rendered them: each `iframe` holds its page in `srcdoc`, and one that nobody sees is `hidden`. A browser shows such a file as the page was.
- **Bounds:** the first 50 of a page's own frames are filled, up to three in one another, as far as the page stays below the [limit](#limits) for HTML. The others are links, and so is one that could not be loaded. Whether a frame can be seen is looked at for the first 1,000.

What was decided, after reading 58 public pages with and without it in December 2026:

- **Without an option.** Ten of the pages had a frame worth something: a video, examples of code, a table of markets, the login of a site, a player, a manual that is all frames. On the other 48 nothing changed, though many of them hold frames. The most links in place of frames were 21, for the examples in an article.
- **A page of the site by its navigation.** Nine more pages held 37 frames of their own. The one that showed another page of the site shared 158 of the 160 links of its navigation, and none of the others shared any: examples of buttons and whole layouts in the manuals of design systems, and the parts of a manual that is all frames.
- **Not the text of other sites' frames.** It is not the page's, it often is a player's buttons, and Chromium runs each in a process of its own, whose end the page is not told: waiting for them made some pages take seconds longer.
- **No list of addresses** to know an advertisement by. It would never be complete, and somebody would have to keep it.
- **A link has the whole address,** since some hold in their query which video or map it is. A part of it that is another one each time is no change to a [monitor](monitoring.md#what-does-not-count): its two readings disagree about it.

Compared, from their documentation: Firecrawl puts the content of frames into the page and leaves out those for advertisements, captchas and the like by itself; `includeFrames` has all of them or none. Crawl4AI does so with `process_iframes`, and Zyte with `includeIframes`, both off by default. Without them, neither says that a page had any.

## Formats

| Format | Contents |
|---|---|
| `markdown` | The content as GitHub-flavored Markdown, with absolute links |
| `html` | The content as HTML, without scripts and styles, with absolute links |
| `raw` | The page as it was sent, or as Chromium rendered it with [its own frames](#frames) |
| `links` | The addresses the content links to, each once and in order, with [what the link says](#links): `{"url": "https://example.com/pro", "text": "Pro"}` |
| `screenshot` | A PNG of the window, of the whole page with `full_page`, or of the elements in `include` ([screenshots.md](screenshots.md#taking-one)) |

[How Markdown is written](#markdown) is said below. A response that is Markdown or plain text is its own Markdown. JSON and XML become a fenced block, as they are served, but that JSON is written in lines where [lines are chosen](#lines). So does any other text, such as YAML or a script: that it is one is seen in its bytes, whatever type the server names. A monitor [writes JSON in lines](monitoring.md#json) and [the tables of a Markdown file in rows](monitoring.md#tables-in-html). Documents, e-books, CSV files and feeds become pages ([documents.md](documents.md)). Any other file is `unsupported_type`, and a monitor [compares it](monitoring.md#files) by its checksum.

With them comes [what the page says about itself](api.md#reading-a-page): its title, description, language, author, the site's name, an image. When it was `published` and `modified` is given as the page writes it, in Open Graph, in JSON-LD or under one of the names libraries and news sites use.

A link that leads nowhere else is none, in each format: one to the place where it stands, such as the text of a heading, one to the page as it is, and one to a script. Its text stays. One that is only a sign goes, as do the `¶` at a heading and the `↑` that leads from a note back to where it is mentioned.

### Markdown

The Markdown says what a reader of the page sees, as a person would write it down. What stands on a line of its own in the page does so in it, such as the title of a `details` or of a group of fields. Most elements have a form of their own. For the others:

| On the page | In the Markdown |
|---|---|
| A block of code | A fence with the language that the block or an element around it alone names, in `data-lang` or in the class names that highlighters use (`language-go`, `highlight-source-shell`, `brush: js`). Its lines are those seen, also when each is an element. The buttons beside it, such as one that copies it, are left out, and so are the numbers of its lines and a label that repeats the language |
| A text area (`textarea`) that holds something | A block of code, in the `html` too: pages show files in one, and examples to try. The copy of it in color beside it is left out. So is one that can be written in and that [nobody sees](#text-areas) |
| A formula in MathML | TeX, as `$…$`, or `$$…$$` on lines of its own: what the page gives with it (`annotation`, `alttext`), else made from the MathML. A `$`, `<` or `](` in it is written so that it means the same in TeX and neither ends the formula nor begins a tag or a link. The picture of it for the eye (`aria-hidden`) is left out |
| A link around several blocks, such as a card with a picture, a title and a price | The link on its heading, else on the first of its lines that has words; the others stand below it |
| A link that holds nothing and is spread over a card by the page's style | The link on the words of the card that name it (`aria-label`, `title`). In the `html` and the `links` too, which would not have it otherwise: front pages of newspapers lead to every story so |
| An `a` without an address | What is in it, as if it were not there: a heading stays one |
| Links, buttons and labels that touch, and words that are only heard (`sr-only`, `visually-hidden`) | A space between them: the page has the distance in its style. Not between words in a script without spaces, such as Chinese. Chromium shows [which others stand apart](#texts-that-stand-apart) |
| An image that says it adds nothing (`alt=""`) and is smaller than 64 pixels, or gives no size and stands in a line with words; one without a word about it that is hidden from assistive technology; one a pixel wide or high | Nothing. It is in the `html`. A larger one, and one that stands alone or in a `figure`, stays, since many pages leave out what they should say of it |
| Something said twice, once to be seen (`aria-hidden`) and once to be heard beside it: `1h` and "1 hour ago", or a price in pieces and as a whole; a `title` that repeats the text of its link or image | It once, in the words that are heard: a clock is known by "1 hour ago", and not by `1h`. What is seen stays when it says a word or a number that the other does not, and when it holds a link |
| A quotation in a line (`q`) | It in “ ”, or in ‘ ’ within another: a browser shows the marks, and the page's text has none |
| Numbers that are raised or lowered | The characters for them, as in x², 10⁻³ and H₂O, also where they are a link, as the mark of a note is: 40.5¹. As plain digits, 10⁶ would be 106, and 40.5 with a note 40.51 |
| A table | [A table](#tables), without the columns and the rows that hold nothing in any cell. One that says it is for presentation, holds a table or a displayed formula, or has one column then, lays out the page: its cells become blocks |
| A numbered list | The numbers that the page shows: `start`, `reversed` and an item's own `value` count, since a text says "see step 7" |
| Terms and what is said of each (`dl`), such as the data of a product | Lines of one paragraph for a term and what follows it, and an empty line before the next term: "Colors", "red" and "blue" as three paragraphs do not say which of them is the name. What is longer than a paragraph stands below the term |
| Lines on which nothing is seen, such as a paragraph with a no-break space in it that an editor wrote for the distance | One empty line. In a block of code each line stays |
| Where a [page of a PDF](documents.md#its-pages) begins | A comment with its number, `<!-- page 12 -->` |
| A character that Markdown has for a sign, such as `*`, `_`, `[` or `<` | Itself, with a backslash [where it would be one](#signs-in-a-text) |

[Images](#images), [tables](#tables) and [strong and emphasized texts](#emphasis) have a section of their own below.

Formulas are written with dollar signs because GitHub, notebooks and most programs that show Markdown read them so, and language models write them so.

#### Who writes it

The library brings a page into order, with its spaces and with elements that are nested as they should not be, and goes through it. What it would write is right for a page made for it. On those of the web it moved the rows of a table, numbered a list from 01 and escaped every `_`, so webb writes these itself: headings, lists, quotations, code, tables, links, images and the signs in a text. It is the library's own way to do so, by a function for each element, and a budget goes with it: the library alone knows no limit for what a page makes it write.

### Emphasis

Strong, emphasized and struck texts are written with `**`, `*` and `~~`. In a page they are elements, which may be around anything. In Markdown they are signs in a line, which mean something only beside certain characters: a program shows the stars of `**Note:**now`, and nothing is strong. So webb looks at a line as a whole and puts the signs where they count.

- **What is seen as one has its signs once,** however many elements it is made of: `**Related: [A lamp](/lamp)**`, and not `**Related:** [**A lamp**](/lamp)`. A link that has a format by itself has the signs in its text.
- **Spaces at the ends stand outside,** and so do images. The same holds for the spaces at the ends of a link and of `code`.
- **A sign between a letter and punctuation** goes to the other side of that one character: `**Note**:now`. Where that does not help, the text stands without signs, since its words matter more than its form.
- **Formats that overlap** are closed and opened again, so that each ends within the other.

### Signs in a text

`snake_case`, "5*", "[1]" and "~40" are texts, and Markdown knows `_`, `*`, `[` and `~` as signs. A backslash makes a sign a character again, and is read by everyone who does not look at the text through a program that shows Markdown: a language model, a search, a person in a terminal, a comparison. So one stands where a program would take the character for a sign, and nowhere else. A backslash that is missing changes what the text says; one too many makes a name another name.

What a character means is decided by what stands around it, often far behind it. So webb looks once the text is written, at a paragraph, a heading or a row of a table as a whole:

- **`*`, `_`, `~` and backticks** are escaped when they could begin something and another of the kind behind them could end it. A lone star stays as it is, and so does every `_` within a word.
- **`[`** is escaped when a `](` follows, or a `]:` in the same line at whose beginning it stands.
- **What only counts at the beginning of a line,** such as `#`, `-`, `1.` or `|`, is escaped there and nowhere else, and `|` in the rows of a table.
- **`<`** is escaped before what would be a tag, `&` before what would be a character by its name, as in a manual's `&amp;`, and `!` before a link.
- **A backslash** is escaped before a character that it would escape, so `C:\new` stays.

Of 548 pages 183 are written with fewer of them than when every character of the kind is escaped that could be a sign somewhere: 50 `_` in place of 961.

### Tables

A table is read by its rows and columns, by a person and by a program, so each value has to stand in its own.

- **The first row is the head where it has the names of the columns:** in the `thead`, or when its cells are all `th`, but for the first one above the names of the rows. Where `th` begins each row, as in the data of a product, the first one is a row as any other. A program would take "Weight" and "2 kg" for the names of what stands below them. Markdown has no table without a head, and an empty one says that there is none.
- **Rows stand in the order in which they are seen:** the head first, and the `tfoot` last, wherever the HTML has them. What the table is called (`caption`) stands above it.
- **A cell over several rows** has its text in each of them, as it holds for each. So a row says by itself which model its price is of, to whoever has a part of the table: a language model, or the reader of a [change](monitoring.md#the-difference). An empty cell there would look like one that says nothing.
- **A cell over several columns** has its text once, in the first of them. The others are empty, so that all that follows stands in its own column.
- **A cell is one line.** Its paragraphs and items are parted by `<br />`. A `|` in it is written `\|`, in code as well, since programs tell the cells apart before they look at anything else.

[Docling](https://github.com/docling-project/docling/issues/3830) (2.113, July 2026) writes a cell into each row it spans by design, for programs that read a text in parts, and [pandas](https://pandas.pydata.org/docs/whatsnew/v0.24.0.html) copies it when it reads one. Of 888 pages 60 are longer by it, most of them by some percent. Two price lists whose cells hold paragraphs are two and three times as long.

### Images

An image is written with its address and with the words that stand for it, its `alt`. One page in ten says one of them in a way of its own:

- **Where it is.** Many pages load an image once it is looked at. Until then they hold its address in `data-src`, `data-lazy-src`, `data-original` or `data-lazy`, or those of several sizes in `data-srcset` or `data-lazy-srcset`, and `src` is empty or names a grey square that stands in for every image. So these come first, when what they hold is an address. Then comes `src`, then the largest in `srcset`, then that in the `picture` around it. What is found is the image's `src` in the `html` and for [rules](extraction.md#fields) too.
- **Nowhere yet,** when a script is to say it. Then the image is what HTML says it is without one: the words of its `alt`.
- **An `alt` that names the image's own file** was written by a program. It is left out, as it says no more than the address.
- **Without a word about it, an image is shown once.** The second one with the same address is the grey square again, the sign of a video or a face beside each comment. In a cell of a table it stays, where it is a value, and where it is all there is of a link.
- **A drawing that has a name** and shows no text is written as its name, in the `html` and the `links` too: a row of stars says "4.5 out of 5 stars" (`role="img"` with an `aria-label`), and the hook in a cell "Yes" (an `svg` that is all the cell holds). Without them a review has no rating, and a list of what a product can do no answers.
- **A chart is written as its name too:** an `svg` with words of its own. Its name says what is drawn, often with each figure ("Speed: A 1.2 s, B 0.9 s"), while its words are the numbers of an axis, which say nothing without the drawing and are left out. The names of other `svg` are left out. They are those of icons: "Flame", "Chevron", "External link". So is what a program calls an icon, such as `arrow-right`, and what is on a button.
- **What says its own name over and over** says it once. A number that rolls into its place, or a link whose words change place under the mouse, holds two copies of them, and its `aria-label` is what a reader sees: `0.195`, not `0.1950.195`.
- **Words that a line of the page says as well,** such as the title of a story below its picture, are left out where an image is written [without its address](#addresses-in-the-markdown), if they are 20 bytes long or longer. What is shorter, such as "Yes", means something in each place.

### Addresses in the Markdown

An address is written as the page has it, in full, and is the one that [`links`](#links) gives. Its query is left alone, since an address that is signed, or hands over another one, may lead somewhere only as it is. What would end it in Markdown is encoded as in any address: spaces, `<`, `>`, `[`, `]`, `\`, the `|` between the cells of a table, and `(` and `)`, since many programs take the first `)` for its end.

Of what a page's Markdown costs a language model, more than a third is addresses in the middle: where links lead, and where images are. `addresses` says which of them the Markdown has. **Every word stays.** What a link says and what an image shows, by its `alt`, stand in the text without the address, unless [a line of the page](#images) says the same:

| `addresses` | A link | An image |
|---|---|---|
| `"all"`, the default | `[Pricing](https://example.com/pricing)` | `![A lamp](https://example.com/lamp.png)` |
| `"links"` | `[Pricing](https://example.com/pricing)` | A lamp |
| `"none"` | Pricing | A lamp |

- **`"links"` is for a reader that cannot look at a picture,** and goes on from page to page. It is what [assistants get](mcp.md#tools) unless they ask for something else.
- **`"none"` is for a text that is read once:** a question to a [model](language-models.md#a-page-once), a summary, a search index. With `formats` of `markdown` and `links`, each address is given once, beside the text.
- **It is for the Markdown that webb writes,** as `inline_images` is. The `html`, the `links`, [values](extraction.md) and what a crawl follows are as they would be without. A response that is Markdown or plain text by itself is given as it is.
- **An image that is a link** and has no word about it leaves nothing in the Markdown. Neither does one whose data the page itself holds, which is why `inline_images` stands with `"all"` only.
- **In a monitor** an address that changes under the same words is then no change: a picture that is served from another place each time, or a link with a number that counts.

What they cost, measured on 33 pages in December 2026: news, manuals, shops, articles, lists, forums and code, their Markdown counted in tokens (`o200k_base`):

| Without | Median | Mean | Most |
|---|---|---|---|
| Any address (`"none"`) | 41% | 43% | 77%, a list in an encyclopedia |
| The addresses of images (`"links"`) | 1% | 8% | 53%, a company's front page |
| Links and images with their words | 42% | 45% | |
| The part of an address that names its own site | 6% | 8% | |
| Links to places in the same page | 0% | 3% | 25% |
| The titles of links | 0% | 2% | |

Prose has the least: 10 to 30% in most manuals and articles. Lists have the most, 67 to 77%.

- **The words stay, since they are the text.** Without links and images as a whole a sentence loses its nouns, and a list of links all it says, for a saving of one or two parts in a hundred more.
- **One option with three values, and not one for links and one for images.** Nobody needs images without links: whoever can look at an image can follow a link.
- **No format of its own.** It would have to be named wherever `markdown` is: by lines, by monitors, by a model's question. As an option it holds for each of them.
- **Not done, for what it would save:** addresses without their site, which nobody could follow once the text is taken elsewhere; addresses as notes at the end, which cost as much; leaving out links within the page.

[Firecrawl](https://docs.firecrawl.dev/api-reference/endpoint/scrape) has `includeLinks` and `includeImages`, both on. [Jina Reader](https://github.com/jina-ai/reader) has a header for each, `X-Retain-Links` and `X-Retain-Images`, with values that keep the text only, and one that lists the links at the end; it too keeps all of them by default.

### Links

The links are those of the content, whether they are seen or in a menu that is closed, each address once and in full. Those that lead nowhere else are left out: the sign at a heading, the way back from a note, and what only runs a script.

The `text` of a link is what it says, or what its picture says in place of itself (`alt`), or else what the page calls it for those who hear it or point at it (`aria-label`, `title`). Where a page links to an address twice, it is that of the first link that says something. A link in a drawing (`svg`), such as a point of a chart or a box of a diagram, is one of the page's too, by its words in the drawing or its name there. A link that says nothing, as an icon's does, has no `text`. Neither it nor one in a drawing is in the Markdown, where it would be an address without a word. A [map](crawling.md#results) gives its addresses in the same form. The word is `text` in both and not `title`: much of what links say is "Read more", which is nobody's title.

### Text areas

What a script puts into a text area, such as the example code of a manual, is not in the page's HTML. Neither is what a person types. So webb takes from Chromium what each one shows, and it stands in `raw` as well.

- **One that can be written in counts when it is seen.** Editors have another beside it, a pixel wide or hidden by its own style, that only takes the keys. One in a part of the page that is not open stays, as the text there does.
- **What an action [typed](actions.md) is not taken,** since it may be a secret. What the page makes of it is.
- **Nothing is taken from an `input`.** What it holds is a password, a hidden value, a word somebody searched for or the state of a control, such as today's date, and hardly ever something to read. A [rule](extraction.md#fields) can take what the page's HTML says of one: `input[name=amount]@value`.
- **The browser fills in nothing by itself.** A page is shown in an empty profile that holds no names, addresses or passwords.

### Texts that stand apart

A page can set two texts apart by its style alone: the items of a row, a number in a badge, an arrow behind a link. In its HTML nothing is between them, and `<span>Endpoint</span><span>28</span>` would be read as "Endpoint28". So what Chromium renders is taken with a space at each place where a reader sees one, and it stands in `raw` as well.

- **Where they can stand apart** is between two texts with only elements for a part of a line between them, such as `span`, `a` and `button`, of which one is laid out as a box of its own or taken out of the line. Any other element, such as `div` or `li`, keeps its text apart by its name.
- **They do stand apart** when they are in different rows, when the distance between the last character of the one and the first of the other is an eighth of a line's height or more, or when one of them is not in the line at all: hidden, or placed over the page. A word whose letters are boxes that touch, as an animation makes them, stays one word, and a full stop stays at the word before it.
- **Not in code,** drawings and formulas, where a space is a part of what is written.
- **Bounds:** the first 20,000 such places are looked at.

A plain request knows no layout, and brings such texts as they are sent, but for a space between a word and one that is hidden by its own style: encyclopedias have a second date for programs beside the one for readers. Of 27 public pages with scripts in December 2026, 24 had words that ran together so: a model's name and the number behind it, a heading and its label, the items of a menu.

### The same for another window

A page can have a part twice, once for a phone and once for a wide window, and its style shows the one that fits: the box about a repository, the first column of its table of files, "Buy now" in each plan. A language model would read both. So what the style hides (`display: none`) and the page says elsewhere is marked in what Chromium gives, as `hidden="twice"` in `raw`, and left out as [any `hidden` element is](#what-stands-within-it): an answer below its question stays, though another question has the same one.

- **Said elsewhere** is a text whose letters and digits stand in what is seen of the page's `main`, in the same order and without a gap, when it has 40 of them or more. A shorter one, such as "Yes", is so when the element before or after it is seen and says the same.
- **With all that it holds:** a part stays when one of its links leads where no other does, or when it has a picture with a description that is not seen.
- **What is seen in a menu only does not count,** nor in the header or footer of a page without a `main`, since these are left out themselves.
- **A table keeps its columns.** Cells are left out when that is so of each hidden cell of the table, one without a word included, and the same stands in its row. Else all of them stay.
- **It counts as text all the same** when [the fuller answer](#the-fuller-answer) is chosen, as a plain request brings both and cannot tell them apart.
- **Bounds:** a page with more than 50,000 elements is given as it is, and 500 million letters are gone through at most, which takes half a second.

Of 128 public pages in December 2026, 15 had 200 letters or more that were hidden so. The Markdown of a repository's page at GitHub became 9 % shorter, and of an article with its notes both beside the text and below it 7 %.

### Lines

`include` and `exclude` choose elements. Often it is the text that tells what matters, and no selector does: "Last login: yesterday" in a paragraph like any other, or the one line in a long status page that names your region. Two options choose lines of the Markdown by a [text or a pattern](extraction.md#texts-and-patterns):

```json
{
  "url": "https://example.com/status",
  "include_lines": ["Frankfurt", "/eu-(west|central)-\\d/"],
  "exclude_lines": ["Last updated", "/\\d+ people are looking/"]
}
```

- **`exclude_lines`** leaves out each line that has one of them. **`include_lines`** leaves out each that has none. With both, a line counts when it has one of the first and none of the second.
- **A line is one of the Markdown** as a reader sees it, without its marks and the addresses of its links: a paragraph, an item, a heading, a row of a table, a line of code. So "Last updated" also finds `**Last updated:** [today](/log)`, and `/^Pro/` the row `| Pro | $20 |`. What a line has around it stays or goes with it: the fence of a block of code, the rule below the head of a table.
- **The lines are gone,** and nothing stands in their place. Headings are lines like the others, so `include_lines` keeps only those that it names.
- **They are for the Markdown,** and for what is made of it: a [model's answer](language-models.md), what a [monitor compares](monitoring.md#what-its-user-leaves-out). They come after the choice of the [main content](#main-content) and of elements. HTML, links, a screenshot and [values](extraction.md) are as they would be without, and where no Markdown is asked for the options are refused.
- **JSON** is [written in lines](monitoring.md#json) when lines are chosen, since a service answers on one, and so are [the rows of a table in HTML](monitoring.md#tables-in-html) that a Markdown file has.
- **Nothing left:** when `exclude_lines` takes every line that says something, the page is `empty`, since that is a pattern which takes too much. When no line has what `include_lines` names, the Markdown is empty and a [warning](#warnings) says why. That is an answer: nothing on the page speaks of Frankfurt. In a monitor the first line that comes is then a change, and so is the last one that goes.

There are at most 100 of both together. A line that is known by the element it stands in is better left out by `exclude`, which holds when its words change: `exclude: [".visitors"]`.

Compared in December 2026, from their documentation and, of changedetection.io 0.71.5, by trying it:

| | Leaves lines out | Keeps only some |
|---|---|---|
| changedetection.io | "Ignore lines containing", texts and patterns; the lines stay to be seen, but for an option that takes them out | "Extract lines containing", texts only; "Extract text", patterns, of which only what matches stays. What finds nothing leaves an empty text, and nobody is told why |
| urlwatch | `grep -v` by `grep` with `invert`, or `re.sub` | `grep`, `grepi`, `re.findall` |
| Distill, Visualping, Firecrawl | by selectors or by pointing at an element | the same |

- **Left out, and not only passed over by the comparison.** The other way is what users of changedetection.io complain of: what they ignored stands in the message all the same (its issues #1337 and #2997). Gone once, it is gone from the message, the history, a condition and what a model is given alike, and `webb scrape` shows what a monitor will compare. The response itself is [kept as it was served](monitoring.md#history).
- **Two options, and not one turned around.** RE2 has no way to say "a line without", and two patterns of which one is enough cannot be turned into one of which both are needed.
- **Whole lines.** To cut a part out of a line and compare the rest would show a person a text that the page does not say. Where a part of a line matters, it is a [value](extraction.md#a-part-of-a-value).

### Characters

What webb makes of a page holds only characters a text needs: the Markdown, the HTML, titles, links, values, entries and the messages of failures. A page's author chooses its characters, and where they end up they can do something: a terminal takes some for commands that change its title, clear it or write to its clipboard. So they are dropped once, where a text is made, and not in each place that shows one.

| | |
|---|---|
| Tabs, line breaks | stay. A carriage return is a line break |
| Vertical tab, form feed, next line (U+0085) | become a space |
| The other control characters: U+0000 to U+001F, U+007F to U+009F | are dropped. In an address they are written as `%1B`, and it leads where it led. So is all that has no place in one, as browsers write it |
| Overrides of the direction: U+202D, U+202E | are dropped. They show a text in another order than it has, so that `gnp.exe` is read as `exe.png` |
| Marks, embeddings and isolates of the direction | stay. Texts in Arabic and Hebrew need them beside numbers and Latin words, and each letter keeps its own direction |
| Soft hyphens, joiners, spaces of no width | stay. Many scripts and emoji are written with them. A [monitor](monitoring.md) compares without them, and a [value](extraction.md#fields) does not end with one |
| Any of those above in the name of an element or an attribute | become U+FFFD. Without one, a name that means nothing could be another, such as `script` |
| Bytes that are no text in the page's encoding | become U+FFFD |

A page is sent as bytes, and which letters they are is found as browsers find it: by its byte order mark, the `charset` of its `Content-Type`, or the `meta` element in its head that names one. A page that names none, as many do whose authors never saw it fail, is in UTF-8 when most of its letters beyond ASCII are that, and otherwise in Windows-1252, as old pages are.

`raw` is the page as it was sent, in UTF-8 and with every character it has. A program that shows it in a terminal takes care of them itself.

## Limits

A page of some KB can ask for gigabytes. Its author leaves 400 elements open, which a browser then repeats in each paragraph; puts a line into 400 quotations, each of which writes two characters before it; or names one long address as the base of 100,000 links. What webb builds of a page is therefore counted while it is built, and has one limit however it comes about:

| | At most |
|---|---|
| HTML that is taken apart, sent or rendered, or made of a [document](documents.md#safety) | 10 MB |
| Elements, texts and attributes, those among them that HTML has a reader add | 2 million |
| Elements in one another | 512 |
| What is written: addresses in full, the texts of links, HTML, Markdown, and the cells that fill a table up | 64 MB together |

- **What goes over one fails** as `too_large`. Nothing is cut short without a word.
- **Every step ends with the page's `timeout`,** the conversion to Markdown among them. None goes on by itself after the answer was given: a step that takes long looks at the time in between.
- **They are far from real pages.** Of 36 public ones, among them specifications and long encyclopedia articles of up to 2 MB, none held more than 75,000 elements, texts and attributes, and none took more than 3 MB to write.
- **In memory,** a page at its limits takes several hundred MB for a moment, and four such pages, as a crawl reads them at a time, more than the 2 GB of [compose.yaml](../../packaging/compose.yaml). So large pages and documents are taken apart one at a time: those with more than 100,000 elements, texts and attributes, or of which more than 4 MB were sent, unpacked or written. They wait for their turn as long as they have time. All others are read beside them.

### Why a total

The parser and the Markdown converter know no limits of their own but for the depth, and neither can be interrupted. How others keep hostile input small, by their documentation in December 2026:

| | Limit |
|---|---|
| Apache Tika | what is written may be 100 times what was read, once it is over a threshold, and elements 100 deep |
| Expat | entities may make 100 times of what was read, from 8 MB on, and its memory be 100 times as much, from 64 MB on |
| Apache POI | a ZIP file's part may unpack to 100 times its size |
| Pandoc | none. It advises a time limit around it, and a memory limit of its runtime |

- **A total and not a ratio.** 100 times 10 MB is 1 GB. A total says what a server needs, whatever is sent.
- **Counted where it is built,** and not measured by the process, which reads other pages meanwhile. A process of its own for each page could be killed from outside, but costs time for every page and needs another way to do it on each system.
- **Between two steps of the libraries.** The parser is given the page tag by tag, so that between two of them webb sees what it has repeated and what the next one can make it repeat. The converter calls webb for each element, and is left there. Tests hold both to give what the libraries give by themselves.

## Failures

| Code | Meaning | Worth trying again |
|---|---|---|
| `invalid_request` | The request asks for something webb cannot do | no |
| `address_not_allowed` | The address is one this process may not reach | no |
| `network` | No answer, or only part of one: the name, the connection or TLS failed, or [parts of the page did not come](#when-a-page-is-ready) without which it holds nothing | yes |
| `timeout` | The page took longer than allowed | yes |
| `busy` | webb had too much else to do: the page did not get its turn in the browser, among the large ones or at its host in the time it had. It says nothing of the page | yes |
| `rate_limited` | 429, or 503 with `Retry-After`; says when to come back | after that time |
| `refused` | 401, 403 or 451, a page known to be a denial, or one that asks for [consent](consent.md#when-nothing-is-left) in the place of the page | rarely |
| `challenge` | A page that asks for proof of being human | rarely |
| `not_found` | 404 or 410 | no |
| `http_error` | Any other status outside 2xx | yes |
| `too_large` | The body, or what is made of it, is over the limit | no |
| `unsupported_type` | A type webb cannot turn into what was asked for | no |
| `empty` | The page was read and holds no content, or nothing of what was asked for | perhaps |
| `browser` | Chromium is missing, or failed to load the page | perhaps |
| `action` | One of the `actions` could not be done; says which, and [what was in the way](actions.md#an-element-that-is-ready) | perhaps |
| `session` | The page is not that of the [session](sessions.md#a-session-that-ran-out)'s user: the login has run out, or is not for a host the page needs | after another login |
| `model` | The page was read, and the [language model](language-models.md) said nothing usable about it, or has used what it may in a day; says when to ask again | perhaps, or after that time |
| `robots` | In a crawl: the site's `robots.txt` asks not to read it, or could not be read | only when it could not be read |
| `internal` | webb itself failed on this page, which is a mistake to [report](../../CONTRIBUTING.md) | no |

**Time in webb's own lines is told apart from the site's.** A page whose time is over before webb asked for it at all is `busy`: nobody knows yet how fast its site is. One that was asked for and then ran out of time is a `timeout`, and its message says how much of the time went by before that, from half a second on: `example.com took longer than allowed; 50s went by waiting for a turn to ask the site, and 3s for one in the browser`. So whoever reads many pages sees whether to ask less of one host at a time or to give the page longer. Firecrawl gives the wait of a page that was read as `concurrencyQueueDurationMs` (documentation of its version 2, December 2026).

When a page lacks what was looked for and the address led to another one, the message names that: an offer that is gone often leads to a list. A failure's message can repeat what the site sent, such as the address a redirect names, on the same line and up to 500 characters of it. An AI assistant is given that part [apart from webb's words](mcp.md#failures). In a [warning](#warnings), `…` stands in its place.

### Warnings

A page that was read can come with `warnings`: what its reader should know, such as that a part may be missing. Each has a `message` in words, and a `code` that says what it is about, for a program that wants to tell them apart. One about the same thing as a failure has that failure's code.

| Code | Meaning |
|---|---|
| `action` | An [action](actions.md) ended at its number where the page goes on, so it may hold more, or a [tab](actions.md#tabs-one-after-the-other) could not be read by itself |
| `browser` | The page was read without Chromium, Chromium failed on it, or parts of it did not come, and what its scripts and frames show may be missing |
| `consent` | Hardly any text stands beside the [consent banner](consent.md), and the page may wait for the answer |
| `empty` | No line has what `include_lines` names, so the Markdown is empty |
| `entries` | Several entries have the same [key](extraction.md#entries), which may be the wrong one |
| `no_text` | Pages of a PDF are images, whose text webb [does not recognize](documents.md#its-pages) |
| `product` | The shop writes a price or an availability in a way that can be read as another or not at all, or its variants [differ](products.md#variants-and-offers) |
| `screenshot` | The picture lacks images or fonts, or [what is beyond its largest size](screenshots.md#taking-one). In a monitor: the page is none that a browser shows, so its changes come [without a picture](screenshots.md#beside-a-change-of-what-a-page-says) |
| `session` | The page may not be that of the user it was asked for: it led to a login, or wants more than the [session](sessions.md) gives it. Or what the site changed of the session is lost |
| `too_large` | In a [webhook](notifications.md#webhooks): the difference is left out |
| `unsupported_type` | In a monitor: webb cannot read the [file](monitoring.md#files), and compares only its size and checksum |

A page can have several of one code. A later version may add codes, so a program that does not know one shows its message.

An answer means the same whichever way it was read. A challenge is recognized by marks only challenge pages carry, whatever their status (Cloudflare, AWS WAF, Imperva, DataDome, HUMAN and others), never by words an article could contain.
