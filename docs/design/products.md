# Products

What a product costs and whether it can be had is what pages are watched for most. Shops say both twice: for people, in a form of their own, and for search engines, in the words of [schema.org](https://schema.org/Product). `product` takes it from there, so that no shop needs a rule of its own:

```json
{"url": "https://shop.example.com/lamp", "product": true}
```

gives

```json
"product": {"name": "Desk lamp Arc", "price": 64, "currency": "EUR", "availability": "in stock"}
```

It is an option of a page beside [`fields` and `entries`](extraction.md), and is there wherever they are: for a page, a crawl and a monitor, with `--product` on the command line. Its values always have these names, so a monitor's [conditions](#in-a-monitor) can be about them.

| Value | |
|---|---|
| `name` | The product's name |
| `price` | A number: what it costs now. The lowest, when its variants or offers cost different amounts |
| `price_to` | The highest then. So a price that is not the whole truth always says so |
| `currency` | As the page names it, by the three letters of ISO 4217 |
| `availability` | One of [these words](#availability) |

What the page does not say is not there.

## Where it is read

What a shop's page says for machines is looked for in this order:

1. **JSON-LD,** in each `script` of the type `application/ld+json`: a list, a `@graph`, one thing alone, or the `mainEntity` of a page. A thing that is only named by its `@id` is looked up on the page.
2. **Microdata,** the [attributes](https://html.spec.whatwg.org/multipage/microdata.html) `itemscope`, `itemtype` and `itemprop` of the page's elements.
3. **Open Graph:** `product:price:amount` or `og:price:amount`, their `currency`, `product:availability` or `og:availability`, and `og:title`.

Each value is that of the first of these that says it, and a price comes with its own currency. So a shop that gives the price in JSON-LD and the availability only in Open Graph has both. Microdata beside JSON-LD count when they are of the [same product](#whose-page-it-is).

**Nothing is taken from the page's words.** "Only 3 left" and "$20" beside a picture are for people, and which of the prices on a page is the product's is a guess. Where a shop says nothing for machines, or says it wrongly, [`fields`](extraction.md#fields) name the element.

A page with scripts is read [both ways](reading.md#two-ways-to-read), and each of the five values that is there counts as one for [the fuller answer](reading.md#the-fuller-answer). Most shops send this data with the page. Some have a script write it, and then only Chromium's answer has it.

### When there is none

The read fails as [`empty`](reading.md#failures), and says which it is:

- the page describes no product for machines, or its JSON-LD is no JSON;
- it describes several and [none as its own](#whose-page-it-is), as a list of products does;
- it names a product, and neither a price nor an availability;
- its offers are in several currencies, and nothing says which one is this page's.

"No price" is never given as if it were a price. A page that says one of the two and not the other is read, and has only that: many shops drop the price of what is sold out.

## Whose page it is

A page can describe more than the product it is about: variants, what others bought, a list. In this order:

1. **Products of a list are not the page's own,** as in an `ItemList` or an `OfferCatalog`. Nor are those that a product names as related to it or similar.
2. **The product whose address is the page's** is its own: by its `url`, its `@id`, or the `url` of an offer or a variant of it. Compared are host and path, with the page's address after redirects and with its `canonical` one. What the product's address has behind a `?` has to be in the page's too, so that `?variant=2` finds the second. There the address counts that was asked for: the scripts of many shops write the variant they show first into the page's address, another one once this one is sold out, and its price is not the product's.
3. **One that gives no address,** when none has the page's. One alone is the page's whatever its address: shops write there that of another language, or a shorter one.
4. **The same product described twice** is one: by a number (`sku`, `gtin`, `mpn`), its `@id` or its name. Apps for ratings add such a second description. The first with a price counts. With the same name and another number, or in one `ProductGroup`, they are [variants](#variants-and-offers) of it.

When several are left, the read fails. With any of them, webb would now and then tell the price of something else.

A `Product` and a `ProductGroup` are products. When a page has neither, whatever else has `offers` is taken, such as a `Book`, a `Car` or an `Event` with its tickets.

## Variants and offers

A lamp in three colors is one product with several prices and several stocks. Shops write that in four ways: a `ProductGroup` with `hasVariant`, a `Product` with a list of offers, an `AggregateOffer` with `lowPrice` and `highPrice`, or a `Product` for each variant.

- **An address that names a variant gives this one,** where the shop's data has addresses for them, as those of Shopify and WooCommerce mostly do: `…/lamp?variant=2` gives the price and the availability of the second, and its name if it has one. Variants with a page of their own, at another path, are left out in the same way. What the page says elsewhere of the product as a whole, as in Open Graph, is not said of the variant then. A short link that leads to a variant gives the whole product: ask for the address it leads to.
- **Otherwise the values are of the whole product.** `price` is the lowest and `price_to` the highest, of those that are in stock if any is: "from 10, in stock" is true only if what costs 10 can be had. `availability` is the best that any has, so "in stock" means that one of them is. When the variants differ, a [warning](reading.md#warnings) says so.

To follow one size or color, open it in a browser and take the address it shows.

## Prices

What a price is written as decides what it is:

| Written | Is read as |
|---|---|
| `1299`, `1299.00`, `"1299.00"`, `"29.9500"` | the number, as [schema.org](https://schema.org/price) has it: a dot begins the decimals, and nothing groups the thousands |
| `"1.299,00"`, `"1,299.00"`, `"1 299 kr"`, `"€ 12,50"` | the number people [read there](monitoring.md#numbers): 1299 three times, and 12.5 |
| `"1.299"` | 1.299, by schema.org's rule. In Open Graph and in an element's text, which are written for people, 1299 |
| `"1,299"` | 1299. For schema.org a comma begins no decimals |
| `"$10 – $20"`, `"Call us"`, `-5` | nothing. There is no `price`, and a warning repeats what was written |

The third and the fourth can be read in two ways that differ by a factor of a thousand. So a warning says what was written and how it was read, unless the currency has three decimals, as the Kuwaiti dinar does.

- **What counts is the price now.** In `priceSpecification`, prices that are crossed out or recommended (`StrikethroughPrice`, `ListPrice`, `MSRP` and the like) and those for members (`validForMemberTier`) are passed over, and the regular one where there is another. In Open Graph, `product:sale_price:amount` goes before the regular one.
- **0 is a price,** since some things cost nothing.
- **It is the price for whoever asks.** Shops choose the country, the currency and the tax by where a request comes from, or by a cookie. webb's server sees the price for the place it runs in.

## Availability

| schema.org | `availability` |
|---|---|
| `InStock` | `in stock` |
| `LimitedAvailability` | `in stock, limited` |
| `OnlineOnly` | `in stock, online only` |
| `InStoreOnly` | `in stock, in stores only` |
| `PreSale` | `pre-sale` |
| `PreOrder` | `pre-order` |
| `MadeToOrder` | `made to order` |
| `BackOrder` | `back order` |
| `Reserved` | `reserved` |
| `OutOfStock` | `out of stock` |
| `SoldOut` | `sold out` |
| `Discontinued` | `discontinued` |

- **What can be had now holds "in stock",** and nothing else does. So `availability has 'in stock'` is the question whether it can be bought.
- Of the variants of a product, the best is the first in this table that one of them has.
- A shop's `https://schema.org/InStock`, `InStock`, `instock` and `in stock` are the same. A word that schema.org does not have gives no `availability`, and a warning repeats it.
- When one of the variants has none and no other can be bought, nothing is said: it may be the one that can.

## In a monitor

```yaml
monitors:
  lamp:
    urls: [https://shop.example.com/lamp]
    page:
      product: true
    schedule: every 1h
    notify: [phone]
    notify_when:
    - price falls by 5%
    - availability has 'in stock'
```

The five values are compared as [fields](monitoring.md#what-is-compared) are, and [conditions](monitoring.md#conditions) name them in the same way:

| | |
|---|---|
| `price falls by 5%`, `price below 50` | it became cheaper |
| `availability has 'in stock'` | it is in stock again. It is told when it comes to be so, and not while it is |
| `price below 50 and availability has 'in stock'` | both together, whichever comes last |
| `price below 50 and currency has 'EUR'` | it costs so little in this currency, for a shop that [changes it](#prices) |

- **A message has the currency** behind the number: `price falls by 5%: 64 → 48 EUR`. For a program it stands beside the values, as `currency`.
- **A price in another currency** neither fell nor rose: `falls` and `rises` begin anew with it, and `price changes` is so. The change itself is told like any other. What is sold out often has no price: one that is back and costs 48 fell from the 64 it cost before.
- **A condition on what the page does not say** cannot be judged, and webb [says so](monitoring.md#numbers) once: "in stock" would otherwise be waited for forever on a page that never says it. While another part of the condition is not so, nothing is missing: `price below 50 and availability has 'in stock'` needs no price while the lamp is sold out.
- **A field of the same name** stands in the place of a value: with `"fields": {"price": ".price"}` beside `product`, the monitor's `price` is what this selector finds. That is for a shop whose data is wrong in one point.
- Of a site, each page that describes a product is watched. The others are an `error`, of which nobody is told.

## Bounds

[Those of a page](reading.md#limits) hold, and its `timeout` ends the search. Things are followed 20 deep into each other, which no product reaches. Up to 100,000 of the things that a page says are looked at, enough for a product with 10,000 variants, and a page that says more fails as `too_large`. A text of more than 2,000 bytes is no name, address or price, and is passed over.

## Why this form

Compared in December 2026, from their documentation:

| | Reads | Variants | When it does not know |
|---|---|---|---|
| Firecrawl, `product` | JSON-LD, microdata, RDFa, the state of some frameworks, `dataLayer`, Open Graph | a list, in which each has its price and stock | no `product`, and a warning beside a success |
| changedetection.io 0.71.5, "Re-stock & Price detection" | JSON-LD, microdata, Open Graph, and in a browser the page's words for the stock | an error, "more than one price detected". It is what its users ask about most | the error |
| Zyte API, `product` | the page, with a model | a list | a value that is not there |
| Google's rules for [shops](https://developers.google.com/search/docs/appearance/structured-data/merchant-listing) | JSON-LD, microdata, RDFa | a `ProductGroup`, and an address for each | the shop is told |

- **Tried on 32 shops** in thirteen countries, from Shopify, WooCommerce, Magento, Shopware, Odoo and many programs of their own: 27 say it in JSON-LD, two of them only once their scripts ran, 4 in microdata alone, and 1 in Open Graph alone. None used RDFa, or the `itemref` of microdata, so webb reads neither. The state of a framework is a form for each shop again, which is what this option is to save.
- **Five values and no list of variants.** A condition needs one price and one availability. A list would need an entry's key, which shops give in many ways, and a rule for the one that is meant, for which the address is there already. `entries` with a [path into the JSON-LD](extraction.md#json-within-a-page) takes a list where one is wanted.
- **`price_to` and not a failure.** Most shops for clothes would give nothing otherwise, although nearly all their sizes cost the same.
- **A text for the availability and not a yes or no.** "Sold out" and "pre-order" are both a no, and to who waits they are not the same. The one word they need for a yes is in it.
- **A name for the option and not a format.** A format is a form of the page's content. This is a value of it, as `fields` are, and it is compared and awaited as they are.
