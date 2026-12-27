# The website

A front page, the documentation and the API reference as web pages, for people who have not seen the repository. The program in `website/` writes them:

```bash
go -C website run . --output public
```

They are then in `website/public`, to be looked at with any web server. Nothing is [published](#publishing) yet.

## What it has to do

- **The repository is its only source.** A page is one of the Markdown documents in `docs/`, and the API reference is [`openapi.json`](openapi.md). Nothing is written for the website but its front page.
- **Static files,** which any web server or host for static pages can give out.
- **No tracking, and nothing from other hosts:** no fonts, scripts or pictures. webb has [no telemetry](../architecture.md#security), and its website has none either.
- **It is read without scripts.** So it opens fast, on a phone too, and webb reads it with a plain request.
- **Each page is there as Markdown too,** for assistants, and [`llms.txt`](https://llmstxt.org) lists them.
- **A link that leads nowhere is a mistake.** The documents link to each other and into each other's sections, more than 400 times.

## The pages

| Address | From |
|---|---|
| `/` | the front page, a template |
| `/guide/`, `/recipes/…`, `/install/`, `/mcp/` | the documents of these names |
| `/api/` | `openapi.json`: the operations by tag, each with examples, options and answers; the errors, and the types |
| `/design/…`, `/adr/…`, `/vision/`, `/architecture/`, `/roadmap/` | the documents: how webb works, and why |
| `/guide.md` and so on | the documents themselves, at the paths they have in `docs/` |
| `/openapi.json`, `/llms.txt` | the description, and the list of the pages |
| `/404.html` | what a server gives where there is no page |
| `/sitemap.xml` | the list for search engines, once the website has an address |

- The navigation names the guide, the recipes, installing, assistants, the API and the design. The rest is reached from where the documents link to it. [`docs/README.md`](../README.md), the list of all documents, has no page: the front page takes its place.
- Every link within the website is relative, so it works under any address and below any path. `--address https://webb.example.com` names the one it will have, for what has to say it: `sitemap.xml`, each page's canonical address, and the links in `llms.txt`. The page for what is not there is given at any address, so its links begin at the root, or at that address's path.
- What a page or `llms.txt` says a document is about is what the lists in `README.md`, `design/README.md` and `adr/README.md` say of it. Of a document that none lists, such as the recipes, it is the titles of its sections.

### Links

- A link to a document leads to its page, and into a section to that section. One whose text is the name of the file shows the document's title. The anchors of the headings are those GitHub makes, since the same documents are read there.
- A link to a file that is no page, such as one to the code, leads to the repository.
- An absolute link to a file of the repository, as the API's description has them, is followed like any other.
- In a document given as Markdown, links to other documents stay as they are, since they lead there. Those out of `docs/` lead to the repository.

### The API reference

- An operation has its examples as a `curl` command and the JSON that answers it. An example of a request stands with the answer of the same name; the first ones belong together.
- The options of a request are listed with it, whatever they are put together from. What an answer holds is a type, listed once below, since several operations give the same.
- Everything in it has an address: operations (`#scrape`), options (`#scrape.formats`), types and their members (`#Page.title`), errors (`#errors.NotRead`).
- The description is read strictly. A keyword of OpenAPI that the program does not know, a reference to nothing, or an operation without a tag is a mistake, so that the reference leaves nothing out unnoticed.

### Mistakes

The program names all of them at once, each with its file and line, and writes nothing:

```text
docs/guide.md:12: the link install.md#docker leads to a section that docs/install.md does not have
```

A mistake is a link to a file or a section that is not there, a document without a title, and what the website cannot show of a document: pictures and HTML, which none has. The Markdown files beside `docs/`, such as the README, are no pages, and their links are checked with the others.

`make check` makes the website in memory, so a change that breaks a link fails with it, here and in CI.

## How it is made

`website/` is a Go module of its own, so that nothing it needs is a dependency of webb. Its Markdown is read by [goldmark](https://github.com/yuin/goldmark) (MIT). `go run ./website` therefore does not work: a package of another module is run from its own directory, as `go -C website` does. The checks of the repository cover it: `make check` formats, vets and tests it with the rest, and Dependabot follows its `go.mod`.

| File | Holds |
|---|---|
| `main.go` | The command |
| `site.go` | The documents, their links, the pages and the lists |
| `document.go` | Markdown as HTML: anchors, code, tables |
| `openapi.go`, `reference.go` | The API's description as it is read, and the reference made of it |
| `look/` | **How it looks:** the templates, the front page among them, the style sheet, the font and the icon |

Another look changes `look/` and nothing else. From the program it gets the pages' texts, and in these a few classes: `command`, `output` and `file` for blocks of code, `long` for code in a text that does not fit on a line of a phone, `table` for the frame of a table, `here` for a heading's link to itself, and `ins` and `del` for lines that were added and removed.

- **What is typed, what comes back and what a file holds look different.** Code is not colored by its grammar: that takes a second library, and tells a reader of three lines little. Lines that were added and removed are, since these are what webb is about.
- **Tables and code wider than the screen scroll in their own frame.** The options of the reference stand one below the other on a phone.
- **Light and dark** follow the system's setting.
- **The font** is [Literata](https://github.com/googlefonts/literata), one file of 55 KB that a browser keeps, under the SIL Open Font License, which is given out with it as `/literata.txt`.
- **The front page** shows half an hour of a monitor as it was recorded, on a page made for that: the readings, and what webb printed and sent. A change of webb's messages or of its commands changes it too, as it does the README.
- **There is no search.** The website has some forty pages, the reference is one page, and every browser searches in it. A script that searches `llms.txt` can be added when somebody misses it.

## Why a program of our own

Compared in December 2026, from their documentation, and by building the documents of `docs/` with each:

| | A program of our own, with goldmark 2.2 | [Hugo](https://gohugo.io) 0.173 | [VitePress](https://vitepress.dev) 1.6 | [Astro Starlight](https://starlight.astro.build) 0.43 |
|---|---|---|---|---|
| Is | 1,300 lines of Go, half of them for the API reference | one program of 20 MB, and templates of our own | 173 npm packages, 100 MB | 413 npm packages, 201 MB |
| Takes the documents as they are | yes | yes; the title is to be taken from the text | yes | no: each needs a `title` in front, so they are copied and changed first |
| Links between documents | followed, sections too; a broken one is an error | followed | followed; a broken page is an error, and so is each link to a file outside `docs/`, unless all are ignored | left as they are, to `.md` files the site does not have |
| Pages as Markdown, `llms.txt` | part of it | an output format, and a template | [a plugin](https://github.com/okineadev/vitepress-plugin-llms) | [a plugin](https://github.com/delucis/starlight-llms-txt) for `llms.txt` |
| Search | none | none | in the browser | in the browser |
| Scripts on a page | none | none | four, and two fonts | five |
| Built in | 0.07 s | 0.1 s | 1.9 s | 1.7 s, once the documents were changed |
| License | MIT | Apache-2.0 | MIT | MIT |

Of comparable projects, changedetection.io's site is made with Drupal, Firecrawl's documentation with Mintlify, a hosted service, those of Crawl4AI, ntfy and uv with MkDocs, urlwatch's with Read the Docs, and GoReleaser's with Hugo.

For the API reference:

| | Our own program | [Redoc](https://github.com/Redocly/redoc) 3.4 | [Scalar](https://github.com/scalar/scalar) 1.89 |
|---|---|---|---|
| Is | HTML, written when the site is built | one HTML file with its script | a script that draws the page in the browser |
| To load | 27 KB for 28 operations, their examples and types | 700 KB, all compressed | 1.4 MB |
| Without scripts | whole | empty until its script runs | empty |
| Asks other hosts | no | its script comes from Redocly's servers unless `--inlineBundle` is given, and telemetry in the page is on unless it is switched off | no, once the script is among our files; a chat for the page's API, on by default on `localhost` only, sends the description to Scalar |
| Links from it to the documents | become links within the site | stay links to GitHub | stay links to GitHub |
| Lets a reader send a request | no | in the paid edition | yes, to a server that allows it. webb's refuses requests that a browser sends for another site's page |

- **It is the smallest whole.** The generators bring navigation, search, themes, languages and versions, of which webb needs the first. What webb needs beside that, they do with plugins and templates, which are a program too, in another language and with releases of their own to follow. Hugo is the nearest: it takes the documents as they are and is one file. But the API reference would have to be written in its templates, where following the references of an OpenAPI file is hard to write and harder to read.
- **Whoever works on webb can change it,** with the Go that is there already.
- **It is tested with the rest.** What breaks a page is found with the change that did it.
- **The price** is that nobody else keeps it: what we want of it, we write. Should the site come to need search, versions or translations, a generator is the better choice again, and the documents can move to it as they are.

## Publishing

Nothing publishes the website yet: when that happens, where and under which name is the owner's to decide. What is proposed is a workflow that makes it from `main` and gives it to GitHub Pages, which costs nothing and needs no server. Until the first release, the front page says what the README says: that there is none yet.

One version is published, that of `main`. When a release differs from it in a way that matters to a reader, the site is made from the release's tag instead.
