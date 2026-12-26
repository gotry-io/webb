# 0001. Reading once and monitoring are one program

- Status: accepted
- Date: 2026-12-26

## Context

Tools that read pages on request and tools that watch pages have grown apart. In December 2026:

- [Firecrawl](https://github.com/firecrawl/firecrawl#what-runs-where) scrapes, crawls and maps, and its hosted service also monitors. Its open source editions do not. In Firecrawl Local, [crawl and batch jobs live in memory](https://github.com/firecrawl/firecrawl/tree/main/apps/local#limits) and end with the server.
- [changedetection.io](https://github.com/dgtlmoon/changedetection.io) watches pages and tells people through many channels. It reads the addresses it is given and does not crawl.

## Decision

webb does both. Reading is one engine, used by a request, a crawl and a monitor with the same options. A monitor stores no reading rules of its own: it holds what a request would ask, a schedule, and where to send changes.

## Rationale

- What a user tries once is what the monitor will do, so a monitor is written by trying a command.
- Improvements to reading reach monitoring without further work.
- Watching a whole site is the crawl on a schedule, which neither kind of open source tool offers.

## Alternatives considered

- Monitoring alone, reading through another service: the quality of every change then depends on a program webb does not control.
- Reading alone: open source tools already do it well, and nothing would set webb apart.

## Consequences

- Jobs, monitors and what they read are stored on disk and outlive a restart ([architecture](../architecture.md#storage)).
- Reading once needs no server and no storage: the command line does it in one process.
