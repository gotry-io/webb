# Contributing to webb

Thanks for your interest. People act on what webb tells them a page says, so changes are designed before they are built, and the rules in [CLAUDE.md](CLAUDE.md) apply to every contribution, whoever or whatever writes it.

## Before you start

- **Bugs:** open an issue with what its form asks for. For a page that is read wrongly, include its address and the part that is wrong.
- **Security issues:** do not open a public issue; see [SECURITY.md](SECURITY.md).
- **Features and design changes:** open an issue first, so that we agree on the design before you write code. The [scope](docs/vision.md#scope) says what belongs in webb.

## Development

You need Go, in the version `go.mod` names, Chrome or Chromium for the tests that use a browser, and Node 24 or later for those of the [library for TypeScript](docs/design/typescript.md).

```bash
make build  # ./webb
make check  # what every change passes

go generate ./clients/typescript/generate  # after a change of the API's description
```

[docs/architecture.md](docs/architecture.md#packages) says which package owns what.

## Pull requests

- One change per pull request, with tests for changed behavior and the documents it affects. A bug fix starts with a test that reproduces the bug.
- Commit messages: `type(scope): description`, with the types `feat`, `fix`, `refactor`, `perf`, `test`, `docs`, `build`, `ci` and `chore`.
- User-visible changes go under Unreleased in [CHANGELOG.md](CHANGELOG.md).
- What [people build on](docs/design/release.md#what-stays-as-it-is), such as the API, the command line and the files, changes by addition.
- A new dependency needs a reason and a license compatible with Apache-2.0. Code under GPL, AGPL or LGPL cannot be accepted, nor can code translated from it.
- Everything in the repository is written in English.

By contributing you agree that your contributions are licensed under the [Apache License 2.0](LICENSE).
