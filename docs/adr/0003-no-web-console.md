# 0003. No web console: command line, API and MCP

- Status: accepted
- Date: 2026-12-26

## Context

A web console needs a frontend stack, sessions, passwords and protection against cross-site requests, and every feature is then built twice. The users webb is for ([vision](../vision.md#who-it-is-for)) work in a terminal, in code or with an AI assistant.

## Decision

webb has no web console. Everything can be done in three ways, over the same operations:

- the **command line**, for people and scripts;
- the **HTTP API**, for programs;
- the **MCP server**, for AI assistants.

Results reach people where they already are: a message by email or chat holds the change itself, so nothing has to be opened to see it.

## Rationale

- The effort goes into reading and monitoring.
- A server without pages and sessions is a smaller target.
- Text output can be piped, scheduled, versioned and read by an assistant.

## Alternatives considered

- A console embedded in the executable: pleasant for a first look, but a second product to maintain.
- A read-only status page: `webb monitor list` answers the same question.

## Consequences

- People who want to pick page elements by clicking are better served by changedetection.io. In webb, an assistant connected over MCP writes the selector, or `webb scrape --include` tries one.
- The API covers everything the command line does, so anyone can build a console on it.
