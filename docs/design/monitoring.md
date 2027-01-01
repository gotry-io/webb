# Monitoring

A monitor reads pages on a schedule and tells what changed. What it reads is asked for as in a [crawl](api.md#reading-many-pages), with the same options: `urls` for the pages named, or `site` for a site.

```json
{
  "name": "pricing",
  "urls": ["https://example.com/pricing"],
  "page": {"include": [".plans"]},
  "schedule": "every 30m"
}
```

## A check

1. The pages named are read, or those a crawl of the site finds.
2. Each page is compared with what the monitor holds of it.
3. A page that differs is read a second time once the others were read. It counts as changed only in what both reads say ([ADR 0008](../adr/0008-a-change-is-confirmed.md)).
4. What changed is stored, in order, and sent, or of it only what meets one of the monitor's [conditions](#conditions), or [matters](#what-matters-in-words) to its user.

| State | Meaning |
|---|---|
| `same` | The page says what it said, but for [what does not count](#what-does-not-count) |
| `changed` | It says something else, and a second read agrees |
| `new` | The monitor did not hold the page |
| `removed` | The page is gone: `not_found` on two checks in a row |
| `failed` | The page could not be read. What the monitor holds stays |

- **From the beginning:** the pages of a monitor's first check are `new` to it, and so is a page that is added to a list. Nobody is told of them: what the history has of them is of the [kind](api.md#changes) `initial`, so that a program which looks for what is `new` finds only what came later.
- **An address with nothing there yet** can be watched too. A page that was `not_found` when it was looked for the first time is told as `new` when it appears, whether that is a page of a list, the start page of a site, or one behind a broken link. Whoever watched an address that was not there wants to hear that it is there now, and once: such a page is `new`, and not `recovered` too. After any other failure nobody can say whether the page was there, so what is read then is what the monitor begins with.
- **A page that loads in parts** is asked for with `wait_for`, which names an element it must hold. Without that element it is `failed` and never a change.
- **A page behind a login** is read with a [session](sessions.md). When that has run out, the page is `failed` with the code `session`, where a [sign](sessions.md#a-session-that-ran-out) shows it. `wait_for` or a required field that only a logged-in reader is shown makes sure of it on every site.
- **After failures:** a page that could not be read three times in a row is told of, once, and again when it can be read. From then on its checks [move apart](#schedules). What may have passed in a moment is [read again sooner](#after-a-failure-that-may-pass), and that is not counted. So it is with a site whose start page cannot be read, the pages below it standing as they are.
- **An outage of webb's own** is no failure of the pages. When a site does not answer, and no other one did in the last minute, webb connects to the last three others that answered. If none lets it in, the pages are `failed` with an error that says so, and the failure does not count. This holds for up to a day after the last answer, and not for a server that has read only one site, which cannot tell.
- A check that is still running when the next is due takes its place.

### Of a site

- **A page that the crawl no longer finds** is read by its address: it may be gone, or only no longer be linked. It stays among the monitor's pages for as long as it is there.
- A page that leads to another one the site has is `removed`.
- A page that was removed and comes back is `new`.
- **The `limit`** is on the pages of a check. When a site has more, the check says how many it left out, and since webb cannot tell a new page from one that was left out before, nobody is told of new ones. The limit is to be raised then, or the sitemap to be watched by its [entries](extraction.md#entries).
- A broken link is listed as `failed`, and nobody is told of it.

## What is compared

- **Markdown**, by default: the content as the options of the page select it, line by line. [JSON](#json) gets lines for that, and a [file](#files) that webb cannot read is known by its size and checksum.
- **Fields**, when there are rules for them: each [value](extraction.md#fields) on its own, so a price is compared as a price and nothing around it matters. With [`product`](products.md#in-a-monitor), the values of the page's product are among them.
- **What the page looks like**, when `formats` names `screenshot`: two pictures are compared by their places, whatever has moved, as [screenshots.md](screenshots.md#comparing) says.
- **Entries**, when there is a rule for them: a list, such as posts, releases or a sitemap's addresses, by the [keys](extraction.md#entries) of its entries. A change is an entry whose key the monitor has not held before, and what somebody [waits for](#entries-of-a-list) of the others.

What a page shows in [frames](reading.md#frames) of its own is compared with it. In the place of another site's frame stands a link, and a change within that frame is none of the page's: a monitor of the frame's own address tells of it.

A [consent banner](consent.md#in-a-monitor) is no part of a page: one that comes on some reads only, or that a later webb knows, is no change.

With rules, what they give is compared and nothing else, unless `formats` names `markdown` or `screenshot` beside them. A monitor takes no other format: the page's HTML at a change is there as [the response itself](#history).

A rule that finds nothing is a failure, not a change.

A page is compared with what it said when it was last told of, or read for the first time, and not with the last read. So a change that comes in small steps is not lost.

A page is read the same way on every check. One with scripts or [frames of its own](reading.md#frames) is read [both ways](reading.md#two-ways-to-read), or what the scripts add would seem to go and to come back, and Chromium is left out only where [it would show the same](#without-chromium). When Chromium fails, the plain answer can still show that the page says the same. If it differs, the page is `failed`, unless Chromium had last shown just what the server sent: then the plain answer is the page, and what differs is told once it is [confirmed](../adr/0008-a-change-is-confirmed.md). Some sites answer every plain request and turn Chromium away for minutes or hours, and those are often pages whose scripts add nothing. For pages known to be whole without their scripts, `"browser": "never"` is faster.

Where Chromium shows much less than the server sent, as it does of a page whose scripts were kept from their data, the plain answer is [the fuller one](reading.md#the-fuller-answer) and is what is compared. What the scripts add may be missing in it, so that it lacks a line, a value or an entry is no sign that this is gone. It waits, and is told once it has been missing for a day. What another text has taken the place of is told as ever. A page that was read like that when it was last told of is compared as it is.

A page whose [main content](reading.md#main-content) was once taken to be all of it but its frame is read like that from then on, also when its `main` would count now. One that stands near the bound would seem to lose its menus and to get them back, and all of the page holds its `main`, so nothing is missed. The other way is a change: what holds most of the page has moved out of its `main`.

### Without Chromium

Chromium takes nine tenths of what a server needs to watch pages with scripts, and on most of these the scripts add nothing. So a monitor notes what the server sent of a page when Chromium showed just that: the text and the values that are compared, and what the page is [built of](reading.md#what-a-crawl-learns), its scripts among it. Where the server sends the same again, the page says the same, and Chromium is not asked.

| Read both ways | Why |
|---|---|
| a page that Chromium has not shown yet, or that said more in it | what the scripts add is part of the page |
| one of which the server sends anything else than the last time, another script included | the scripts may add to it now |
| each second reading | a change is what two whole readings say. It is given nothing that was [kept of an earlier one](reading.md#what-is-kept-of-a-page) |
| one reading in ten, and one a day of a page that is read less often | a script can begin to add something by itself, such as a notice it asks another server for |

- **A change is not told later for it.** What the server sends is looked at each time, and anything new in it has the page read both ways at once.
- **What a script begins to add by itself** is found by the tenth reading at the latest. For a page where that is what one waits for, `"browser": "always"` has Chromium show it each time.
- **It needs no setting.** `"browser": "never"` is still faster to begin with, for pages known to be whole without their scripts, and fails where they are not.

Compared in December 2026, from their documentation: changedetection.io reads a page the one way that its user chose, plainly unless said otherwise. Firecrawl chooses for each page and does not say how. Neither tells of a page that is no longer whole the way it is read.

### JSON

What a service answers with is mostly JSON on one line, and a change of that line does not say which value changed. So a monitor writes JSON with each value on a line of its own, indented, and the names of an object in alphabetical order:

```text
    "plan": "pro",
-   "price": 20,
+   "price": 25,
    "seats": 5
```

- **Another way to write the same JSON is no change:** other white space, `\u00e9` for `é`, or another order of an object's names, which JSON gives no meaning and many programs write as it comes. The order of a list has a meaning, and stays.
- **Numbers stay as they are written.** `1.10` does not become `1.1`, and an identifier of 20 digits keeps them all.
- **What cannot be written like that is compared as it was served:** what is not JSON after all, and what would be larger than 10 MB with its indents, since a few KB can be nested thousands of levels deep.
- The response stays in the [history](#history) as it was served, and `webb scrape` gives JSON as it was served too, since a program or a model reads it on one line as well, unless its [lines](reading.md#lines) are chosen.

To watch one value of it, take it with a [path](extraction.md#json): what changes beside it is not told then.

changedetection.io formats JSON before it compares it, and urlwatch has the filter `format-json` for that, which its user has to know of (December 2026, from their documentation).

### Tables in HTML

Many Markdown files, those of documentation above all, have their tables in HTML, and often a whole table on one line of thousands of characters. A change of that line says neither which row changed nor in what column. So a monitor lays such a table out as it does [that of a page](reading.md#markdown), by its rows:

```text
  | Model | Resolution | Price |
  |---|---|---|
- | small | 720P | $0.09 |
+ | small | 720P | $0.08 |
```

- **What a cell holds stays as it is written,** since it is Markdown already: `**bold**`, a link, `code`, and what stands behind a backslash. Elements that Markdown has signs for are written with these. One that HTML does not know, such as `<Note title="New">`, stays as text, so that no word in it is lost.
- **How a table looks is no change:** its widths, colours and classes are left out, as those of a page are.
- **Only a table that is a block of its own** is laid out, also in a quotation, in a list or within other elements. One in a block of code or in the middle of a sentence is an example.
- **What cannot be laid out is compared as it was served:** a table without an end, one that holds nothing or has a block of code within it, and all tables of a file when they become [too large](reading.md#limits).
- The response stays in the [history](#history) as it was served, and `webb scrape` gives the file as it was served too, unless its [lines](reading.md#lines) are chosen.

### Files

Firmware, an archive or a picture says nothing that webb could read, and yet somebody waits for the next one. Of a file named in `urls` whose type is none that webb [reads](reading.md#formats), a monitor compares what tells one file from another:

```text
Size: 1048576 bytes

SHA-256: 5f70bf18a086007016e948b04aed3b82103a36bea41755b6cddfaf10ace3c6ef
```

- **It says so.** `webb monitor add` and each check carry the warning that this is all that is compared, since someone who watches a picture of a price list may expect more.
- **The whole file is read at each check,** within the [32 MB](reading.md#requests) that a response may have, so an interval of hours suits it better than one of minutes. A larger file is `too_large`. A server's `ETag` or `Last-Modified` would cost less and say less: many change with each server that answers or each time the site is published, and others are not sent at all.
- **A file that is made anew for each request,** such as an archive with the time in it, differs in both reads. It is no change then, and is listed as [`unstable`](#what-does-not-count).
- **What webb should be able to read and cannot,** such as a damaged PDF, is `failed` as ever. So is a file for which there are rules, `include` or `include_lines`: it holds nothing to select.
- **Of a site,** files are not compared. A crawl [leaves out](crawling.md#which-addresses-belong) the links whose address says that they lead to one, and any other is `failed`: nobody asked for these, and each would be kept in full.

A picture on a page is compared as part of what the [page looks like](screenshots.md#comparing).

changedetection.io shows the checksum and the size of a PDF beside its text, and has an open wish for other files, #2529. urlwatch has the filter `sha1sum` (December 2026, from their documentation).

### Entries of a list

| An entry | Is told |
|---|---|
| is new: the monitor did not hold its key | always, or when it meets one of the [conditions](#conditions), where there are some |
| says something else under the same key | when a condition comes to be so of it, such as `price below 9` |
| leaves the list | when a condition asks for that: `entry leaves` |

Told of everything, nobody would read it: on a front page the votes and comments of each entry are other ones at every check, and each new entry pushes an old one off the end. webb cannot see which of a list's values is a price and which a count of views, and its user can. So a list is quiet about all but its new entries until a condition names what else matters.

- **Each entry is judged by itself,** as a page is: `price falls by 5%` counts from the highest price of this entry since it was last told of. What is so from the beginning is not told, and what comes to be so is, each time anew. Where the conditions about a list are edited, all of them begin with what the monitor holds.
- **With conditions, a new entry has to meet one too.** `["entry appears", "price changes"]` tells of new entries and of every other price, and `["price falls"]` of falls only.
- **Both reads have to say it,** and say it alike: that `points above 100` is so, whether the one read 101 and the other 103. With `price changes` they have to say the same price. An entry has left when neither read has it.
- **What turns no condition is no change.** It is not recorded either, or a list would add a change and its whole page to the history at every check. Recorded, and [held back](#what-is-held-back), is that a condition is not so any more, and a new highest or lowest number for one that counts from it.
- **An entry that comes back** is compared with what it said when it left, so that one which moves between the first and the second page of a list is not told of each time. This holds for the last 10,000 that left, with up to 1 MB of values. One that was told as gone is new when it comes back.
- **A list that shows only its newest** loses its last entry for each new one, and `entry leaves` is met by each of them. It is for lists that hold all there is.
- **It takes a `key`.** Without one, all fields together tell an entry from the others, so one with another price is another entry, and nothing of it falls or changes. Such a condition is refused, and so is one about a field that belongs to the key. Where several entries share a key, the first is looked at.

Compared in December 2026, from their documentation:

| | An entry is known by | Told |
|---|---|---|
| Firecrawl's monitors | `x-key` in the schema, or the first of `id`, `url`, `sku`, `title` and others that each entry has | what came, went and changed, all of it; another order is nothing. A language model may judge it |
| Browse AI | not said | rows that came, went and changed |
| Dataset Change Monitor on Apify | the fields named, or else all of them | what came, went and changed, each with a switch, and a list of fields to watch or to ignore |
| Huginn | all of an entry | each that was not there before; to leave out a score that moves, another agent compares by one field |
| changedetection.io | | nothing yet: prices in a list are asked for in its issue #3237 |

All that tell of every change need a list of fields to leave out, or to look at, and switches for what came and went. A condition says both in the words that webb has for a page.

### What does not count

A message about nothing teaches its reader to ignore the next one, and a change that is not told is worse still. So webb leaves out only what a general rule gives a reason for, and tells everything else. What it left out is listed with the page, under `set_aside`:

| `reason` | What differs |
|---|---|
| `unstable` | The two reads disagree about it: a number that never stands still, a test with variants, a block that did not load, a random choice. The page is taken to say what two of three say, the two reads and what is held |
| `waiting` | What is new here comes and goes: within 7 days the page has twice stopped saying it, or two reads each had something of their own in this place. It is told once it has stayed for a day, and `since` says from when. What a [condition](#conditions) is about does not wait. What is missing where [the plain answer stands in](#what-is-compared) for what Chromium shows always does |
| `counter` | Only whole numbers grew in the line, such as the stars of a repository, and it was told of that three times within the last 7 days. From then on it is told once a day |
| `address` | Only the address of a link or of a picture is another one, its words the same: the commit a file is linked at, or the time of the last build in the path of each picture. Told as a `counter` is |
| `order` | A line stands elsewhere and says the same there: below the same headings, in the same table or list |
| `clock` | The line names the same moment as before: "3 hours ago", and two hours later "5 hours ago" |

- **Order counts where it says something.** `$20` below another plan is a change, whether the price moved or the names of the plans did. So is a short line that no longer follows the same words, an item of a numbered list in another place, and a line of code. The items of a list without numbers may stand in any order, as HTML itself says of such a list: the tags of a post are often written in another one each time. Not so where one of them has an amount, or two say the same, since an item may then speak of the one before it, as `$20` does and "Not supported". A number that goes on from letters is part of a name and no amount, as in `Signature v3` or `mp3 files`.
- **Clocks are read by the moment they name.** "Last incident: 2 minutes ago" after "94 days ago" is a new incident. Times to come are read in the same way, such as "ends in 2 days" and "ends in 6 days 13:47:24". A line that is nothing but a time to the minute, such as `08 days: 06 hrs: 53 min`, names a moment when it falls or grows by as much as has passed between the two reads. Else it is how long something takes, and its change is told. So it is with days, such as `7 days`, but for a list that says how old each thing is, as in `13d`: where three such lines or more grew by the days that have passed, they are ages. The years beside a © do not count. webb knows such words in English, German, French, Spanish, Portuguese, Italian, Dutch, Chinese, Japanese and Korean, and tells the others as a change.
- **When the page was updated** does not count, in the line that says so and nothing else. A page may have that line again in the same words. Where two of them differ, both are the page's own when nine tenths of its text stand together, above both, below both or between them: the text has one, and what is around it the other. Where each of several things on a page has such a line, such as the models in a list, a new time is news.
- **Not listed** are characters that are not seen, the numbers of a list's items, tracking parameters in links, the host of a picture whose address is the same otherwise, since sites have several and take one or the other, and white space: also whether there is any between two texts, as in `$0 Free forever` and `$0Free forever`, since [the page's style can say so](reading.md#texts-that-stand-apart), which a plain request does not bring. Between two figures it parts two numbers, and counts.
- **A counter only grows.** `1,903 stars` after `1,900 stars` is a change like any other until it has shown that it goes on like that. A number that falls is told at once each time, since fewer seats left may be the last ones. So is a percentage, one in a line about money, one with decimals such as a version, one in an address, and whatever else changes in the line. What a [condition](#conditions) is about is told each time, too. To leave a counter out for good, name it in `exclude` or [`exclude_lines`](#what-its-user-leaves-out), or name what matters as [fields](extraction.md#fields).
- **Another address is a change:** a link to the newest release may say "Download" each time. It is told at once until it has shown that it goes on like that, and with anything else that is new in its place. A picture without words has nothing else to be known by, so its address is told each time. A value in an address, such as `DO117.B` in `?at_exp=DO117.B`, is compared as one word: what a site draws for each visitor says nothing where two reads have a piece of it in common. Where no address matters, leave [them out](reading.md#addresses-in-the-markdown).

Of values, what comes and goes and what names the same moment is left out in the same way, and an entry that only one of the two reads has, or lacks, waits for the next check. Of [pictures](screenshots.md#what-does-not-count) too, by their places, which are listed as `areas`.

### What its user leaves out

What webb sets aside has a reason that holds for every page, is listed, and is told after all when it lasts. That nobody cares how many people are looking at a hotel is no such reason: only who watches the page can know it. They say so with the [options of the page](reading.md#lines), `exclude` for elements and `exclude_lines` for lines with a text or a pattern:

```json
{"urls": ["https://example.com/hotel"], "page": {"exclude_lines": ["Last login:", "/\\d+ people are looking/"]}, "schedule": "every 1h"}
```

- **It is no part of what is compared:** never told, not in the difference around what is told, and not among what is `set_aside`. A page on which only such lines changed is `same`. What a condition is about, such as `page has 'sold out'`, is not found in them either.
- **`include_lines` is for the opposite:** only what is said of your region, your team or your model counts, and a page that says nothing of it yet is no error.
- **What was left out can be seen** before it matters. A [trial](api.md#monitoring) says of each text and each pattern how many lines have it, with the first of them, so that one which takes too much is noticed, and one that finds nothing too. It is not said at each check, where "no line today" is as good as "three".
- **Another option looks like no change.** When such options change, what the monitor holds is made again from the response it kept, as with [all that is made of a page](#on-a-server). Lines that come back into view are held as they were at the last change, and only what differs from them now is told.
- **Both reads are filtered** before they are compared, so what is left is [confirmed](../adr/0008-a-change-is-confirmed.md) as ever.

To see less of something without losing it, there are [conditions](#conditions): a change that meets none is recorded, and sent nowhere.

### The difference

```json
{
  "parts": [
    {
      "under": ["Pricing", "Pro"],
      "lines": [
        {"op": "removed", "text": "$20 a month", "words": [{"text": "$"}, {"text": "20", "changed": true}, {"text": " a month"}]},
        {"op": "added", "text": "$25 a month", "words": [{"text": "$"}, {"text": "25", "changed": true}, {"text": " a month"}]},
        {"op": "same", "text": "Unlimited projects"}
      ]
    }
  ],
  "added": 1,
  "removed": 1
}
```

- **`parts`** are the places in the Markdown that changed, with the headings they stand under and up to two lines around them. A line that took the place of one much like it comes right behind it, and `words` mark what differs.
- **`fields`** are the values that changed, with `name`, `before` and `after`, and `currency` where one is the price of a [product](products.md#in-a-monitor).
- **`entries`** are those of a list of which something is told, with `key`, `fields` and `op`: `added`, `changed` or `removed`. One that changed has under `before` the values that are others now, of those the [conditions](#conditions) are about. Those that meet no condition come last, with `held_back`.
- **`areas`** are the places of a screenshot that [look different](screenshots.md#the-difference).
- **`proxy`** is there when the page came through [another way out](refusals.md#in-a-monitor) than what it is compared with, with their names as `before` and `after`.
- **`added` and `removed`** count the lines, all of them. A difference holds at most 300 lines and about 60 KB, and `cut_count` says how many changes it leaves out. What [changes again and again](#what-does-not-count) in the same stretch as something new is not told later, so it is in the difference as well. When these are more than 20 lines beyond those around the news, as in another edition of the page, they are among what is left out, since they would bury the news. A long line or value is shortened around what changed, with `…` and `"cut": true`. The whole is in the page's content before and after.

People get the same as text, and `… and 12 more changes` at its end where it is shortened:

```text
Pricing > Pro
- $20 a month
+ $25 a month
  Unlimited projects
```

The difference is a shortest one (Myers, 1986), as `diff` shows it, found with a bound on the work, so that a page of 10 MB takes seconds, and at most a minute or so when it was made to take long. A page whose Markdown is larger is `failed` with the code `too_large`: it is read, but not compared. Where two texts have too little in common for that, a stretch is told as replaced whole: more than needed, and never less.

## Conditions

A monitor tells of every change. With `notify_when` it tells only of those that meet a condition:

```json
{
  "name": "laptop",
  "urls": ["https://example.com/laptop"],
  "page": {"fields": {"price": ".price", "stock": ".availability"}},
  "schedule": "every 1h",
  "notify": ["team"],
  "notify_when": ["price falls by 5%", "stock has 'In stock'"]
}
```

| Written | It is so when |
|---|---|
| `price below 500`, `price above 499.90` | The value is a number below this one, or above it |
| `price falls`, `price rises` | The number is lower than it was, or higher |
| `price falls by 5%`, `price rises by 10` | It is so by this much or more, a share or an amount |
| `stock has 'In stock'`, `version has '/^v2\./'` | The value has this [text or pattern](extraction.md#texts-and-patterns) |
| `stock lacks 'Sold out'` | It does not |
| `page adds 'Engineer'`, `page removes 'Engineer'` | A line with this text or pattern is [added to the page](#what-was-added), or taken from it |
| `page adds`, `page removes` | So is any line |
| `status changes` | The value is another one than before |
| `entry appears`, `entry leaves`, `entry changes` | An entry of a [list](#entries-of-a-list) is new, is not listed any more, or one of its values is another one |

- **One of the conditions is enough.** What must be so together is one condition: `price below 500 and stock has 'In stock'`.
- **It begins with the name** of a [field](extraction.md#fields), of a value of the page's [product](products.md#in-a-monitor), or of a field of the [entries](extraction.md#entries). `page` is the text of the whole page, for a monitor that compares its Markdown, and `entry` one of a list as a whole. A name with a space in it stands in quotation marks.
- **A text or a pattern is looked for** in the value, or in each line of the page, as a reader sees it: without the marks of the Markdown and the addresses of its links. It stands in quotation marks of either kind, and one that belongs to the text is written twice.
- A condition that cannot be meant, such as one about a field the monitor does not have, is refused when the monitor is written, and the message names it. There are at most 20, each of up to 1,000 characters.
- What it makes of a page can be [tried](api.md#monitoring) before the monitor is written: whether it is so now, and which number it takes.

### When one is met

- **When it comes to be so,** and again only after it was not. `price below 500` is met when the price comes below, and not by each change that follows. `price falls and price below 500` is met by each fall that ends there. A text that appears is `has`, one that goes is `lacks`, and a product that is back is `stock has 'In stock'`.
- **`falls` and `rises` count from the highest or the lowest number since the condition was last met,** and not from the last check. A price that falls by 1 % every day meets `falls by 5%` on the sixth day. One that rises from 100 to 120 and then falls to 113 meets it too.
- **By what both reads say.** Conditions look at a change once it is [confirmed](../adr/0008-a-change-is-confirmed.md). What a condition is about does not [wait](#what-does-not-count) for coming and going: a product that sells out and is back for the third time in a week is what its user waits for.
- **An entry or a page that is new** meets what is so of it, and nothing of it falls, rises or changes. When some of the [entries](#entries-of-a-list) meet a condition, these are told, and the others stand behind them with `held_back`.
- **What is so from the beginning** is not told, as nobody is told of a monitor's first check. The first change of each page says how its conditions stand. A condition that is added later begins with what the monitor holds then.
- A page that is gone, that cannot be read, or that can be read again is told of whatever the conditions say. While it cannot be read, nothing is judged, and the next comparison goes on from before.

### What was added

`page has 'Engineer'` asks what the page says, and is told once: when the first such line comes. On a list of jobs one stands there always, and the question is whether another one came. `page adds` and `page removes` ask what changed:

| | `page has 'Engineer'` | `page adds 'Engineer'` |
|---|---|---|
| "Engineer in Berlin" comes to a page without one | told | told |
| "Engineer in Munich" comes beside it | not told | told |
| "Engineer in Berlin" becomes "Engineer in Bonn" | not told | told |
| "Cook in Munich" comes beside it | not told | not told |

- **They are about the lines of the [difference](#the-difference):** those with `+` for `adds`, and those with `-` for `removes`, as the message shows them. What [does not count](#what-does-not-count) is neither, such as a line that only moved.
- **A line that changed is both,** one that went and one that came. Whether "Engineer, 80 %" was a new offer or the old one put differently, nobody can tell from the page, and too much is better than silence.
- **They are told each time,** as `falls` and `changes` are, and nothing is added while a page stays as it is. A page that is [new](#a-check) adds all that it says.
- **Without a text,** `page adds` is any news: for a page that only grows, such as a log of changes, or a list that drops its oldest line for each new one.
- **For the page only.** What becomes of a value is `changes`, `falls` or `rises`, and of an entry `entry appears` and `entry leaves`. Where a page is a list, [entries](#entries-of-a-list) say it better: they know a changed offer from a new one.

Compared in December 2026, from their documentation and, of changedetection.io 0.71.5, by trying it:

| | |
|---|---|
| changedetection.io | three switches for a watch, added, replaced and removed lines, which limit both what is told and where its trigger texts are looked for. Which of them a line is goes by how much it is like the one before, and its help advises to take "added" and "replaced" together, for a new line is easily taken for a replaced one |
| Distill | "Added text" and "Deleted text" as subjects of a condition beside "Text", and "Net added text", without what only moved |
| Visualping | words that are added, removed, or both |

webb has no "replaced", for which that advice is the reason, and what moved is never added. That a message shows only what was added is no option either: what went shows what the new line stands in place of.

### What is held back

A change that meets no condition, or that a language model judged [not to matter](#what-matters-in-words), is recorded like any other, with the page's content before and after and the response as it was served. It has `held_back`, and is sent nowhere. So the history has no gap, a program that reads along sees the change and why it was not sent, and a condition that turns out to be too narrow has cost messages and no evidence.

Every change of a monitor with conditions says under `conditions` what became of each:

```json
{
  "kind": "changed",
  "held_back": true,
  "conditions": [
    {"condition": "price falls by 5%", "met": false, "values": [{"name": "price", "before": "$1,299.00", "after": "$1,249.00", "number": 1249}]},
    {"condition": "stock has 'In stock'", "met": false, "values": [{"name": "stock", "before": "Sold out", "after": "Sold out"}]}
  ],
  "difference": {"fields": [{"name": "price", "before": "$1,259.00", "after": "$1,249.00"}]}
}
```

`before` is what the condition compares with, for `falls` and `rises` the highest or the lowest, and `number` what was taken from the new value. The price of a product has its `currency` beside it. The `difference` is that to the change before, held back or not. A condition about a list has in place of `values` an `entry_count`, which says how many of its entries meet it.

### Numbers

A number is taken from a value as people write it. `$1,299.00`, `1.299,00 €`, `CHF 1'299.–` and `1 299 kr` are all 1299.

- **Of a dot and a comma,** the last one begins the decimals, and the other groups the thousands. One that stands alone groups them when exactly three digits follow: `1.299` and `1,299` are 1299, while `12.5`, `0.299` and `1299.500` have decimals.
- **What a program wrote is taken as it is:** in an attribute or in JSON, `1.299` is 1.299.
- **There has to be one number.** Of several, the one beside a currency sign counts, as in `$20 for 12 months`, and one that is there twice is one.
- **Anything else is no number:** `Contact us`, `$20 – $30`, and what is shortened, such as `1.2k` or `2 million`.

A condition that needs a number and finds none cannot be judged, and webb says so: with a change of the kind `unclear`, whose `conditions` give the reason. It is told once, from the first check on, and again only after the condition could be judged in between. So it is when a value is not there any more. The number from before stays, and the next one is compared with it. So it is too when a text is so long, and an expression so hard to look for, that the page's `timeout` ends before it is known: "not found" would be a guess. Two cases are none:

- Another part of the condition is not so. `price below 500 and stock has 'In stock'` needs no price while the product is sold out.
- A page of a site, or an entry, never had such a value.

An entry that cannot be judged is told of with the others, once, since it may be one that was asked for.

### Why this form

Compared in December 2026, from their documentation:

| | A condition is | A fall is counted from | A change that meets none |
|---|---|---|---|
| changedetection.io | an object of a field, an operator and a value, all or any of them; for shops, separate settings for a lower and an upper price and a percentage | the check before, by its help; the original price, by its API's description | is skipped |
| Distill | a row of about 20 kinds, joined by and, or | the version before | is in the history, marked as not sent |
| Firecrawl | a sentence that a language model judges | | is `changed`, with the judgment beside it; no email is sent when all are judged to be noise |
| Visualping | a list of words, or a sentence that a language model judges | | |
| Huginn | an object of a path, a type of comparison and a value; all, or at least so many | | is dropped |
| Prometheus, for its alerts | an expression, `latency > 0.5` | what the expression says | is no alert; one is active for as long as the expression holds |

- **A text, as a [schedule](#schedules) is,** and the same on the command line, in a file and in a message, which quotes it. Objects could be checked by any JSON tool, but would need a second form wherever people write or read them.
- **Told when it comes to be so,** as Prometheus does, and not at each change for which it is so, as changedetection.io's conditions do. With those, a page that holds "In stock" is told of whenever anything else on it changes.
- **Not from the last check:** a value that moves in small steps would never meet a condition, and nobody would know. Nor from the first one: after a price has settled at 120, nobody waits for it to fall below 95.
- **Recorded and not told,** as Distill has it. Hiding the change would make "nothing was sent" and "nothing changed" look the same to whoever reads the history.
- **Any of the list, all within one.** That covers both without an option that says which.
- **Half a number is worse than none.** changedetection.io asks its user to pick the right element, and Distill for the number format. webb takes what can be read in one way only, but for one rule that has to choose: three digits after a lone dot or comma. Prices from a thousand on are common there, and numbers with three decimals rare. Every change shows the `number` that was taken.

## What matters, in words

Some wishes are no condition: "a price or what a plan includes changes; not new customer quotes". When the server has a [language model](language-models.md) of its user's, `notify_about` has it judge each change by such a sentence, and `notify_summary` has it put the change into a sentence or two for the message.

It judges changes that were found and confirmed without it, and says why. One that does not matter is [held back](#what-is-held-back). One that it cannot judge is sent, and so is one that meets a condition in `notify_when`. [language-models.md](language-models.md#a-monitor) says how, and what it is not to be trusted with.

## Schedules

A `schedule` is written in one of these forms, and read in the monitor's `timezone`, a name such as `Europe/Berlin`. Without one it is in UTC. webb brings the names along, for machines that do not know them.

| Written | Due |
|---|---|
| `every 30m`, `every 2h`, `every 1h30m` | after each such interval, from a minute to 30 days (`720h`) |
| `every 15m from 8:00 to 18:00 on weekdays` | so within these [hours](#hours). Either part may be left out: `every 1h on saturdays`, `every 5m from 22:30 to 6:00` |
| `daily at 9:00` | every day at this time, written from `0:00` to `23:59` |
| `weekdays at 9:00` | Monday to Friday |
| `mondays at 9:00`, `tuesdays and thursdays at 9:00` | on these days of the week, several of them joined by commas or `and` |
| `0 9 1 * *` | as a cron expression says: minute, hour, day of the month, month, day of the week |

Anything else is refused, with the form that was probably meant.

- **Cron fields** hold `*`, numbers, ranges (`9-17`), steps (`*/15`, `9-17/2`) and lists of these with commas. Months and days of the week may be written as `jan` and `mon`, and Sunday is 0 or 7. When both the day of the month and the day of the week are given, either is enough, as POSIX has it. `31` leaves out the months that have none. An expression that never comes, such as 31 February, is refused.
- **When the clocks change,** a time that is skipped is due the moment they have moved on, and one that comes twice is due the first time. An expression for every hour (`*/15 * * * *`) goes by the time that passes instead: it is due in both of the hours that look the same, and nothing is made up for the one that is missing. So is `every`, always.
- **Spreading:** checks due at the same moment are moved apart by the monitor's identity, always by the same amount, so that a restart changes nothing. Those of `every 30m` are spread over the 30 minutes. A time of day is kept to the minute: `daily at 9:00` is due at some second of 9:00.
- **After failures:** from the third failure in a row on, a page's checks move apart: to twice the interval, then four times, and so on, up to a day. They stay at times of the schedule, and return to all of them with the first success. A page that is `not_found` is looked for at every time of the schedule: its site is well and has answered, and whoever watches it waits for it to be there.
- **A site that asks to be left alone** (`rate_limited`) is left alone for as long as [a crawl does](crawling.md#order-and-limits). When it is one of a list and asks for more than two minutes, the check goes on without its pages, so that what changed on the others is told. They have failed until then, and are read with the next check after it.
- **A check that was missed,** because webb did not run or the monitor was paused, is made once, as soon as it can be.

The forms are few on purpose. When the clocks change, webb does what the `cron` of Linux systems does: a daily job that was skipped runs right after, and one whose time comes twice runs once. That is what a person means by "daily". Some libraries, such as the one Kubernetes uses, leave the skipped one out.

### After a failure that may pass

A connection that breaks says little of a page, and a page that is read once a day would not be known for a day because of it. So a page is read again after 5 minutes, and an hour after that, when it could not be read for one of these reasons:

- there was no answer or [parts of the page did not come](reading.md#when-a-page-is-ready) (`network`), or it took too long (`timeout`);
- webb had [too much else to do](reading.md#failures) (`busy`);
- the server had an error of its own (`http_error` with a status from 500 on);
- Chromium did not load the page (`browser`).

- **Only what comes sooner than the schedule** is added: a page that is read every 30 minutes is read again once, and one that is read every 5 minutes not at all. [Hours](#hours) hold for it too.
- **Only the pages that failed are read,** and a site from its start page when that one could not be read. The others wait for their time. Pages that failed within a minute are read together, 5 minutes after the last of them.
- **Nobody is told sooner.** Of the three failures in a row that are told, each is at a time of the schedule. A site that is down for an afternoon is no news to somebody who has it read once a day. Once a failure was told, the page is read at the times of the schedule only.

Compared in December 2026, from their documentation: Uptime Kuma has a number of retries, at an interval of their own, before it says that a service is down. That of changedetection.io and of Firecrawl's monitors names no reading before the next check.

### Hours

Behind an interval stand the hours in which checks are made, as in `every 15m from 8:00 to 18:00 on weekdays`: while a shop is open, while prices move, or while somebody is there to read the message.

- **They begin with the first time and end before the second.** `from 8:00 to 18:00` has its checks between 8:00:00 and 17:59:59. When the second is not the later one, they end on the next day: `from 22:00 to 6:00` is a night, and `from 18:00 to 0:00` an evening. The days are those on which the hours begin, so `from 22:00 to 6:00 on fridays` ends on Saturday morning.
- **The interval is counted from their beginning,** anew each time. The first check is made within one interval of it, [spread](#schedules) like all of them, and in the hours at the latest. So each time has at least one, also with `every 4h from 9:00 to 11:00`. An interval with hours or days is 24 hours at most.
- **When the clocks change,** they begin and end when the clocks show it, and count by the time that passes in between: a night is an hour shorter or longer. A time that is skipped or comes twice is taken as in `daily at`. Hours that are skipped whole, as `from 2:00 to 3:00` can be, are left out on that day.
- **Only in them:** a check that was missed waits for the next hours when they are over, and so does one that a site has put off with `Retry-After`. One that begins up to two minutes late, because the server is busy, is made still, and one that has begun goes on past their end.
- **Whatever the hours,** a monitor is checked when it is written, since its first check says what later ones are compared with, and when somebody [asks for it](api.md#monitoring).

What changes outside the hours is found by the first check in them. Messages come with checks, so nobody is told of anything in the night either, but for a delivery that is being [tried again](notifications.md#an-attempt).

They are part of the schedule's text, and not an option beside it. A cron expression says much of the same: `*/15 9-17 * * mon-fri` is every 15 minutes from 9:00 to 17:45. It cannot say hours that begin at 8:30 or go past midnight into a day that is not named, nor an interval such as 45 minutes. It also names times: all its checks come in the same minute, and one that was missed is made whenever webb runs again.

Compared in December 2026, from their documentation: changedetection.io has an object with seven days, each with a start and a duration in hours and minutes, and a time zone, beside the interval. Alertmanager has lists of times, days, months and years, whose times begin with the first and end before the second, as here. A night is two entries there. The CronJob of Kubernetes has cron, and a limit for how late a missed run may begin. One line that can be read aloud covers what they are used for with web pages; public holidays are in none of them.

## Telling a program

- **Webhook:** one [signed](notifications.md#webhooks) delivery for each change that is not [held back](#what-is-held-back). Those of a monitor arrive in order: one that is not answered with 2xx is tried again with [growing pauses](notifications.md#an-attempt) for three days, and those after it wait.
- **Reading along:** all changes have a number that only grows. A program asks for those after the last it has seen, and misses none. Those held back are among them, and say so.

## Telling a person

By email, Slack, Telegram, Discord, ntfy or Gotify, or by way of Apprise through [any other service](notifications.md#any-other-service). One check sends one [message](notifications.md#messages), however many pages changed. It holds the pages, the time and the differences themselves, shortened when long. With `notify_screenshot` it also [shows](screenshots.md#beside-a-change-of-what-a-page-says) where on the page a change is.

A monitor also says, once, that a page cannot be read any more, with the reason, and that it can be read again. So it does when a condition [cannot be judged](#numbers).

[notifications.md](notifications.md) says how a destination is named and what each gets.

## History

What a page said is stored with each change, as the response the site served and as the content compared, with [its pictures](screenshots.md#what-is-kept) where these are compared or [asked for](screenshots.md#beside-a-change-of-what-a-page-says), for as long as the monitor's `keep_days` says. Two are kept for longer:

- the last one of each page, since what it says there is what the monitor compares with;
- one that a [destination](notifications.md#what-is-still-to-be-told) is still to be told of, for a week.

**The changes of one monitor hold 500 MB at most,** as they are stored: compressed, and [pictures](screenshots.md#what-is-kept) as PNG. That is some 10,000 changes of texts, or 150 of long pages' pictures, also of those beside a text. A page that shows something else every minute would else fill a disk in days, whatever `keep_days` says. When there is more, the oldest changes are let go of what they hold before their time: the difference, the contents, the response, the pictures, and what conditions and a model said. The change stays in the list, with the address, the time, the kind and the title, and `"expired": true` says that the rest is gone. What a page says now always stays, and does not count.

## On a server

- Ten monitors are checked at a time, and one never twice at once. Five of the ten places are kept for monitors on their schedule. One that was written, or written again, is due at once and has its first read in the other five: a thousand of them from a file take an hour or more, and the news that is read every half hour does not wait for the last. Their pages are read under the same bound as those of [crawls](crawling.md#on-a-server). [Large](reading.md#limits) ones are read one at a time. They are compared one at a time too, and so are [pictures](screenshots.md#what-it-takes), since that takes as much memory.
- Second reads, and those of pages that were not found, are part of the check's crawl: they keep its spacing, its headers and what it knows of `robots.txt`.
- What a check finds is stored page by page, a page's state together with what changed. A check that the server's end interrupted is made again at the next start, and finds only what was not stored.
- When the options change that say what is made of a response (`formats`, `content`, `include`, `exclude`, `exclude_lines`, `fields`, `entries` and the like), and when webb is updated, what a page said is made again from the response that was kept. So neither looks like a change of the page, and one that happened meanwhile is told. Where the two reads of a change differed, what is held is what [both say](#what-is-compared), and the response is the second's. Then what that read said is kept as well, and what is held becomes another only where that response gives something else now.
- When those change that say how a site is asked (`headers`, `body`, `browser`, `actions` and the like), or a browser is there that was not, the site may answer something else. There is nothing to compare that with, so the monitor begins anew with the next read: nobody is told of a change, and the history has that read as `initial`. So it is with a screenshot when `full_page`, `include` or `exclude` changes, which no response can show again.
- When those change that say which pages belong to a site, the pages that no longer do are forgotten.
- When the machine's clock was ahead and is set right, what it had put off is due within the hour.
- For each destination the server keeps [the last change it was told of](notifications.md#what-is-still-to-be-told).
