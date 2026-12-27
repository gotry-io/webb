# Coming from changedetection.io

Who watches pages with [changedetection.io](https://github.com/dgtlmoon/changedetection.io) brings them along with one command:

```bash
webb import changedetection backup.zip > monitors.yaml
webb monitor apply monitors.yaml --dry-run
webb monitor apply monitors.yaml
```

The first line reads a backup and prints its watches as [monitors in a file](cli.md#monitors-in-a-file). It asks no server and writes nothing else. What it prints is there to be read: it says at each monitor what came over differently and what did not come over. After that it is a file like any other, to be corrected, tried and kept in Git.

```yaml
monitors:
  # Example Laptop · group: Shops
  # trigger_text: webb tells when this comes to be so, and not at each change while it is so. If --dry-run says “so already”, take notify_when out to be told of every change
  # sort_text_alphabetically is left out: webb compares lines where they stand. A line that only moved is no change for it
  example-laptop:
    urls:
    - https://example.com/laptop
    page:
      include:
      - '#buy'
    schedule: every 30m from 8:00 to 18:00 on weekdays
    timezone: Europe/Berlin
    notify:
    - discord
    notify_when:
    - page has 'In stock'

  # Example Search
  # NOT WATCHED. webdriver_js_execute_code: webb runs no scripts, and without this one the page may be another. page.actions click, type and scroll
  #example-search:
  #  urls:
  #  - https://example.com/search
  #  page:
  #    content: all
  #    browser: always
  #  schedule: every 3h
```

On standard error stands how many monitors there are and how many have something left out, which watches are not watched, which destinations the server needs and whether it needs a language model, and what to do next.

What follows was checked against changedetection.io 0.71.5, its interface, its API's description and its backups, in December 2026.

## What is read

- **A backup,** the zip that changedetection.io makes under Backups. Its settings, its watches and its groups are read, and nothing of what the pages said.
- **Its data directory,** which holds the same files and a few more.
- **A `url-watches.json`,** the one file that earlier versions keep everything in. In a backup that holds both forms, the newer one counts, as it does for changedetection.io.

The input is somebody's file. At most 10,000 watches and 1,000 groups are read, 1,000 entries of each list, 10 MB of each file, 64 MB of the one that holds everything, and 256 MB in all, counted as they come out of the zip. A backup beyond that is refused, and says so. Of a zip, only files with the names a backup has are opened, and no name in it is used as a path. In a directory, no link is followed out of it. Text from the backup stands in comments without control characters and shortened.

A watch that cannot be read is named on standard error and at the top of the file, the others are printed, and the exit status is 1. A file that is no backup is a mistake, with the exit status 2 and what was missing.

## What decides

1. **Nothing is dropped without a word.** An option comes over with the same meaning, or a comment at the monitor names it, says what is different and what to do. Where that is so for all monitors, it is said once at the top. An option that webb does not know, from a plugin or a later version, is named too.
2. **Rather too much than silence.** Where webb cannot say something as narrowly, the monitor compares more: a filter that has no counterpart is left out and the whole page compared. A message too many is noticed and put right. One that never comes is not.
3. **What would watch something else is not watched.** A page behind a script of its user's, or behind steps that webb cannot do, has no monitor that could stand in for it. Such a one is written as comments, whole, with the reason: nothing is lost, and it is one edit away from being used. Left out, it would have to be looked for in the old program. Written as if it worked, it would be silent about what it was made for.
4. **No secret is printed,** see [below](#secrets).

What webb itself would refuse is written as comments too, with what webb says of it. So the file can be applied once the server knows its [destinations](#destinations) and, where one is asked, a [language model](#a-language-model), and what is [secret](#secrets) is filled in.

A command that writes to the server at once, as Miniflux takes a list of feeds and [DeltaWatch](https://deltawatch.ing/docs/import/) a backup of changedetection.io, is quicker and says less. The differences would be shown once, in a list, and what became of a watch would have to be found by comparing two programs. A file can be read beside the old one, corrected with an editor, and applied again.

## What becomes of each option

"Said" is a comment at the monitor. Options of a group are taken as changedetection.io takes them: filters and texts of all groups are added to the watch's own, the others stand in for them or replace them as the group says. A group also holds the watches its address pattern matches.

### The page

| Option | Becomes | |
|---|---|---|
| `url` | `urls` | With a user name in it, an `Authorization` header to be filled in. With `{{ }}` or `{% %}`, not watched: webb's addresses are fixed. A host of a private network: said, with the option the server needs |
| `source:` before the address | not watched | changedetection.io compares the HTML there, and webb what a reader sees |
| `title`, `page_title`, `tags` | a comment | `title` is also the [name](#names) |
| `method`, `body` | [`method`, `body`](reading.md#forms-and-search-apis) | `…` for the [body](#secrets). PUT and DELETE, a body with GET or with `{{ }}`, and either beside a browser: not watched |
| `headers`, also those of the settings and in `headers.txt` | `headers` | Names, and `…` for the [values](#secrets) |
| `fetch_backend` | `browser: always` for a browser, `never` for a plain request where the settings have a browser, and else webb's own choice | Which browser: said. webb has one for all |
| `proxy` | [`proxy`](reading.md#proxies) | By a [name](#proxies). A page that goes without the proxy of the others has `direct` |
| `webdriver_delay` | `wait` | At most 50 seconds with the waits of the steps: a page has a minute for everything |
| `webdriver_js_execute_code` | not watched | webb runs no scripts of its user |
| `browser_steps` | [`actions`](#browser-steps) | |
| `ignore_status_codes` | said | For webb an error page is an error |
| `processor` | `text_json_diff` as below, [`restock_diff`](#prices-and-stock) as `product`, [`image_ssim_diff`](screenshots.md) as `formats: [screenshot]` of the whole page or of its first filter, others not watched | webb asks for no share of the page that has to differ, and knows elements and no boxes: said. Texts that changedetection.io does not look at there either, and wishes to a language model, are left out and said |

### What is compared

| Option | Becomes | |
|---|---|---|
| nothing chosen | `content: all` | changedetection.io compares the whole page, webb the main content unless told so. A change in what webb takes for the frame would be missed |
| `include_filters`, CSS or XPath | `include` | See [selectors](#selectors) |
| `include_filters`, JSONPath or jq | `fields` with a `path` | |
| `subtractive_selectors` | `exclude` | One without a counterpart: said |
| `ignore_text`, `global_ignore_text` | [`exclude_lines`](#lines) | |
| `extract_lines_containing` | [`include_lines`](#lines) | |
| `extract_text` | [`include_lines`](#lines), and said | webb compares the whole line, and so tells more |
| `filter_text_added`, `filter_text_removed`, `filter_text_replaced` | [`page adds`, `page removes`](#lines) | A changed line is both for webb: said where it was not wanted |
| `trigger_text`, `text_should_not_be_present`, `conditions` | `notify_when`, where it says the same | See [conditions](#conditions) |
| `check_unique_lines` | said | Lines in another order are [no change](monitoring.md#what-does-not-count) to webb |
| `sort_text_alphabetically`, `remove_duplicate_lines` | said | |
| `trim_text_whitespace`, `ignore_whitespace` | nothing | webb compares so |
| `strip_ignored_lines`, `render_anchor_tag_content` | nothing | A line that is left out is never shown, and links are compared with their addresses, which is said at the top |
| `track_ldjson_price_data` | [`product`](products.md) | What a page says of its product for search engines. Its texts and those of the filters are waited for in other words, so `trigger_text` and the like are left out beside it |
| `llm_intent` | [`notify_about`](language-models.md#a-monitor) | The watch's own, and else that of its first group which has one. Beside `notify_when`, webb tells of what meets either, and changedetection.io of what meets both: said. The server needs a [language model](#a-language-model) |
| `llm_change_summary` | `notify_summary` | webb writes a sentence or two in a form of its own, above the difference: said |

### When, and who is told

| Option | Becomes | |
|---|---|---|
| `time_between_check` | `every 3h` | From a minute to 30 days; what is beyond is brought within and said |
| `time_schedule_limit` | hours and days of the schedule | Hours that differ between the days: one stretch that holds them all, and said. No day chosen: not watched, as it was not. An interval over a day: a day, and said |
| its `timezone`, or `scheduler_timezone_default` | `timezone` | Without either, changedetection.io goes by its machine, which the backup does not name: said |
| `jitter_seconds` | nothing | webb [spreads](monitoring.md#schedules) its checks |
| `paused` | not watched | A file has no way to say that a monitor is paused, and nobody asked for this page to be read. With `all_paused`, which is how many begin a move, the monitors are written, and the top says so |
| `notification_urls` | `notify` with a [name](#destinations) | |
| `notification_muted`, `all_muted` | no `notify`, and said | |
| `notification_screenshot` | `notify_screenshot` | The picture is [cut to what changed](screenshots.md#beside-a-change-of-what-a-page-says), and the server needs Chromium: said. Nothing where screenshots are compared, whose messages have a picture. Left out for a watch that asks with `POST` or reads JSON or a feed |
| `notification_title`, `notification_body`, `link_to_open` | said | webb writes its messages itself, with the difference in them |
| `filter_failure_notification_send`, `filter_failure_notification_threshold_attempts`, `notification_errors_urls` | said | webb tells after three failures in a row, where it tells the rest |
| `notification_format` | nothing | webb writes each message in the form its destination shows |
| `history_snapshot_max_length` | said | `keep_days` says how long webb keeps them |

What changedetection.io keeps for itself is passed over: its password and tokens, how its pages and feeds look, how many it reads at a time, and what a watch has seen and when. The first check of each monitor says what later ones are compared with, and nobody is told of it.

## Names

A monitor's name is made of the `title` its user gave the watch, and else of its address without `www.`: `example.com-pricing`. The title a page gives itself changes and is not used. Of a title, letters of the Latin alphabet and digits are kept and the rest becomes `-`; where too little is left, the address is taken.

Names that come twice are numbered in the order in which the watches were made, so the same backup gives the same names, and a later one keeps them.

## Selectors

webb takes [CSS](extraction.md#selectors) and no XPath. changedetection.io's own picker writes XPath in many cases, and so do the inspectors of browsers. These forms say the same in CSS and are translated:

| XPath | CSS |
|---|---|
| `//*[@id="price"]/div[2]/span` | `#price > div:nth-of-type(2) > span` |
| `/html/body//table[last()]` | `html > body table:last-of-type` |
| `//div[contains(@class, "plan") and @data-id]` | `div[class*="plan"][data-id]` |
| `//div[starts-with(@id, "p-")]` | `div[id^="p-"]` |
| `//div[contains(., "Pro")]` | `div:contains("Pro")` |
| `//*[contains(text(), "Pro")]` | `:contains("Pro"):not(:has(:contains("Pro")))` |
| `//h1 \| //h2/text()` | `h1, h2` |

- A position counts only directly behind a name: `div[@class="a"][2]` is the second of those with the class, which CSS cannot say.
- `:contains` finds a text in capital and small letters alike, and XPath does not. For a filter that is more; for an element to remove it is said.
- **What is not in this table is not guessed at.** The monitor compares the whole page, and the comment repeats the filter, to be written anew. An element that cannot be removed stays.
- `//meta[@name="price"]/@content` is a field that takes this attribute, of the first element that matches.

Of JSONPath and jq, names and positions become a [`path`](extraction.md#json): `json:$.offers[0].price` is `offers.0.price`. Behind anything else, such as `[*]`, `..` or a jq filter, the field takes all that is there, and the comment says so. For a page that is HTML, the path leads into its JSON-LD, where changedetection.io looks first.

Filters on a feed are left out: webb compares a feed as its entries read, not as XML. The comment names [`entries`](extraction.md#lists-that-need-no-rule), which tells of new ones only.

## Lines

A line is about the same for both: a paragraph, an item, a row of a table. So these options come over as [lines of the page](reading.md#lines) and as [what was added](monitoring.md#what-was-added).

- **A text** is a text, and a regular expression stands between slashes in either program. changedetection.io looks for both in any case, so the expression gets an `i`: `/\d+ people/` becomes `/\d+ people/i`. In `extract_lines_containing` it knows no expressions, and what looks like one is looked for as it stands.
- **An expression that Go's do not have,** with lookahead, or one that is to look beyond a line, is left out and said. The line is compared then. When one of those that choose lines cannot be said, all lines are compared.
- **What `ignore_text` leaves out** is not there for `notify_when` either, which the comment says where there is one. A value that a filter on JSON takes is compared whole, and these options are left out and said.
- **`extract_text`** takes a part out of each line. webb takes the lines that have it, whole, and the comment says how a [field](extraction.md#a-part-of-a-value) takes only the part, for which it needs the element. Beside `extract_text`, changedetection.io ignores what the part says and not the line, so `ignore_text` is left out: a line could be missed for what stands beside the part.
- **Of the three kinds of changes,** those with "removed" switched off are `page adds`, and with "added" switched off `page removes`. Other choices have no counterpart, and the monitor tells of every change. changedetection.io looks for its trigger texts in the lines of these kinds only, and so does `page adds 'Engineer'`. What is not to be there, and other conditions, are left out beside it and said: webb then tells more.

## Conditions

changedetection.io asks at each change whether a text is there, and tells of the change if so. webb tells [when it comes to be so](monitoring.md#when-one-is-met), and of the other changes only in the history.

- **`trigger_text` becomes `notify_when`**: `page has 'In stock'`. For what it is mostly used for, waiting until something is there, webb says it once and at the right moment. For a text that is always on the page, webb would say nothing. Only the page can tell the two apart, and `webb monitor apply --dry-run` asks it: it says `so already` of such a condition. The comment says to take the condition out then.
- **`text_should_not_be_present` alone does not.** Mostly it keeps something out that is seldom there, such as "Access denied". `page lacks 'Access denied'` is so from the beginning, and webb would be silent. So the monitor tells of every change, and the comment has the condition ready for who waits for a text to go, such as "Sold out".
- **Together** they are one condition: `page has 'In stock' and page lacks 'Refurbished'`. `conditions` join in by the same rules: "contains", which minds capital letters there, and a regular expression become `has` with a pattern, their opposites `lacks`, and a number becomes `below` or `above` of a field when one CSS filter says where it is.
- **All or none.** A condition that has no exact counterpart is not written in a looser form, which might be so from the beginning. Lengths, counts of words, comparisons with all of a text, and regular expressions that Go's do not have are such. Neither is one written whose filter was left out, or beside `extract_text`: the text may be elsewhere on the page. The monitor tells of every change then, and the comment says of which condition.

## Prices and stock

`restock_diff` finds a price and whether a product can be had by itself, in what a shop says for search engines. So does webb's [`product`](products.md):

```yaml
page:
  product: true
notify_when:
- availability has '/in stock|pre-sale/'
- price falls
- price rises
```

- `in_stock_processing` becomes the condition on `availability`, with the words that changedetection.io takes for "in stock", and with its opposite for all changes. `follow_price_changes` becomes the two on `price`, with `by 5%` for `price_change_threshold_percent`, and `price_change_min` and `price_change_max` as `and price below 20` and `and price above 50`.
- **A filter of the user's** says where the price is. It becomes the field `price`, which stands in the place of the product's, or alone when only the price is followed.
- **Of several prices** on a page, changedetection.io gives none and reports an error. webb gives [the lowest and the highest](products.md#variants-and-offers), or those of the variant that the address names.
- **A page that says nothing for machines** fails as [`empty`](products.md#when-there-is-none), and webb says so. In a browser, changedetection.io looks for "sold out" and the like in the page's words then. That is a guess webb does not make, and the comment says how to name the elements.

## Browser steps

| Step | Becomes |
|---|---|
| Click element, … if exists | `click`, with `optional` |
| Enter text in field | `fill`, with `…` for the text |
| Select by label, by option text | `select` |
| Check checkbox, Uncheck checkbox | `click` on the element when it is not so already |
| Press Enter, Scroll down, Wait for seconds | `press`, `scroll`, `wait` |
| Wait for text in element | `wait_for` the element, and said |
| Remove elements | `exclude` |
| Wait for text, Click element containing text if exists, Make all child elements visible | said |
| Click X,Y, Click element containing text, Execute JS, Goto URL, any that is not here | not watched: the page would be another one |

A selector without a counterpart has the same effect: the monitor is not watched when the step has to be done, and it is said when the step is optional or removes something. changedetection.io does steps only where the watch is read with a browser. Elsewhere they are left out, and it is said.

## Secrets

A backup holds the password and the tokens of its server, those in notification addresses, headers with cookies, and what is typed into forms. The file is made to be kept in Git. So:

- **Headers,** the body of a request and what `fill` types stand as `…`. webb [refuses a file](cli.md#the-commands) in which one still does, and names it. A few whose values are no secrets are written out, such as `Accept-Language` and `User-Agent`.
- **A login** that is a cookie or is typed ends with the old program. [`webb session login`](sessions.md) makes one that webb renews, and the top of the file says so where a watch has either.
- **Notification addresses** are not printed, only their kind.
- **Addresses of pages:** a user name and password are taken out. A parameter whose name says that it is a secret, such as `token` or `api_key`, stands as `…`, which webb refuses in an address, and the monitor is written as comments until it is filled in. webb cannot know every secret in an address, and the top of the file asks to look through them.
- **Not shown, only named:** scripts, and the text of messages.
- **Proxies** stand by their names.
- The settings are read by name. Its password, its tokens and the keys of language models are not among them.

### Destinations

changedetection.io sends through [Apprise](https://github.com/caronc/apprise), whose addresses hold their secrets. Each address becomes a [name](notifications.md#secrets) that says its kind, `discord` or `email_2`, and the top of the file lists what to set for the server:

```yaml
# WEBB_NOTIFY_DISCORD: https://discord.com/api/webhooks/…, the address of a Discord webhook. It was discord://…, of the main settings.
# WEBB_NOTIFY_MATRIXS: apprise://apprise.example.com/matrixs, an Apprise server that has the old address under the key matrixs. It was matrixs://…, of the group Shops.
```

For the services webb has no kind of its own for, the way that loses least is the one they had: an [Apprise server](notifications.md#any-other-service) takes the old addresses as they are, so nobody has to look for a token again. Each gets a key of its own there, the name webb gives it. [How to set one up](../recipes/watching.md#to-any-other-service) is a link in the top of the file.

An address without a kind, or a plain `https://` one of a service webb does not know, is no Apprise address either. There the line says that webb has no such destination, and what to do.

A name the server does not have is refused, so no monitor loses its destination without a word.

### Proxies

The proxies of changedetection.io have names, and a [proxy of webb's](reading.md#proxies) has one in the same way: `usa-1` becomes `usa_1`. The top of the file lists what to set for the server, without the addresses, which mostly hold a password:

```yaml
# WEBB_PROXY_USA_1: http://…, https://… or socks5://…, the address of “usa-1”.
```

The one of its settings is for all pages that choose none, as `WEBB_PROXY` is. Where a watch goes without it, the server gets a name for [no proxy](reading.md#proxies):

```yaml
# WEBB_PROXY_DIRECT: direct, for the pages that changedetection.io reads without a proxy.
```

### A language model

Who had changes judged or summarized there has a key for it, and a watch with `llm_intent` is one that would tell of too much without it. So its words come over, and the top of the file says how the server learns of a [model](language-models.md#naming-a-model). A server without one refuses the monitor and says the same. `notify_about` is then taken out, to be told of every change, or replaced by a condition.
