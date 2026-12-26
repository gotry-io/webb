# Documentation

| Document | Contents |
|---|---|
| [guide.md](guide.md) | The way in: from installing webb to a message when a page changes |
| [recipes/](recipes/README.md) | Tasks people have, each complete: watching, reading, using webb from a program |
| [vision.md](vision.md) | The problem, who webb is for, what sets it apart, scope and constraints |
| [architecture.md](architecture.md) | How webb is built: its parts, how a page is read, storage, security, technology, packages |
| [install.md](install.md) | Installing, running as a service, updating, backing up |
| [roadmap.md](roadmap.md) | Milestones, what each contains and when it is done |
| [mcp.md](mcp.md) | How to add webb to an AI assistant |
| [design/](design/README.md) | Detailed design by topic; details are authoritative there |
| [adr/](adr/README.md) | Decision records: context, rationale and rejected alternatives |

How to work on webb (conventions for code, documents, tests and commits) is in [CONTRIBUTING.md](../CONTRIBUTING.md) and [CLAUDE.md](../CLAUDE.md).

**Maintenance**

- A feature has a design document before it has code. When the two disagree, the document is changed first.
- Each piece of knowledge is written in one place; elsewhere there is a summary and a link.
- A document is also a page of the [website](design/website.md), and a link to a file or a section that is not there fails `make check`.
- Documents describe the current state. History is in git and in the [changelog](../CHANGELOG.md).
