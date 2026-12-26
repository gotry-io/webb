# The website

A front page, the documentation and the API reference as web pages, for people who have not seen the repository. This is a draft: nothing is built or published. How it looks is decided separately.

## What it has to do

- **The repository is its only source.** A page is one of the Markdown documents in `docs/`, and the API reference is [`openapi.json`](openapi.md). Nothing is written for the website but its front page.
- **Static files,** which any web server or host for static pages can give out.
- **No tracking, and nothing from other hosts:** no fonts, scripts or pictures. webb has [no telemetry](../architecture.md#security), and its website has none either.
- **It is read without scripts.** So it opens fast, on a phone too, and webb reads it with a plain request.
- **Each page is there as Markdown too,** for assistants, and [`llms.txt`](https://llmstxt.org) lists them.
- **A broken link stops the build.** The documents link to each other and into each other's sections, some 300 times.

## What there is

Compared in December 2026, from their documentation, and by building the 34 documents of `docs/` with each:

| | A program of our own, with [goldmark](https://github.com/yuin/goldmark) 2.2 | [Hugo](https://gohugo.io) 0.173 | [VitePress](https://vitepress.dev) 1.6 | [Astro Starlight](https://starlight.astro.build) 0.43 |
|---|---|---|---|---|
| Is | about 320 lines of Go in a prototype, the API reference among them | one program of 20 MB, and templates of our own | 173 npm packages, 100 MB | 413 npm packages, 201 MB |
| Takes the documents as they are | yes | yes; the title is to be taken from the text | yes | no: each needs a `title` in front, so they are copied and changed first |
| Links between documents | followed, sections too; a broken one is an error | followed | followed; a broken page is an error, and so is each link to a file outside `docs/`, unless all are ignored | left as they are, to `.md` files the site does not have |
| Pages as Markdown, `llms.txt` | a few lines | an output format, and a template | [a plugin](https://github.com/okineadev/vitepress-plugin-llms) | [a plugin](https://github.com/delucis/starlight-llms-txt) for `llms.txt` |
| Search | none | none | in the browser | in the browser |
| Scripts on a page | none | none | four, and two fonts | five |
| Built in | 0.03 s | 0.1 s | 1.9 s | 1.7 s, once the documents were changed |
| License | MIT | Apache-2.0 | MIT | MIT |

Of comparable projects, changedetection.io's site is made with Drupal, Firecrawl's documentation with Mintlify, a hosted service, those of Crawl4AI, ntfy and uv with MkDocs, urlwatch's with Read the Docs, and GoReleaser's with Hugo.

For the API reference:

| | Our own program | [Redoc](https://github.com/Redocly/redoc) 3.4 | [Scalar](https://github.com/scalar/scalar) 1.89 |
|---|---|---|---|
| Is | HTML, written when the site is built | one HTML file with its script | a script that draws the page in the browser |
| To load | 8 KB for 21 operations | 700 KB, all compressed | 1.4 MB |
| Without scripts | whole | empty until its script runs | empty |
| Asks other hosts | no | its script comes from Redocly's servers unless `--inlineBundle` is given, and telemetry in the page is on unless it is switched off | no, once the script is among our files; a chat for the page's API, on by default on `localhost` only, sends the description to Scalar |
| Links from it to the documents | become links within the site | stay links to GitHub | stay links to GitHub |
| Lets a reader send a request | no | in the paid edition | yes, to a server that allows it. webb's refuses requests that a browser sends for another site's page |

## The proposal

**A program of our own, in `website/`.** It reads `docs/` and `openapi.json` and writes the site to a directory: `go run ./website --output public`.

- **It is the smallest whole.** The generators bring navigation, search, themes, languages and versions, of which webb needs the first. What webb needs beside that, they do with plugins and templates, which are a program too, in another language and with releases of their own to follow. Hugo is the nearest: it takes the documents as they are and is one file. But the API reference would have to be written in its templates, where following the references of an OpenAPI file is hard to write and harder to read.
- **Whoever works on webb can change it,** with the Go that is there already.
- **It is tested with the rest.** `make check` builds the site in memory, so a broken link, a document without a title or an operation the reference cannot show is found with the change that made it.
- **The price** is that nobody else keeps it: what we want of it, we write. Should the site come to need search, versions or translations, a generator is the better choice again, and the documents can move to it as they are.

It is a module of its own, with a `go.mod` in `website/`, so that goldmark is no dependency of webb. goldmark (MIT) follows CommonMark, reads GitHub's tables and has no dependencies.

### The pages

| Address | From |
|---|---|
| `/` | the front page, a template |
| `/guide`, `/recipes/…`, `/install`, `/mcp` | the documents of these names |
| `/api` | `openapi.json`: the operations by tag, each with its options, an example, its answers and errors |
| `/design/…`, `/adr/…`, `/vision`, `/architecture`, `/roadmap` | the documents: how webb works, and why |
| `/guide.md` and so on | the documents themselves |
| `/openapi.json`, `/llms.txt`, `/sitemap.xml` | the description, and the lists of the pages |

- The navigation names the first four rows. The rest is reached from where the documents link to it.
- A link to a file that is no page, such as one to the code, leads to the repository. An absolute link to a document in the repository, as the API's description has them, becomes one to its page.
- Each page names its Markdown with `rel="alternate"`, as the proposal for `llms.txt` has it.
- What is typed, what comes back and what a file holds look different. Code is not colored by its grammar: that takes a second library, and tells a reader of three lines little. Lines that were added and removed are colored, since these are what webb is about.
- **Search is left out** at first. The site has some thirty pages, the reference is one page, and every browser searches in it. A script that searches `llms.txt` can be added when somebody misses it.

### Publishing

A workflow builds the site from `main` and gives it to GitHub Pages, which costs nothing and needs no server. When, and under which name, is decided separately. Until the first release, the site says what the README says: that there is none yet.

One version is published, that of `main`. When a release differs from it in a way that matters to a reader, the site is built from the release's tag instead.
