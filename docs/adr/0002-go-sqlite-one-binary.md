# 0002. Go, SQLite, one executable

- Status: accepted
- Date: 2026-12-26

## Context

webb is run by people on their own servers and laptops. Every service beside it is one more thing to install, update and back up.

## Decision

- webb is written in Go and built without cgo, as one static executable per platform.
- State is in SQLite, in one directory. Page contents are files in the same directory, compressed with zstd and named by their hash.
- The command line, the server and the MCP server are the same executable.
- Chromium is a separate program that webb starts or connects to when a page needs it.

## Rationale

- One file to download, one directory to back up.
- Waiting for many slow hosts at once is what Go's runtime does well.
- The HTML, SQLite and DevTools libraries webb needs exist in pure Go under permissive licenses.
- SQLite handles the load by a wide margin: a server that reads a page every second writes a few rows a second.

## Alternatives considered

- PostgreSQL and a queue, as Firecrawl's full server uses: needed to spread work over machines, which is outside the [scope](../vision.md#scope).
- Rust: smaller in memory, but the libraries for HTML and the browser are less complete, and the network is what limits webb.
- Python, as changedetection.io uses: harder to ship as one file.

## Consequences

- One server process owns a data directory. Two servers do not share one.
- Libraries that need cgo are not used.
