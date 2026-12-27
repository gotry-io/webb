# Consent banners

A site that wants to keep track of its visitors asks them first, and it asks whoever comes for the first time. webb comes for the first time each time. This document says how it knows such a banner, what it does with one, and what it never does.

A banner stands in the way of a reading in five places:

- **A screenshot** shows the banner and the page behind it. Of a whole page, it lies across the middle.
- **The text** holds the banner's words where the page says nowhere what its main content is, or with `"content": "all"`.
- **An [action](actions.md)** cannot click what lies under it.
- **A page that cannot be scrolled** until it was answered is one window high, and loads nothing further down.
- **The page itself** may be missing: some sites lead whoever has not answered to a page of its own, or build theirs after the answer.

## What webb does

**It leaves the banner out, and answers nothing.** The banner is not to be seen in the screenshot, it is in none of the Markdown, the HTML and the links, and it is out of the way of actions. The site is told neither yes nor no ([ADR 0011](../adr/0011-a-consent-banner-is-not-answered.md)). It goes on as it does with a visitor who has not made up their mind.

| | |
|---|---|
| By itself | Leaves a banner out that it [knows](#how-a-banner-is-known), whichever format is asked for, and lets the page be scrolled |
| With `"consent_banners": true` | Reads the page with its banner, as a person sees it. The words of one in a [frame](reading.md#frames) are in the screenshot only |
| For its user | Clicks what an [action](actions.md) names, a button of the banner too: then it is the user who answers, and webb who presses |
| With a [session](sessions.md) | Reads as the person who answered once, in the window of `webb session login` |
| Never | Accepts, refuses or closes a banner by itself, follows a link in it, writes an answer into the site's cookies, or keeps the scripts from loading that ask |

- **`consent_banner`** in the answer is the element that was left out, as a selector, such as `#onetrust-consent-sdk`. It is there when somebody would have seen a banner. A page read without Chromium does not have it, since nobody saw that one.
- **A selector that asks for it gets it.** When all that one of the selectors in `include` matches stands in the banner, that is what was asked for, and it stays.
- **`raw`** holds the banner, marked with the attribute `data-webb-consent`. [Rules](extraction.md) look at the whole page, the banner included.
- **An action finds the page as it is.** The banner goes when it is in the way of one, and after the last. A banner that an action names stays until then, since a click on its button is an answer.
- **The page can be scrolled again** where it was locked (`overflow: hidden`, or `position: fixed` on the page's body). The shade that some sites lay over the page goes with the banner, when it holds nothing else.
- **A plain request** has no style to judge by. It knows the banners of platforms by their names, and most of them are not in what the server sends.

### When nothing is left

A page that waits for the answer must not pass for one that was read:

| What came | The answer |
|---|---|
| The address led to a page of its own that asks for consent | `refused`, and the message names that page |
| Nothing but the banner | `empty`, and the message names the banner |
| The banner, and hardly a sentence beside it | the page, with a [warning](reading.md#warnings) |
| A screenshot of a page without text beside its banner | the picture, with a warning: it may be a map |

Each says what helps: an action that answers, or a session. A page that asks for consent in the place of another is known by its address: `consent` is a part of the host or of the path, which it is not of the address asked for, and either the address names the site that led there, to come back to it, or the page speaks the interface of consent platforms (`__tcfapi`).

## How a banner is known

In two ways. Neither is a list of sites.

**By its name.** Most sites buy the banner from one of a few dozen platforms, and each puts an element of a fixed name on the page: `#onetrust-consent-sdk`, `#didomi-host`, `[id^="sp_message_container_"]`. webb knows 29 of them, each looked up in the platform's documentation or in the script it serves. That works for a banner in a frame or in a component too, since the element around it has the name.

**By what it is.** Other sites build it themselves. webb takes an element for a banner of the site's own when all of this is so:

1. it stays over the page while that is scrolled (`position: fixed` or `sticky`), or is an open `dialog`;
2. its own name, or that of an element right around it or of the only one within it, speaks of it: its `id`, `class` or `aria-label` has `cookie`, `consent`, `privacy`, `gdpr`, `dsgvo` or `rgpd` in it. Or the name of a button in it says that it answers such a question, as `AcceptCookies` does;
3. its text mentions cookies, by the word that its language has for them;
4. it has a button, or a link that leads nowhere and is about accepting or refusing, and a word or a link about either or about a policy;
5. it holds nothing that is a part of the page itself: no `main`, no `article`, no navigation, no search, no password, no video.

What is hidden by its style counts too, so that a page whose banner comes on some reads only is read in the same way each time.

### What is left alone

Leaving out something else is worse than a banner that stays. So what stays is:

- **a banner in the page's flow** that has no platform's name, such as the one at the top of a government's site: it covers nothing;
- **a banner without a telling name:** one whose classes, and those of its buttons, only say how it looks;
- **every other thing that lies over a page:** a login, the question for an age or a country, a newsletter, an offer to use the app, a notice that the terms have changed, a warning. Nothing in their form tells an advertisement from what matters. For one that is in the way there are `exclude` and an [action](actions.md) that closes it.

A "pay or consent" wall is a banner like any other: webb shows what the site sent with it. Where the article is not there, the text says so by what it is lacking, and webb gets no further.

## In a monitor

- **A banner that comes on some reads only is no change.** It is left out of each, with its shade.
- **An update of webb is none either.** One that knows more banners than the webb before it finds its page changed, which did not. So when a [monitor's page](monitoring.md#what-is-compared) is read for the first time by another version, what is held of it is made again without the banner that is found now. A picture cannot be made again: when the one held was taken with another banner left out, or none, the new one is held in its place, and nobody is told.
- **A page that is nothing but its banner** is a failure, and is told of as one.

## Why this form

What comparable tools do, by their documentation in December 2026:

| | What it does with a banner | By itself |
|---|---|---|
| [Firecrawl](https://docs.firecrawl.dev/api-reference/endpoint/scrape) | `blockAds` keeps advertisements and cookie popups from loading; `dismissCookies` and `dismissPopups` try to close what is there | the first |
| [Urlbox](https://urlbox.com/docs/options) | `hide_cookie_banners` hides it, `click_accept` presses "accept" | no |
| [ScreenshotOne](https://screenshotone.com/docs/options/) | `block_cookie_banners`, by known names; `block_banners_by_heuristics` for others | no |
| [Crawl4AI](https://docs.crawl4ai.com/api/parameters/) | `remove_consent_popups` tries the buttons that accept, then removes the element | no |
| [Playwright](https://playwright.dev/docs/api/class-page#page-add-locator-handler) | what the user's program does when an element comes into the way | no |
| [changedetection.io](https://github.com/dgtlmoon/changedetection.io) | steps in the browser, or selectors to remove, for each page | no |

- **Without being asked.** Of 42 public pages of a dozen countries, read from outside Europe, 32 had a banner. An option would have to be set for each of them, and found first. webb leaves 30 of them out, 21 by the name of a platform and 9 by what they are. The other two stay: one lies in the page's flow, one has no telling name. Of 19 pages chosen because something could be taken away wrongly, such as articles about cookies, shops that sell them, logins, a newsletter and a question for the age, none lost anything but its banner.
- **Hidden, and not closed.** A page is told when its dialog closes, and may take that for an answer.
- **By name and by what it is,** since nearly a third of the banners are the site's own work. The rules are written so that each has to fail before something else is taken away: the word alone is in every shop that sells cookies, a policy and a button are in every login, and something that stays over the page is every header.
- **webb's own list.** The lists of the filter projects hold thousands of rules for single sites. EasyList's is under GPL 3 or CC BY-SA 3, the one of "I still don't care about cookies" under GPL 3, and the rules of Autoconsent (MPL 2.0) and Consent-O-Matic (MIT) are for pressing buttons. The names here come from the platforms' documentation and scripts.
- **Whoever wants another dialog gone** names it with `exclude`, or closes it by an action.
