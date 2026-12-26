# Values and entries

A page's Markdown is for reading. A program often needs one price, or the list of posts, and a monitor needs to compare exactly that. Two [options of a page](api.md#reading-a-page), `fields` and `entries`, give them by rules, so the same page always gives the same answer. To describe in words what is wanted, and have a language model find it, there is [`ask`](language-models.md#a-page-once). For what a shop sells and what it costs, [`product`](products.md) needs no rule. What they give stands in the answer under the same name, beside the formats, or alone when `formats` is left out.

Rules look at the whole page, as it was sent or as Chromium rendered it: a rule names its element itself, and a price may well stand in the page's head. `content`, `include` and `exclude` choose for the formats only, and are refused where no format is asked for. [Documents and feeds](documents.md) are looked at as the pages they become.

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
- Or it is an object: `selector`, `attribute`, a [`path`](#json) into JSON, and `required`. `"a@href"` is short for `{"selector": "a", "attribute": "href"}`.
- A value is the text a reader sees in the first element that matches, with its white space collapsed, or that element's attribute. An address is made absolute.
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
| What occurs many times, such as a table's rows | [Entries](#entries) |

An attribute is what the page's HTML says. What a script or a visitor has typed or chosen since is not in it. It is in the text of a [text area](reading.md#text-areas).

### Selectors

`fields`, `entries`, `include` and `exclude` take the selectors of CSS, and beside them `:contains("text")`, which matches an element by its text, in any case. `:has(selector)` matches an element by what is in it, and as in CSS holds no other `:has()`.

`wait_for` is looked for by the browser, which does not know `:contains`, so it is refused there.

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
- Entries that share a key are all given, and `warning` says how many there are: the key may be the wrong one.
- A list without entries fails as `empty`, unless `allow_empty` says that it may be.

### Lists that need no rule

`"entries": {}` gives what a feed, a sitemap or an [`llms.txt`](https://llmstxt.org) lists, with those of these fields that it says:

| List | Fields | Key |
|---|---|---|
| RSS, Atom and JSON feeds | `id`, `url`, `title`, `author`, `published`, `modified`, `description` | `id`, or else `url`, or else `title` and `published` |
| Sitemap | `url`, `modified` | `url` |
| `llms.txt` | `url`, `title`, `description`, `section` | `url` |

- `description` is text: a feed's summary of the entry, or its content when there is none. Times are as the list writes them.
- An index of sitemaps lists sitemaps, and these are its entries.
- `llms.txt` is known by its form and not by its name: Markdown or plain text that begins with a heading. Its entries are the list items that begin with a link, and `section` is the heading of the second level they stand under.
- `key` may name others of these fields, for a feed that gives its entries a new identifier each time.
- Any other response fails as `unsupported_type`, `allow_empty` or not.

## JSON

For a response that is JSON, whatever type the server names, `path` stands where `selector` does: names and positions with dots between them, as in `data.items` or `offers.0.price`.

```json
{
  "url": "https://api.example.com/releases",
  "entries": {"path": "data.items", "key": "id", "fields": {"id": {"path": "id"}, "version": {"path": "version"}}}
}
```

- Positions are counted from 0. `*` stands for every name or position. A field takes the first value a path leads to, and entries take all.
- An empty `path` is the whole document. A dot, a star or a backslash that belongs to a name has a backslash before it: `models.v1\.5.price`, which JSON writes as `"models.v1\\.5.price"`.
- A value is given as the JSON has it: a text, a number, a list or an object. `null` and an empty text are nothing.
- The entries are the items of the list that `path` leads to. What it leads to that is no list is an entry itself, since many sources write a list of one that way. A path that leads nowhere fails as `empty` even with `allow_empty`: an empty list is still there.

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

Up to 100 fields, and 100 more of entries; a selector or a path of up to 2,000 characters, a path of up to 100 parts; 100,000 entries, and 32 MB of names and values. A page that gives more fails as `too_large`: a list is not cut short without a word. [The page's own limits](reading.md#limits) and its `timeout` hold here too. A value, a name in it and a text of an entry hold only the [characters a text needs](reading.md#characters), also where JSON writes others as `\u001b`.

A rule that cannot be meant, such as a selector that is none, a key that no field has, or paths beside selectors that would need the response to be both JSON and HTML, is an `invalid_request` before anything is read.

## Why these rules

Firecrawl's `parse`, ScrapingBee's `extract_rules`, Crawl4AI 0.9 and changedetection.io, all as documented in December 2026, take values by rules too.

- **`a@href`** is how Firecrawl and ScrapingBee write an attribute too. An `@` has no meaning in a selector outside quotation marks, so nothing is hidden by it.
- **No XPath.** All of them but Firecrawl take it beside CSS. What it adds to CSS is finding an element by its text, by what is in it, and reaching an attribute, and `:contains`, `:has` and `@` do that. A second language would do the same things twice.
- **Paths, not JSONPath or jq,** which changedetection.io takes. A rule points at a value. What computes one is a program, with its own errors, limits and risks, and the program that asks can do it better.
- **JSON within a page is named.** changedetection.io looks through all the JSON of a page and takes the first match. Here the selector says which element is meant, so a value cannot come from somewhere else.
- **The whole page.** Firecrawl looks in what is left after its choice of the main content. A page that is laid out anew would then lose a value that is still there.

## In a monitor

A monitor compares what its rules give ([monitoring.md](monitoring.md#what-is-compared)), so a rule is tried with `webb scrape` before it is monitored.
