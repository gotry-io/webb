# Architecture decision records

One record per decision with a lasting effect on the design: context, decision, rationale, alternatives, consequences.

**Amendment rule:** until version 1.0 a record is revised in place and describes the current decision; earlier versions are in git. From 1.0 on, an accepted record stays as it is, and a new one supersedes it.

| No. | Decision | Status |
|---|---|---|
| [0001](0001-read-once-and-keep-reading.md) | Reading once and monitoring are one program | Accepted |
| [0002](0002-go-sqlite-one-binary.md) | Go, SQLite, one executable | Accepted |
| [0003](0003-no-web-console.md) | No web console: command line, API and MCP | Accepted |
| [0004](0004-one-api-of-its-own.md) | One API of webb's own | Accepted |
| [0005](0005-honest-client.md) | webb says who it is, unless its user has it do otherwise | Accepted |
| [0006](0006-addresses-it-may-reach.md) | A server reaches the public internet only | Accepted |
| [0007](0007-optional-language-models.md) | Language models are optional and the user's own | Accepted |
| [0008](0008-a-change-is-confirmed.md) | A change is what two reads agree on | Accepted |
| [0009](0009-read-both-ways.md) | A page with scripts is read both ways | Accepted |
| [0010](0010-a-session-is-for-named-hosts.md) | A session is for the hosts its user named | Accepted |
| [0011](0011-a-consent-banner-is-not-answered.md) | A consent banner is left out, and not answered | Accepted |
