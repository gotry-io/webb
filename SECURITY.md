# Security policy

webb is in development. Security fixes go into the latest release.

Please do not report security issues in public issues. Use "Report a vulnerability" on this repository's Security tab (GitHub private vulnerability reporting). Replies and follow-up happen there.

Please include, where possible: the version or commit, the command or request, how to reproduce the problem, and its impact.

What webb protects against, and how, is described in [docs/architecture.md](docs/architecture.md#security) and [ADR 0006](docs/adr/0006-addresses-it-may-reach.md). Of particular interest: reaching a private address through a server that should refuse it, reading the API without its token, content that escapes a parser's limits, and secrets that appear in output.
