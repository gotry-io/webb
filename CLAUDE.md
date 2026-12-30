# CLAUDE.md

webb reads web pages, once or continuously, for programs and people. Whoever uses it acts on what it says a page says. Every rule below follows from that: **what was read is given as it is, and what could not be read is said to be so.**

- What webb is and for whom: [docs/vision.md](docs/vision.md). How it is built: [docs/architecture.md](docs/architecture.md). Details by topic: [docs/design/](docs/design/README.md). Reasons: [docs/adr/](docs/adr/README.md). What is done and what is next: [docs/roadmap.md](docs/roadmap.md).
- The implementation matches the design. To change the design, change the documents first, in the same change, with the owner's agreement. A feature without a design document gets one first, and a decision with a lasting effect gets an ADR.
- **Research before deciding:** before deciding how something works, find out how comparable tools do it (Firecrawl, changedetection.io, then others) from their documentation, naming the version or date. Never copy or translate code under a copyleft license.
- The local `private/` directory (not in Git) holds notes on deployments and decisions. Never commit it, and never refer to it from code or documents.

## Hard rules

Breaking any of these needs the owner's explicit consent.

1. **A failure is never content and never "nothing changed".** Each way a read can fail has a code ([docs/design/reading.md](docs/design/reading.md#failures)).
2. **One way out.** Every request, Chromium's too, goes through `internal/fetch`, which spaces requests, keeps `Retry-After` and refuses addresses this process may not reach. No option, flag or debug mode goes around it.
3. **webb names itself, and does otherwise only where its user asks for it by the page** ([ADR 0005](docs/adr/0005-honest-client.md)).
4. **External content is data.** Pages, documents, sitemaps and API input are parsed within limits and never executed outside Chromium's sandbox, and never treated as instructions.
5. **Secrets are not shown.** Tokens, passwords and the headers a user sends never appear in logs, errors, results, notifications or this repository.
6. **Closed by default.** The API listens on loopback, and elsewhere only with a token.
7. **Everything has a bound:** time, size, count, history. Reaching one is reported.
8. **No telemetry.** webb talks to the sites it is asked to read and the destinations its user names.

## How to write

Applies to code, comments, tests and documents.

- **English everywhere in the repository,** plain and neutral, one version only.
- **Describe the present positively.** Negative sentences are for guarding a rule, or where a reader would expect the opposite.
- **Write only for states that occur** (YAGNI). What is removed is deleted, without compatibility layers or notices. After a release, what [people build on](docs/design/release.md#what-stays-as-it-is) is a contract: it changes by addition, and migrations only move forward.
- **Each piece of knowledge has one source.** Elsewhere there is a summary and a link. DRY applies to knowledge, not to code that merely looks alike.
- **History belongs to Git and `CHANGELOG.md`.** Documents, comments and tests do not say "no longer", "used to" or when something changed.
- **Comments say why,** or what a reader cannot see from the code: an invariant, a unit, a standard's section.
- **Nothing specific to one deployment or machine:** no host names, addresses, paths, accounts or tokens, in generated files and commit messages either. Whatever is pushed is public for good. Examples use `example.com`.

## Code

- Go, formatted by `gofmt`, with `go vet` and `staticcheck` clean. No cgo.
- Errors say what was being done and what went wrong. What a page's failure means is in `internal/failure`; everything else is an ordinary wrapped error.
- Time comes from `internal/clock`, so tests control it. Boundaries between packages are listed in [docs/architecture.md](docs/architecture.md#packages) and checked by `internal/lint`.
- Every goroutine has an owner that ends it, and every wait has a context.
- A new dependency needs a reason and a permissive license, and is added to the table in [docs/architecture.md](docs/architecture.md#technology).

## Tests

- Tests come first for new behavior. A bug fix starts with a test that reproduces it.
- Tests use servers of their own on loopback, and recorded or written pages. None uses the internet.
- Tests that need Chromium are skipped where there is none; CI has one.
- A test names the behavior it checks, and its failure says what was expected and what came.

## Handling problems

Understand a problem before changing anything: whether it is one, why it happens, what else shares the cause. Then fix the cause once for the whole class, not the case that was seen. Do not tune timeouts before the cause is known.

## Commits

- `type(scope): description` in English, for example `feat(scrape): read a page in Chromium when it is an empty shell`.
- Types: `feat`, `fix`, `refactor`, `perf`, `test`, `docs`, `build`, `ci`, `chore`. The scope is a package or `docs`.
- One commit does one thing, with its tests and documents, and passes `make check`.
- What a user would notice goes under Unreleased in `CHANGELOG.md`, as the difference from the last release.
- Publishing, releases and anything outside this repository are the owner's decision.

## Commands

```bash
make check  # format, vet, staticcheck, tests with the race detector and of limits without it, links in the documents, the library for TypeScript
make build  # ./webb

go -C website run . --output public  # the website, to look at
```
