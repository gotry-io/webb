# Screenshots

What a page looks like: how webb takes a picture of it, how a [monitor](monitoring.md) finds out that it looks different, and what people and programs are shown. A monitor of a page's text can [show its changes](#beside-a-change-of-what-a-page-says) on a picture, too.

```json
{
  "name": "pricing-page",
  "urls": ["https://example.com/pricing"],
  "page": {"formats": ["screenshot"], "full_page": true, "exclude": [".testimonials"]},
  "schedule": "every 1h",
  "notify": ["team"]
}
```

It is for what a text does not say: a chart, a map, a price that is an image, a banner, a design that broke. Where the words are what matters, comparing the Markdown or [fields](extraction.md#fields) is cheaper and says more.

## Taking one

| Option | The picture is of |
|---|---|
| none | the window, 1280 by 800 pixels or as `viewport` and `mobile` say |
| `full_page` | the whole page |
| `include` | the part of the page that holds all the elements its selectors match, whether the window shows them or not |
| `exclude` | the same without these elements: they are not to be seen, and their room stays empty, so that nothing else moves |

- A [consent banner](consent.md) is not in the picture, and `consent_banners` keeps it there.
- The [browser](reading.md#chromium) looks for these selectors. One that only webb [knows](extraction.md#selectors) is refused beside a screenshot.
- `content` is about text. A picture of the main content is one with `include`.
- When no element matches `include`, or none that is shown, the page is `empty`.
- **At most 20,000 pixels high, 7,680 wide, and 40 million in all,** which is 20,000 rows of a page up to 2,000 wide. A page says itself how large it is. What is beyond is left out, and one of the page's [warnings](reading.md#warnings) says so. Chromium takes the page again from its top after 8,192 or 16,384 rows, depending on what draws for it, and needs memory for all that it draws at once. So webb takes a tall page in parts of 8,000 rows, or fewer where it is wide, and puts them together. Large pictures are taken one after the other.
- **A picture of more than 50 MB is `too_large`.** A long page that is nothing but photographs has 20 to 40, and one 2,000 pixels wide may have more. Chromium packs the parts quickly and webb packs them again. Those of photographs lose a tenth by that, so the parts together may have 60 MB. No more of them are taken after that.

### A picture that holds still

The same page has to give the same picture, to the pixel. So for each screenshot:

- **The page is asked for less motion** (`prefers-reduced-motion`) before it loads.
- **It is passed through** for `full_page` and `include`, window by window down to its end and back, since much is loaded or faded in once it is scrolled to. In each window it stays until the page's scripts are done with what they see, a second at most. Images that wait for that (`loading="lazy"`) are told to load at once.
- **Fonts, images and videos** have up to 3 seconds more to be ready. Videos stand at their beginning. Images and fonts that are missing even then are counted in a warning.
- **Images are drawn** by the processor, also where there is a graphics chip, which makes large ones smaller in another way each time, and none is left out while it is unpacked.
- **Animations and transitions** are at their end, and those without an end at their beginning. The text cursor is not shown.
- **It is taken until two in a row are the same,** five times at most. Chromium draws a page in tiles, and shows it before the last of them is there: a picture of the whole page brings much into sight at once, and not all of that is waited for. Then a piece of a text is missing, most of all in a box that scrolls and is turned. It is drawn right after, so the next picture has it.

What a script moves by itself, such as a carousel, stands where it stands in the last of them. Comparing takes [care](#what-does-not-count) of it.

## Comparing

A monitor compares pictures when its `formats` name `screenshot`, alone or beside `markdown`, `fields` and `entries`. All that [monitoring.md](monitoring.md) says holds: what the page looked like when it was last told of is what it is compared with, a page that looks different is read a second time, and what both reads show is the change. Whatever is not told is listed.

### What moved is not different

A line at the top of a page moves everything below it, and compared pixel by pixel the whole page would be another one. So webb first finds out which rows are which, and only then looks at pixels.

- The page is taken in strips of 16 pixels across. In each, the rows of both pictures are compared like the lines of two texts, by a shortest difference. Rows that came in, and rows that went, are then known, and the others are compared where they belong.
- Strips next to each other take one alignment where it explains both. So a table's new row is new in all of its columns, a tick in one of them included, and a sidebar stays where it is while the column beside it grows.
- **More room between two things is no difference,** and neither is less of it. But what became higher where there is room for it, such as a logo in the place of another, moved nothing.

### What looks different

A pixel does when its color is another one by more than half of what sets things off from each other around it, and by more than 8 of 255 in red, green or blue, which nobody sees. So light gray print on white is judged by its own contrast, and a `5` is told from a `6` in the smallest print. Less is enough where all that is around it became darker or lighter: a text in another color. One that is drawn half a pixel further is as dark as it was, and looks the same.

A photograph is harder. A site may send it made smaller or packed in another way, and then it has other pixels that nobody can tell from the first. There, where nothing around a pixel is of one color, none next to it may have had its color either, and the place as a whole has to be darker or lighter.

Pixels that differ make **areas**: rectangles, with what is less than about 50 pixels apart in one. A single pixel with no other near it makes none: a letter that is drawn a little higher or lower has one now and then.

### What does not count

What is set aside is listed under `set_aside` with the page, with the `reason` that [texts](monitoring.md#what-does-not-count) have and the `areas` of the picture the monitor holds:

| `reason` | What differs |
|---|---|
| `unstable` | The two reads disagree there: a carousel, an advertisement, an image that did not load. The page is taken to look as two of three show it, the two reads and what is held |
| `waiting` | What is shown here comes and goes: the page twice went back to what it showed before within 7 days, or two reads each showed something of their own in this place. It is told once it has stayed for a day |
| `clock` | A line of text that names the same moment as before: "3 hours ago", and two hours later "5 hours ago" |
| `counter` | A line in which only whole numbers grew, once it was told of three times within 7 days. From then on it is told once a day |

- **By place, and not by page.** A price beside a carousel is told while the carousel is set aside. What is less than 8 pixels apart is one thing: when a quarter of it is set aside, so is the rest, in which two reads agree by chance. On a page that puts dozens of things in another order each time, two reads may agree on one of them, which is told; by the next check webb knows these places.
- **A line of text is known as one.** The browser says which text stands where. So a clock or a counter in a picture is judged by the same rules as in Markdown, and only when nothing but that line differs in its place.
- **Order counts.** Two sections that change places look different.

### What is held

After a change, the monitor holds what the page looks like now, but for what was set aside: there it shows what it showed before. So a change that only one of two reads had is found by the next check. Where that cannot be put together, since the place has another height now, it is told with the rest. It is a rule that nothing is held that nobody was told of.

This picture is also the one `after` the change, and the one `before` the next.

### What is no page to compare

- A picture of one single color is `empty`: a page that did not draw. With `include` it is compared like any other, since an element may well have one color, such as a light that says how something stands.
- One of more than 20 MB is `too_large`: it is taken, but not compared. A page of 20,000 rows with photographs has up to 7. What `exclude` names, or all but what `include` does, need not be compared.
- Without Chromium there is no picture, and the page is `failed`.
- **A new version of Chromium** may draw pages differently here and there. That is told, since nobody could tell it from a change of the page.

## The difference

```json
{
  "areas": [
    {"before": {"x": 0, "y": 0, "width": 1280, "height": 0}, "after": {"x": 0, "y": 0, "width": 1280, "height": 64}},
    {"before": {"x": 420, "y": 310, "width": 96, "height": 28}, "after": {"x": 420, "y": 374, "width": 96, "height": 28}}
  ]
}
```

- `areas` are the places that look different, from the top of the page down: where they are in the picture `before` and in the one `after`, in pixels. What came in has no height before, and what is gone none after. Here a banner of 64 pixels came in at the top, and something below it changed, which nothing else did.
- A difference holds at most 100 of them, and `cut_count` counts the others.
- [`GET /v1/changes/{id}/screenshots/difference`](api.md#changes) shows them, `…/before` and `…/after` the whole pictures. The JSON holds none, so that it stays small enough to be sent.
- Beside them stand `parts`, `fields` and `entries` when the monitor compares these too.
- [Conditions](monitoring.md#conditions) are about texts and values, and so is what a [language model](language-models.md#a-monitor) is given. A monitor that asks for either and compares pictures alone is refused. With fields or Markdown beside the picture, a change of the picture alone meets no condition, so it is held back, and is one that a model cannot judge, so it is sent.

As text, for people, areas are listed by where they are and how large:

```text
The page looks different in 2 places:
+ 1280 × 64, at the top
~ 96 × 28, 374 pixels down, 420 across
```

## What a person is shown

One picture, with what the page looked like above what it looks like now, cut to where it differs:

- **Below each other, and not side by side.** A telephone is narrow. Each part is as wide as what differs and a little of what is around it, 1,920 pixels at most, so that it can be read without enlarging it.
- **`Before` and `After` stand above the parts as words,** and a line runs around what differs. Where something came in, or went, a line with two arrowheads marks the spot in the other part. Nobody has to tell one color from another.
- **The first three places,** from the top of the page down. Those near each other are shown as one. The text of the message counts all of them.
- A PNG, and a JPEG where that would be over 1 MB: photographs.

Which destinations take it is in [notifications.md](notifications.md#pictures). A page that is new, gone or failing is told of without one.

## Beside a change of what a page says

A monitor of texts or values tells the lines that changed. With `notify_screenshot`, its message also shows where on the page that is:

```json
{
  "name": "pricing",
  "urls": ["https://example.com/pricing"],
  "page": {"include": [".plans"]},
  "schedule": "every 1h",
  "notify": ["phone"],
  "notify_screenshot": true
}
```

It is one option, and off by default, in the API, in a [file](cli.md#monitors-in-a-file) and as `--notify-screenshot`. It says nothing of what is compared: a monitor with it finds the same changes and sends as many messages.

**The page is read once more, for the picture alone,** after a change was [confirmed](../adr/0008-a-change-is-confirmed.md) and only when it is told: not at a check that finds nothing, and not for a change that is [held back](monitoring.md#what-is-held-back), or for a page that is new or gone. The reading that finds a change is not the one that shows it. Many pages are read without Chromium, and for a picture Chromium loads images and asks for less motion, so the page might say something else for the picture's sake.

**What is shown is true of the picture itself.** What the page shows a moment later may be something else, a site may answer each time in another way, and some of what changed may stand in a closed tab. So webb looks for what changed among the words that the picture shows, and marks only what it finds there:

| What changed | Where it is |
|---|---|
| A line that is new, or another | Its words, or those of them that are new. The words of the page's text and those of the picture are put side by side in their order, so a line that stands there several times is found in its own place |
| A line that is gone | Between the lines that stood before and after it, or beside the nearer one where these are far apart, unless the picture still shows it |
| A [value](extraction.md#fields) that is another | Where the picture says it as it is now. One that stands in more than three places says nothing of where it was taken from, and is not marked |
| An [entry](extraction.md#entries) that is new, or another | Its title, in the same way, and of another one its new values beside it, only when these are there |
| A value or an entry that is gone | Nowhere: nobody knows where it stood |

- **A line is found** when the picture has every figure that is new in it, three of four of its other new words, and half of all its words close together. A message that says $25 is not shown beside a picture that says $20.
- **When nothing of it is found, there is no picture,** and the message says so: `No picture: nothing of what changed is to be seen on the page`. What the picture itself lacks stands behind that, such as the rows of a page [beyond its largest size](#taking-one). The same line gives the reason when Chromium failed, the site refused, or the page takes too long. The change is told in any case, with its difference.
- **What is found of several changes is shown.** The text of the message has all of them.
- **The mark is around the text between two tags** in which the words stand: a price, an item, a cell of a table, or a paragraph. The message says which of its words are new.

**The picture is the page's, cut to the place,** drawn as [those of two](#what-a-person-is-shown): the first three places from the top down, a line around what came or changed, and one with two arrowheads where something went. There is more around a place than in those, since who sees one picture has to know the page again. `After` stands above each part. What the page looked like before is not shown: it would take a picture at every check, and the message has the words.

**It costs one page in Chromium for each change that is told.** It keeps the [spacing](crawling.md#order-and-limits) of the monitor's crawl, and the page is asked for as at each check, with its session, headers and actions, but always in Chromium, also with `"browser": "never"`. All pictures of a check have a minute, and the messages of the check wait for them at most that long.

**The whole page is stored** as PNG, up to 20 MB, once if it looks the same as before, and counts towards the [500 MB](monitoring.md#history) of the monitor's changes. The change says under `screenshot` where on it the places are, or why there is none:

```json
{"screenshot": {"places": [{"x": 420, "y": 1240, "width": 96, "height": 28}]}}
```

```json
{"screenshot": {"error": {"code": "empty", "message": "nothing of what changed is to be seen on the page"}}}
```

A place of something that is gone has no height. There are at most 100. [`…/screenshots/after`](api.md#changes) gives the page and `…/screenshots/difference` what a person is sent.

**It is refused** where there is nothing to take a picture of, or no need, when the monitor is written: where screenshots are compared, whose messages have a picture already; for a page that is asked for with [`POST`](reading.md#forms-and-search-apis), which Chromium does not send; with rules for JSON or for a feed; and on a server without Chromium. That an address leads to JSON, a feed, a PDF or a file shows only when it is read. `webb monitor add`, its `--dry-run` and each check then [warn](reading.md#warnings) that there will be no picture, and changes are told without one.

What comparable tools do, by their documentation in December 2026:

| | Beside a change of the text | Which part |
|---|---|---|
| [changedetection.io](https://github.com/dgtlmoon/changedetection.io) 0.71.5 | `notification_screenshot`, off by default, for pages read in a browser: the picture of the last check | The whole window or page. A picture kept with each change (#330, #1737) and one of the watched part (#3116) are among its most wanted features |
| [Visualping](https://visualping.io) | Its emails show the page before and now, new content in green and old in red, beside the text that changed | Not said |
| [Distill](https://distill.io) | The change in the page's own form, in its app; of messages it says nothing | "Snipped": the change and what is around it |
| [Firecrawl](https://docs.firecrawl.dev/features/monitoring) | The difference as text or JSON | None |

- **The place, and not the top of the page.** A picture of a window mostly shows a menu and a title. One of a whole page, made as small as a telephone, shows nothing that can be read.
- **Not green and red,** which one in twelve men cannot tell apart: a line, and words.
- **One option, and none for the size, the part or the side** of the picture. Who needs another cut has the whole page.
- **Not found, not shown.** Tools that attach the last picture they have leave it to the reader to find out that it is of another moment.

What stands in a [frame](reading.md#frames) is not found, since the frame's words are not among those of the picture.

## What is kept

The PNG, once for all that name it: what monitors hold, and their changes, those of a text among them that a picture [stands beside](#beside-a-change-of-what-a-page-says). With the last of these it is gone. The oldest go before their time when a monitor's changes hold [too much](monitoring.md#history). A picture of a window is some 100 KB, and one of a long page with photographs up to 7 MB. A page that looks the same costs nothing more to keep.

## What it takes

**Beside a text's change:** a check that finds one and takes its picture is done in 2 seconds for a small page. Tried on 30 news articles, without their styles and images, each with a paragraph that was changed, one that was added and one that was removed: 86 of the 90 changes were marked in their place, one with a line around more than it. The other 3 stood below the 20,000 pixels of a picture, and were told without one. When the page that was shown was still the old one, 89 came without a picture. The other had a list marked that the monitor told of as new, and that the old page showed too.

Measured on a laptop in December 2026, for 1280 by 20,000 pixels: 0.2 seconds to read a picture, and a second or less to compare it with another one, or up to 2 where rows moved in many places. Uncompressed, it would be 100 MB. webb unpacks it row by row and keeps it compressed, in 5 to 20 MB, and 70 for the noisiest there can be.

When both pictures have the same bytes, which is the usual case, nothing of this is done. The pictures of all monitors are compared [one after the other](monitoring.md#on-a-server).

**A page cannot make this long.** It could show something else in every pixel each time, or a thousand things that come and go. So there is so much that is looked at, and beyond it webb is less exact, and never silent:

- **Ten million pixels are judged by what is around them,** more than a long page of photographs needs that were all packed anew. After that, what is not the same looks different.
- **Ten thousand squares of 16 pixels can differ,** some three windows full. Where there are more, the squares are twice as wide, or four times, and places are told apart less finely.

The largest picture takes 10 seconds then, on the same laptop, and a check that compares three of them 30.

**To take the largest** and to pack it takes 7 seconds, and 15 when all of it keeps moving. The page's `timeout` goes on meanwhile, also while another large one is taken, and ends it.

## Why this form

What comparable tools do, by their documentation in December 2026:

| | What is compared | What counts | What is shown |
|---|---|---|---|
| [changedetection.io](https://github.com/dgtlmoon/changedetection.io) | The window or the page, or an element or a box within it; pixel by pixel after a light blur | A share of the pixels, 0.1 % by default, that differ by more than 30 of 255 | Before, now, and the difference in red |
| [Visualping](https://visualping.io) | The page, or a box drawn by hand | A share of the area, from 1 % ("tiny") to 50 % | The picture with what differs marked |
| [Playwright](https://playwright.dev/docs/test-snapshots), for tests | The window, the page or an element, pixel by pixel | Any pixel over a threshold, or as many as the test allows | Expected, actual and difference |

- **No share of the page as a threshold.** A changed price is a hundredth of a percent of a long page, and a new background is all of it. A share would have to be set for each page, and be wrong for one of the two.
- **Rows first.** All of these compare pixels where they stand. One line more at the top is then a new page.
- **From two reads what they agree on,** as with texts. That two pictures in a row are the same, which is all that Playwright asks for, says that the browser is done, and nothing of what the site answers the next time. A page with a carousel never gets there.
- **Two pictures in a row, and no option of Chromium,** see to it that nothing is missing. On a page that lacked something each time, one picture of six still did with `--run-all-compositor-stages-before-draw`, and all did when the page was shown at the picture's size beforehand. With `--disable-threaded-compositing` Chromium took none. The second picture was whole each time, also on a busy machine, and the third one where a tile takes seconds. Two that are the same could lack the same only if Chromium drew none of it in between, which never happened. Chromium packs them quickly (`optimizeForSpeed`) and webb packs the last one better, so two take about as long as one that Chromium packs well: half a second for 8,000 rows, and a second for the five of a page that moves.
- **webb packs a picture at Go's usual level, and not at its fastest,** which leaves a photograph with grain in it as large as it is unpacked. Long pages take a third more time, and are up to a quarter smaller.
- **A page's first picture is the only one of its first check.** To read each new page twice would double the load of that check. Of 21 public pages that were checked twice within minutes, two looked different: a counter had grown, and a number was there that another site had refused before. Each time the two reads of the second check agreed, so a second read in the first one would have found nothing.
- **webb's own comparison, in some hundred lines of Go.** Libraries for this need cgo, or compare pictures of one size pixel by pixel, which is the smaller part. Structural similarity (SSIM), the measure from which changedetection.io's kind has its name, was left out: it says how alike two pictures are, and not where and what differs.
- **No judgment by a language model** of whether a change matters ([ADR 0007](../adr/0007-optional-language-models.md)).

Left out until somebody needs it: pictures of a page that is new, what a page looked like before a change of its text, pictures between [actions](actions.md), several widths in one monitor, for which two monitors do, and a page of webb's own to look at them.
