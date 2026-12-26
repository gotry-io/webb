# Values and entries

A page's Markdown is for reading. A program often needs one price, or the list of posts, and a monitor needs to compare exactly that. Two [options of a page](api.md#reading-a-page), `fields` and `entries`, give them by rules, without a language model ([ADR 0007](../adr/0007-optional-language-models.md)), so the same page always gives the same answer. What they give stands in the answer under the same name, beside the formats, or alone when `formats` is left out.

## Fields

```json
{
  "url": "https://example.com/pricing",
  "fields": {
    "price": ".plan-pro .price",
    "buy": {"selector": ".plan-pro a", "attribute": "href"}
  }
}
```

gives `"fields": {"price": "$20", "buy": "https://example.com/buy/pro"}`.

- A field is a selector, or an object with a `selector`, the `attribute` to take instead of the text, and `required`.
- A value is the first match's text with its white space collapsed. An address is made absolute.
- A field that matches nothing is `null`. When a `required` one does, or all of them, the read fails as `empty`: the page changed its form, or the rule is wrong.

## Entries

```json
{
  "url": "https://example.com/blog",
  "entries": {
    "selector": ".post",
    "key": "url",
    "fields": {
      "title": "h2",
      "url": {"selector": "a", "attribute": "href"},
      "date": "time"
    }
  }
}
```

gives `"entries"`, a list with these fields for each element that matches, in the page's order.

- `key` names the field or fields that tell one entry from another. An entry without its key fails the read as `empty`.
- **What is a list already needs no rule.** `"entries": {}` gives the entries of an RSS, Atom or JSON feed, the addresses of a sitemap, and the links of an `llms.txt`, each with its own key: the feed's identifier or the address.
- A list without entries fails as `empty`, unless `allow_empty` says that it may be.

## JSON

For a response that is JSON, `path` stands where `selector` does: names and positions with dots between them, as in `data.items` or `offers.0.price`. An empty `path` is the whole document.

## In a monitor

A monitor compares what its rules give ([monitoring.md](monitoring.md#what-is-compared)), so a rule is tried with `webb scrape` before it is monitored.
