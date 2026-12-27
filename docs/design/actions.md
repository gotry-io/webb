# Page actions

Some pages show what they hold only after a reader did something: closed a dialog, pressed "load more", chose a tab, searched. `actions` is an [option of a page](api.md#reading-a-page) that lists such steps. webb does them in Chromium, one after the other, before it reads the page.

```json
{
  "url": "https://example.com/shop",
  "actions": [
    {"click": ".newsletter .close", "optional": true},
    {"fill": "input[name=q]", "with": "desk lamp"},
    {"press": "Enter"},
    {"wait_for": ".results"},
    {"click": ".load-more", "times": 5}
  ]
}
```

On the command line, an action is written like a [field](cli.md#options): its name, `=` and what it is about, or the API's JSON.

```bash
webb scrape https://example.com/changelog --actions click=.show-older --actions scroll=10
webb scrape https://example.com/shop --actions '{"fill": "input[name=q]", "with": "desk lamp"}' --actions press=Enter
```

## The actions

| Action | Does | Beside it |
|---|---|---|
| `{"click": ".more"}` | Clicks an element | `times`: again, up to so often in all, for as long as it is there |
| `{"fill": "#q", "with": "lamp"}` | Types a text into a field, in place of what it holds. A date is written as `2026-12-01`, a time as `09:30` | |
| `{"select": "#country", "option": "Germany"}` | Chooses an option of a `<select>`, by what it says or by its value | |
| `{"press": "Enter"}` | Presses a key, wherever the page has its focus | |
| `{"scroll": 10}` | Goes down the page by up to so many windows, and stops at its end | `in`: the element that has a scroll bar of its own |
| `{"wait_for": ".results"}` | Waits until an element matches | |
| `{"wait": "2s"}` | Waits so long | |

- **An action does one thing,** and its name says which. One that names two, or none, is refused, and so is a word that does not belong to it.
- **Elements** are named by the selectors of CSS, as the browser knows them. `:contains` is [webb's own](extraction.md#selectors) and is refused. Of several that match, the first that can be seen is taken. Those within a page's components (open shadow trees) are found too, and those within its frames are not.
- **`fill`** and **`press`** type as a keyboard does. A line break in `with` is the Enter key. On the command line a password comes [from a file](cli.md#secrets).
- **`fill` types on one site only:** that of the page's `url`, which is all hosts of the domain that somebody has registered, such as `example.com` with `www.example.com` and `login.example.com`. A page that was asked for over `https` is not typed in over `http`. What a user gives webb for a site goes to that site, as it is with [`headers`](reading.md#requests) and [sessions](sessions.md#where-it-is-sent). Else whoever can make the page lead elsewhere, by an advertisement or a link that forwards, would be given the password. A page that went to another site fails, and the message names the host. So does one where something took the keyboard while it was typed, as an advertisement in a frame can: each key is typed while a field of the page itself has the focus. For a login on another site there is [`webb session login`](sessions.md).
- **Keys** are `Enter`, `Tab`, `Escape`, `Backspace`, `Delete`, `ArrowUp`, `ArrowDown`, `ArrowLeft`, `ArrowRight`, `PageUp`, `PageDown`, `Home`, `End`, `Space`, or a single character.
- **"Load more"** is `click` with `times`. It ends without a failure when the button has gone, is hidden or is disabled. A selector that a clicked element ceases to match goes through all of them: `{"click": ".faq button[aria-expanded=false]", "times": 50}` opens each answer.
- **A page that goes on by itself** is `scroll`. It stops at each window until what that brought is there, and goes on when the page has grown at its end. Where the window's middle lies in an area with a scroll bar of its own, half as high as the window or more, that area is scrolled first.

### An action that may not be needed

A dialog that offers a newsletter is there on some reads only. With `"optional": true`, a `click`, a `fill` or a `select` is passed over when its element is missing, hidden or disabled for 3 seconds. It still fails when the element is there and something else is in the way, since what follows would then be done to another page than the one meant.

### A consent banner

A [consent banner](consent.md) needs no action. webb puts it out of the way when it covers an element, keeps a field from being typed in or the page from being scrolled, and answers nothing. One in which an action names an element stays there: `{"click": "#reject-all"}` is your answer, and webb presses the button for you.

## An element that is ready

webb acts as a reader would: with the mouse and the keyboard, on what is seen. An element is ready when it

- is shown, with a size;
- is not disabled, and for `fill` can be written in;
- for `click`, has come to rest within the window, and nothing else lies over it.

webb scrolls to it, and waits for up to 10 seconds. Then the page fails as [`action`](reading.md#failures), and the message says which action it was, counted from 0 as in the request, and what was in the way:

```
action: actions.4, click ".load-more": the element is covered by <div id="chat">
```

What `with` holds is never named there, since it may be a password.

## After an action

A click can load another page, bring more entries, or change nothing. webb does not guess: after each action but `wait`, it waits until the page is [ready](reading.md#when-a-page-is-ready) as after opening it. The document is complete, and there was no request for 500 ms, counted from the action, for at most 10 seconds.

- **A page that an action leads to** is the page that is read. `final_url` and `status` are its own, and when it is a refusal or an error, that is the failure.
- What opens in another window is not followed, and nothing is downloaded.
- `wait_for` and `wait` beside `actions` come last: they speak of the page as it is to be read. So `wait_for` names what must be there in the end, as the proof that the actions did what they were meant to.

## Time and limits

- All of it happens within the page's `timeout`, a minute unless it says otherwise. When that ends, the failure is `timeout` and names the action it ended in.
- The times to `wait`, that beside `actions` among them, are together at most a minute, and less than `timeout`.
- At most 50 actions, 100 `times`, 100 windows to `scroll`, and 2,000 characters to type.
- **When an action ends at its number and not at the page's end,** the page is given with a [warning](reading.md#warnings) that says so: `scroll` where the page goes on below, and `click` with `times` where the element is still there. Whether that holds anything new, webb cannot tell. A higher number goes further.

## Where actions are done

They are done in Chromium only. The plain request is left out, and when Chromium is missing or fails, so does the page: an answer to which the actions were not done would be another page's. `"browser": "never"` with them is refused.

- **A monitor** does them on every check, and again for a [second reading](monitoring.md#a-check). They should change nothing on the site that is not to be changed a thousand times.
- **A list** of pages (`urls`) has them done on each of them.
- **A crawl of a site** has them done on each of its pages, which are seldom all alike: `optional` is for that. The links it follows are those of the page after its actions. `fill` is refused there. A crawl goes where links lead, and what is typed can be a password. To log in for a crawl is what a [session](sessions.md) is for.
- **Assistants** are not offered them ([mcp.md](mcp.md#tools)).

What an action does is on behalf of its user, under webb's own name. Nothing in it solves a challenge or hides that a program is at work ([ADR 0005](../adr/0005-honest-client.md)).

## Why this form

What comparable tools do, by their documentation in December 2026:

| Tool | An action | Its element is missing | After it |
|---|---|---|---|
| [Firecrawl](https://docs.firecrawl.dev/api-reference/endpoint/scrape) | `{"type": "click", "selector": ".more"}`; also `write`, `press`, `scroll`, `wait`, `screenshot`, `scrape`, `pdf`, `executeJavascript`; at most 50 | the action is listed as `failed` | the user adds a `wait` |
| [ScrapingBee](https://www.scrapingbee.com/documentation/js-scenario/) | `{"click": ".more"}`, with `fill`, `infinite_scroll` and others | everything fails, or with `strict: false` nothing does | the user adds a `wait` |
| [changedetection.io](https://github.com/dgtlmoon/changedetection.io) | Steps chosen in its browser window: "Click element", "Click element if exists", "Enter text in field", "Wait for text" | a step of its own | the user adds a step |
| [Crawl4AI](https://docs.crawl4ai.com/core/page-interaction/) | JavaScript | as the script has it | `wait_for`, a selector or a script |
| [Playwright](https://playwright.dev/docs/actionability), [Puppeteer](https://pptr.dev/guides/page-interactions) | Programs | waits until the element can be used, up to a time, and then fails | the next step waits for its own element |

- **The name of the action is its key.** It is the shortest form that can be read aloud, and a mistyped name is refused by name. `{"type": "click"}` needs a second word for the same thing.
- **The checks are Playwright's.** They find the mistakes that otherwise look like success: a click that a banner caught, a button that was still disabled.
- **`optional` stands on one action,** not on all: the banner may be missing and the search field may not.
- **webb waits after each action by itself.** Where users have to add the waiting, a slow day of the site gives them half of a page.
- **`fill` types, key by key.** Suggestions and many forms listen for keys, and a value that is only set is one they never hear of.

Left out:

- **JavaScript.** It could do all of this and more, and then nothing could be said about what a request does: whether it waits, what it sends and where, whether it hides what webb is. A step that is needed and missing is better added here.
- **Screenshots and copies between actions,** as Firecrawl has them. A request reads one page once. Two states of a page are two requests.
- **Moving the pointer over an element, dragging, uploading files, keys held together.** No page that is read has needed them so far.
