# Values and entries

A page's Markdown is for reading. A program often needs one price, or the list of posts, and a monitor needs to compare exactly that. Two [options of a page](api.md#reading-a-page), `fields` and `entries`, give them by rules, so the same page always gives the same answer. To describe in words what is wanted, and have a language model find it, there is [`ask`](language-models.md#a-page-once). For what a shop sells and what it costs, [`product`](products.md) needs no rule. What they give stands in the answer under the same name, beside the formats, or alone when `formats` is left out.

Rules look at the whole page, as it was sent or as Chromium rendered it: a rule names its element itself, and a price may well stand in the page's head. `content`, `include`, `exclude` and the [lines](reading.md#lines) choose for the formats only, and are refused where no format is asked for. [Documents and feeds](documents.md) are looked at as the pages they become, and so is [Markdown](#markdown).

A page that holds scripts is read both ways, and the values decide [which reading is given](reading.md#the-fuller-answer).

## Fields

```json
{
  "url": "https://example.com/pricing",
  "fields": {
    "price": ".plan-pro .price",
    "buy": ".plan-pro a@href"
  }
}
```

gives `"fields": {"price": "$20", "buy": "https://example.com/buy/pro"}`.

- A field is a [selector](#selectors). With `@` and a name after it, it takes that attribute of the element and not its text: `a@href`.
- With a [pattern](#texts-and-patterns) behind it, it takes [a part](#a-part-of-a-value) of what is there: `"h1 /v([\d.]+)/"`.
- Or it is an object: `selector`, `attribute`, a [`path`](#json) into JSON, `match` for the pattern, `all` and `required`. `"a@href"` is short for `{"selector": "a", "attribute": "href"}`.
- A value is the text a reader sees in the first element that matches, with its white space collapsed, or that element's attribute. An address is made absolute. Spaces of no width and soft hyphens at the end of a word are left out: the link of a heading to itself often has such a one for its text, and "Version 2" would not end with its number.
- With `all`, it is the list of what every element that matches has, or every place its path leads to: `{"selector": ".tag", "all": true}` gives `["News", "API"]`. Those that hold nothing, or do not have its pattern, are left out.
- A field is `null` when nothing matches or the match holds nothing. When a `required` one is, or all of them are, the read fails as `empty`: the page changed its form, or the rule is wrong.

| On the page | Its rule |
|---|---|
| The address of a link or an image | `a@href`, `img@src`. An image that is loaded late gives the address it will have |
| `<meta itemprop="price" content="20">` | `[itemprop=price]@content` |
| `<time datetime="2026-12-01">today</time>` | `time@datetime` |
| `<li data-price="20">` | `li@data-price` |
| What a form's `<input>` holds | `input[name=amount]@value` |
| The choice of a `<select>` | `select option[selected]` |
| A cell of a table, by its row | `tr:has(th:contains("Price")) td` |
| The number in "128 in stock at 3 shops" | [`.stock /(\d+) in stock/`](#a-part-of-a-value) |
| Every tag of a post, every image of a product | `{"selector": ".tag", "all": true}`, `{"selector": ".gallery img", "attribute": "src", "all": true}` |
| What occurs many times and has values of its own, such as a table's rows | [Entries](#entries) |

An attribute is what the page's HTML says. What a script or a visitor has typed or chosen since is not in it. It is in the text of a [text area](reading.md#text-areas).

### A part of a value

Often the element says more than the value: "Release v2.4.1 (stable)", "128 in stock at 3 shops". A [pattern](#texts-and-patterns) behind the selector takes a part of it:

```json
{
  "fields": {
    "version": "h1 /v([\\d.]+)/",
    "stock": ".availability /(\\d+) in stock/",
    "thread": "a.title@href /item\\?id=(\\d+)/"
  }
}
```

gives `{"version": "2.4.1", "stock": "128", "thread": "4711"}`.

- **The value is what the group matches,** the part in parentheses, or all that the pattern matches where it has none. It can have one group. Others that hold it together are written `(?:…)`.
- **It looks at the value** that the rule would give without it: a text with its white space collapsed, an attribute, an address in full. Of JSON it looks at the text, and at anything that is none as JSON writes it.
- **In the first element that matches, and in no other,** but for `all`. `.price /([\d.]+) €/` gives nothing when the price of a sold-out lamp makes way for "Sold out", and not the price of the next lamp on the page. An element is found by its text with `:contains`: `p:contains("Version") /Version ([\d.]+)/`.
- **When it is not there,** the field holds nothing, with all that [follows](#fields): it is `null`, and a failure where it is `required` or no field holds anything. The failure says in which text the pattern was looked for.
- Of [entries](#entries) it takes a part in the same way: `"points": ".score /\\d+/"`, or `"/\\d+/"` for the text of the entry itself. As an object it is `match`: `{"path": "tag_name", "match": "/v(.+)/"}`.

A selector has a slash only in quotation marks or behind a backslash, so the first one elsewhere begins the pattern.

### Texts and patterns

webb looks for a text in many places: in [lines](reading.md#lines) that count or do not, in the [conditions](monitoring.md#conditions) of a monitor, and in a value. It is written in one way in all of them, as a text or as a pattern between slashes:

| | Is found where a line or a value has |
|---|---|
| `Sold out` | this text, in capital or small letters, whatever white space is between its words |
| `/\d+ people/` | what this [regular expression](https://github.com/google/re2/wiki/Syntax) describes, anywhere in it |
| `/sold out\|gone/i` | the same, in capital or small letters |

- **All between the first and the last slash is the pattern,** so a slash within it needs no backslash: `/https://[a-z]+/`. Of what other languages write behind the last one, webb knows only the `i`, and refuses the others: it looks at one line at a time and for the first match, so they would say nothing.
- **A text with the signs of a pattern in it,** such as `\d+ people`, is refused, with how to write it: it would be looked for as it is, and never found.
- **It is matched against what a reader sees.** `^` and `$` are the beginning and the end of the line or the value.
- **They are Go's,** in the syntax of RE2, without lookahead and references back. That is what bounds them: the time one takes grows with the text and no faster, whoever wrote either. A pattern has at most 1,000 characters, and 10,000 instructions once `{1000}` and the like are written out, and it ends with the page's [`timeout`](reading.md#limits).

Addresses are the exception: [`include_paths` and `exclude_paths`](crawling.md#which-addresses-belong) are patterns always, and stand without slashes, of which addresses are full. Each has at most 2,000 characters, and all of one crawl have 100,000 instructions together: a thousand patterns with `{1000}` in them would take the memory of the whole server.

### Selectors

`fields`, `entries`, `include` and `exclude` take the selectors of CSS, and beside them `:contains("text")`, which matches an element by its text, in any case. `:has(selector)` matches an element by what is in it, or directly in it or behind it, as in `li:has(> time)` and `h2:has(+ table)`, and as in CSS holds no other `:has()`. `:is(h2, h3)` matches what one of the selectors in it does, and `:not(h2, h3)` what none of them does.

An address in a selector may be written as the page's HTML has it or in full: `a[href^="/blog/"]` finds the same link as `a[href^="https://example.com/blog/"]`. The first is what one sees in the page's source, and the second holds when a site begins to write its links another way.

What `wait_for`, an [action](actions.md) or a [screenshot](screenshots.md) names is looked for by the browser. It knows addresses only as the page has them, and does not know `:contains`, so that is refused there.

Matching has a bound, whatever a page's author made of the page. Trying every way through an element's ancestors takes seconds for one selector of four steps on a page nested 500 deep, and minutes for five. webb goes through what surrounds an element once, however many steps there are, and the page's `timeout` ends what is still long. The library for selectors says only what a single element must be.

## Entries

```json
{
  "url": "https://example.com/blog",
  "entries": {
    "selector": ".post",
    "key": "url",
    "fields": {
      "title": "h2",
      "url": "a@href",
      "date": "time"
    }
  }
}
```

gives `"entries"`, a list with these fields for each element that matches, in the page's order.

- Fields are looked for within the element. One without a selector is of the element itself: `"@href"` where each entry is a link, and `{}` for its text.
- `key` names the field, or the list of fields, that tell one entry from another. Without it, all of them together do, and a [monitor](monitoring.md#entries-of-a-list) takes an entry with another price for another entry. An entry without its key fails the read as `empty`, and so does one without a `required` field.
- Entries that share a key are all given, and a [warning](reading.md#warnings) says how many there are: the key may be the wrong one.
- A list without entries fails as `empty`, unless `allow_empty` says that it may be.

### Lists made of headings

A log of changes, release notes or a price list often has no element around an entry: a heading stands there, and what belongs to it follows. Two marks in a rule read such a page:

```html
<h2>December 2026</h2>
<h3>Version 2.1</h3> <p>Exports are faster.</p> <ul><li>CSV</li><li>JSON</li></ul>
<h3>Version 2.0</h3> <p>A new editor.</p>
```

```json
{
  "entries": {
    "selector": "h3",
    "section": true,
    "key": "version",
    "fields": {
      "version": "h3 /[\\d.]+/",
      "month": {"selector": "h2", "above": true},
      "text": ""
    }
  }
}
```

gives `{"version": "2.1", "month": "December 2026", "text": "Version 2.1 Exports are faster. CSV JSON"}` and the same of 2.0.

- **`section`, of the entries:** an entry is the element that matches and all that follows it, up to the next one that matches. A heading, or an element that holds one, also ends before a heading of a higher level, so that the last version of November does not go on into October. The last entry ends with the element that all of them are in, before the page's footer. Fields are looked for in the whole of it, and one without a selector is its text.
- **`above`, of a field:** the value is not in the entry but over it: of the last element that matches among those that begin before the entry. It is the day over a list of changes, the department over its job offers, the row that names a group within a table, or an attribute of an element around the entry. It works for entries of any kind that are elements, so a day's items are entries as well: `{"selector": "main li", "fields": {"day": {"selector": "h3", "above": true}, "text": ""}}`. An entry above which there is none has `null`.

`section` is not for JSON, and [`above` is](#json).

### Lists that need no rule

`"entries": {}` gives what a feed, a sitemap or an [`llms.txt`](https://llmstxt.org) lists, with those of these fields that it says:

| List | Fields | Key |
|---|---|---|
| RSS, Atom and JSON feeds | `id`, `url`, `title`, `author`, `tags`, `published`, `modified`, `description` | `id`, or else `url`, or else `title` and `published` |
| Sitemap | `url`, `modified` | `url` |
| `llms.txt` | `url`, `title`, `description`, `section` | `url` |

- `description` is text: a feed's summary of the entry, or its content when there is none. Times are as the list writes them. `tags` is a list, of what a feed calls categories or subjects.
- An index of sitemaps lists sitemaps, and these are its entries.
- `llms.txt` is known by its form and not by its name: Markdown or plain text that begins with a heading. Its entries are the list items that begin with a link, and `section` is the heading of the second level they stand under.
- `key` may name others of these fields, for a feed that gives its entries a new identifier each time.
- Any other response fails as `unsupported_type`, `allow_empty` or not.

## Markdown

Many logs of changes and lists of models are Markdown files, and many sites offer their documentation as such beside the page. Rules look at the page that GitHub shows of one, with its tables and task lists: `# Changes` is an `h1`, an item a `li`, a cell a `td`. Elements that stand in the text, such as `<Update label="2 March">` in documentation, are elements there as well, and a table's columns are found by `td:nth-child(2)`.

- **Plain text is read so too,** since many servers call a Markdown file `text/plain`.
- **What is said about a file in front of it,** between two lines of hyphens, is for the program that makes the site, and left out.
- **Only rules look at it so.** The [Markdown](reading.md#formats) of such a response is its own text.
- A text of more than 4 MB fails as `too_large`, and so does one whose tables, links by name or lists in one another make much more of it than it is.

A table of prices in a file is a list of entries:

```json
{
  "url": "https://raw.githubusercontent.com/example/docs/main/models.md",
  "entries": {"selector": "tr:has(td)", "key": "model", "fields": {"model": "td:nth-child(1)", "price": "td:nth-child(2)"}}
}
```

The text is read by [goldmark](https://github.com/yuin/goldmark) (MIT), which follows CommonMark and GitHub's additions, uses nothing beside Go's standard library, and also makes [the website](website.md#how-it-is-made). Compared with it in December 2026, gomarkdown follows neither exactly, and blackfriday is no longer kept up. goldmark cannot be interrupted either, so webb has it ask before each paragraph and each bracket whether there is time, and counts what it would build before it does ([why](reading.md#why-a-total)).

## JSON

For a response that is JSON, whatever type the server names, `path` stands where `selector` does: names and positions with dots between them, as in `data.items` or `offers.0.price`.

```json
{
  "url": "https://api.example.com/releases",
  "entries": {"path": "data.items", "key": "id", "fields": {"id": {"path": "id"}, "version": {"path": "version"}}}
}
```

- Positions are counted from 0. `*` stands for every name or position. A field takes the first value a path leads to, or with `all` a list of them, and entries take all.
- An empty `path` is the whole document. A dot, a star or a backslash that belongs to a name has a backslash before it: `models.v1\.5.price`, which JSON writes as `"models.v1\\.5.price"`.
- A value is given as the JSON has it: a text, a number, a list or an object. `null` and an empty text are nothing.
- The entries are the items of the list that `path` leads to. What it leads to that is no list is an entry itself, since many sources write a list of one that way. A path that leads nowhere fails as `empty` even with `allow_empty`: an empty list is still there.
- **`above`, of a field:** the value is not in the entry but around it, in the nearest object that has something at `path`. A price list that names its models by their makers, `{"acme": {"name": "Acme", "models": {"m1": {"price": 2}}}}`, has the entries `*.models.*` with the field `{"path": "name", "above": true}`.

### JSON within a page

Many frameworks leave a page's data in it as JSON, often with more than the page shows, and pages describe themselves to search engines in JSON-LD. `selector` and `path` together lead there:

```json
{"rating": {"selector": "script[type='application/ld+json']", "path": "aggregateRating.ratingValue"}}
```

- The first element that matches, holds JSON and has something at `path` gives the value, so it does not matter which of a page's scripts describes the product. Where they are parts of one, the path is `@graph.*.aggregateRating.ratingValue`. A price, its currency and whether a product can be had are in many forms there, and [`product`](products.md) knows them.
- With `attribute`, the JSON is read from there: `{"selector": "#app", "attribute": "data-page", "path": "props.price"}`.
- `entries` takes a `selector` and a `path` too, and its fields are then paths: `{"selector": "#__NEXT_DATA__", "path": "props.pageProps.posts", "fields": {"title": {"path": "title"}}}`.
- A script that assigns its data to a variable is a program and not JSON. What it builds is on the page as Chromium renders it.

## Limits

Up to 100 fields, and 100 more of entries; a selector or a path of up to 2,000 characters, a path of up to 100 parts, a [pattern](#texts-and-patterns) of up to 1,000 characters; 100,000 entries, and 32 MB of names and values. A page that gives more fails as `too_large`: a list is not cut short without a word. Of Markdown, there are [limits of its own](#markdown). [The page's own limits](reading.md#limits) and its `timeout` hold here too. A value, a name in it and a text of an entry hold only the [characters a text needs](reading.md#characters), also where JSON writes others as `\u001b`.

A rule that cannot be meant, such as a selector that is none, a key that no field has, or paths beside selectors that would need the response to be both JSON and HTML, is an `invalid_request` before anything is read.

## Why these rules

Firecrawl's `parse`, ScrapingBee's `extract_rules`, Crawl4AI 0.9 and changedetection.io, all as documented in December 2026, take values by rules too.

- **`a@href`** is how Firecrawl and ScrapingBee write an attribute too. An `@` has no meaning in a selector outside quotation marks, so nothing is hidden by it.
- **No XPath.** All of them but Firecrawl take it beside CSS. What it adds to CSS is finding an element by its text, by what is in it or by what stands before it, and reaching an attribute, and `:contains`, `:has`, `above` and `@` do that. It has no way to say that an entry is a heading with what follows it, which takes a program there and is `section` here. A second language would do the same things twice.
- **One way to write a pattern,** and the slashes tell it from a text. changedetection.io writes it so too, in the fields for lines, and as `contains_regex` in conditions; urlwatch has a filter for each, `grep` beside `grepi`, `re.sub` and `re.findall`; Distill has "contains" and "matches regular expression" side by side; and webb would need a second verb, or a second option, in each place. The `i` is said, as in JavaScript and Perl. changedetection.io ignores it for lines and always looks in any case, so `/IT/` finds "with".
- **A part, and no filter behind the filter.** urlwatch chains its filters, `css`, then `html2text`, then `re.sub`, then `shellpipe`, into a program that its user has to run in his head. Nearly all that people take from such chains is one part of one value, which one pattern says. What replaces, joins or computes is a program, and the program that asks can do it better.
- **Paths, not JSONPath or jq,** which changedetection.io takes. A rule points at a value. What computes one is a program, with its own errors, limits and risks, and the program that asks can do it better.
- **JSON within a page is named.** changedetection.io looks through all the JSON of a page and takes the first match. Here the selector says which element is meant, so a value cannot come from somewhere else.
- **The whole page.** Firecrawl looks in what is left after its choice of the main content. A page that is laid out anew would then lose a value that is still there.

## In a monitor

A monitor compares what its rules give ([monitoring.md](monitoring.md#what-is-compared)), so a rule is tried with `webb scrape` before it is monitored.
