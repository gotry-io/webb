# Releases

A release is one commit of `main`, built by GitHub Actions from its tag. The owner pushes the tag, and nothing else publishes a version. How people install one is in [install.md](../install.md).

## What a release consists of

| Part | Contents |
|---|---|
| `webb-<system>-<machine>.tar.gz` | The program for Linux and macOS (`linux`, `darwin`) on `amd64` and `arm64`, its license and those of what it holds |
| `ghcr.io/gotry-io/webb` | The image for Linux on both machines: the program with Chromium and fonts |
| `install.sh` | Puts the right archive's program in place |
| `compose.yaml`, `seccomp.json`, `webb.service` | Running the server with Docker or systemd |
| `webb.rb` | The [formula](#homebrew) for Homebrew |
| `SHA256SUMS` | The checksums of all files |

File names hold no version, so that `releases/latest/download/<name>` always works. Notes are the version's section of `CHANGELOG.md`.

## How it is built

- The [Dockerfile](../../Dockerfile) is the only place that builds what is published, archives and image alike, with one compiler pinned by its digest. The same commit gives the same archives on every machine: `docker build --target archives --output dist --build-arg VERSION=0.1.0 .`
- `packaging/` holds the scripts it runs and the files a release offers.
- [release.yml](../../.github/workflows/release.yml) runs on a tag `v*`:
  1. everything [ci.yml](../../.github/workflows/ci.yml) checks, on Linux and macOS;
  2. the archives, whose program must say the tag's version;
  3. the image, on a machine of each kind. `packaging/check-image.sh` runs it from `compose.yaml` and checks that it refuses to start without a token, reads a page its scripts write, keeps Chromium in its sandbox, keeps its data over a restart and stops cleanly. What was checked is what is published;
  4. the image's names, the attestations, and last the release itself.
- A job has the permissions it needs and no other. There are no secrets beside the token GitHub gives a run. The actions used are GitHub's own, pinned to commits.
- Between releases, [ci.yml](../../.github/workflows/ci.yml) checks each push on Linux and once a day on macOS, whose runners are few. [image.yml](../../.github/workflows/image.yml) builds and checks the image once a day and on changes to how it is packaged, and publishes nothing.

## Versions and names

- Versions follow [Semantic Versioning](https://semver.org). The tag is `v0.1.0`, the version `0.1.0`.
- The image `0.1.0` is published once and stays as it is. `0.1` and `latest` move with each version, and each week.
- `0.2.0-rc.1` is a pre-release: it moves neither `0.1`, `latest` nor what `releases/latest` gives.

## What stays as it is

From the first release on, people build on what a version gives them. That changes by addition only:

| | Kept | Free to change |
|---|---|---|
| [API](api.md) and [webhooks](notifications.md#webhooks) | Routes, options and their defaults, members of answers, error codes and their status, event types, the signature and `webhook-id` | The words of messages and warnings, the form of a cursor |
| [Command line](cli.md) | Commands, options in their long form, exit codes, environment variables, what goes to standard output and what to standard error, the JSON | What is printed for people: tables, messages, help |
| [The library for TypeScript](typescript.md) | What it exports, the methods with their arguments, the options, the members and codes of its error, and what it asks for again | How long the pauses are; the types, which follow the API's description |
| Files | [Monitors](cli.md#monitors-in-a-file), [sessions](sessions.md) and all else that a user writes; the names of the files that `webb crawl --output` writes; a [copy](cli.md#a-copy-of-its-data) of the data, and the data directory, which a newer webb takes over | The tables in the database. An older webb does not open what a newer one wrote |
| [Messages](notifications.md#messages) and the [feed](notifications.md#a-feed) | The ids of the feed's entries, so that none is new twice | Their words and looks |
| [For assistants](mcp.md) | Names of tools and arguments | Descriptions and answers, which are for a model to read |
| Installing | The names of the files of a release, of the image and of its user, its port and its volume, and the variables of `install.sh` | What else is in the image, its Chromium among it |
| To the sites | The name `webb` in `User-Agent` and for `robots.txt` | |

- **What grows is not a break.** An answer may get members, and a set of values such as `code`, `state` or `kind` may get values. A program passes over those it does not know, and answers a webhook of an unknown type with 2xx.
- **What webb reads out of a page gets better, and so it changes:** the Markdown, the main content, the title, the values of a product, which banner is left out, and which failure a page is. A monitor [does not take that for a change of the page](monitoring.md#on-a-server). Whoever needs what a page was, whatever webb makes of it later, asks for `raw`.
- **What cannot be done by addition** waits for the next major version, and stands first in its notes, with what to do. The API has its version in its routes: there it is a `/v2` beside `/v1`. Before 1.0 a minor version may break the rest in the same way, and a patch never does.
- **webb is a program,** and its Go packages are internal. Other programs ask a server.

## Keeping current

- Chromium reads what strangers wrote, so its fixes cannot wait for webb's next version. Every Monday the latest release's image is built again from its tag, checked, and put under `0.1` and `latest`. Debian's packages are therefore not pinned: each build takes that day's.
- GitHub stops the schedule of a repository that had no commit for 60 days, and says so by email. The workflow can also be started by hand, on the latest release's tag.
- The base images, the actions and the Go modules are pinned, and Dependabot proposes newer ones each week.
- `seccomp.json` is [Docker's default profile](https://github.com/moby/profiles) at `seccomp/v0.3.0` and one rule. With `default.json` of a newer one:

  ```bash
  jq '.syscalls += [{"names": ["chroot", "clone", "unshare"], "action": "SCMP_ACT_ALLOW"}]' default.json > packaging/seccomp.json
  ```

- `licenses/pdfium.txt` holds the licenses of PDFium and its parts, which its Go module leaves out. It follows that module.

## What is signed

Every file and the image have an [artifact attestation](https://docs.github.com/en/actions/concepts/security/artifact-attestations): a statement, signed through Sigstore with the run's own short-lived identity, that this repository's workflow made it from that commit. [Checking one](../install.md#checking-a-download) takes the `gh` command. With immutable releases switched on, GitHub also refuses to change a release's files and its tag.

- There is no key to keep, lose or renew. Cosign gives the same signature through the same service, and would be a second thing to explain.
- There is no separate list of components (SBOM): the program holds the list of its modules (`go version -m webb`), and the image the list of its packages. Scanners read both.
- The macOS programs are not notarized, which takes a paid Apple account. macOS stops only files that a web browser downloaded.

## The image

Measured on arm64 in December 2026, with Noto's fonts:

| | Debian 13, `chromium-headless-shell` | Debian 13, `chromium` | Alpine 3.24, `chromium-headless-shell` |
|---|---|---|---|
| Size, and compressed | 821 MB, 384 MB | 989 MB, 443 MB | 917 MB, 430 MB |
| Chromium | 156.0.8078.159, the newest of Google's extended stable branch, 3 days after it | the same | 158.0.8127.107, three updates behind the stable branch |
| Text | every script tried | | no Indic, Thai, Khmer and Burmese without more packages; Arabic letters unconnected |

- **Debian's `chromium-headless-shell`:** the smallest, and its security team follows a branch Google maintains. Without Mesa's drivers for graphics cards, which Chromium does without here, it is 640 MB, and 319 MB to download. Google's own builds, Chrome for Testing, are newer, but Google asks to show only trustworthy pages in them.
- **Fonts:** Noto for the world's scripts and emoji, and Liberation, which has the widths of Arial, Times and Courier that pages are laid out for.
- **One image:** who needs no browser has the archive, a single file that needs nothing beside it. A second image would double what is built, checked and explained.
- **A user of its own,** 10001, which owns `/data` and nothing else.
- **`tini` is the first process:** Chromium leaves processes behind that only the first one can end.
- **The health check** asks `GET /health` through `bash`, which is there, so no tool is added for it.
- **Memory:** 16 MB at rest, and about 220 MB while two simple pages are shown. Chromium's shared memory is in `/tmp`, so `/dev/shm` needs no size.

### The sandbox

Chromium isolates each page in a user namespace of its own. Docker's default rules refuse a container the calls for this. The choices:

| Setting | Effect |
|---|---|
| `seccomp.json`: Docker's rules, with `clone`, `unshare` and `chroot` allowed | Works with every capability dropped and a read-only file system. Chosen, as Playwright does for untrusted pages |
| `SYS_ADMIN` with `no-new-privileges` | Works, and no process holds the capability, but Docker then allows some twenty more calls, `mount` and `bpf` among them |
| `seccomp=unconfined` | Works, without any of Docker's rules |
| `--no-sandbox` | One wall less between a page and the token, the data and the network |

The image never gives up the sandbox by itself. Without the profile, pages are read plainly, with a warning, and one that is empty without its scripts fails with `browser`.

## Homebrew

Each release holds `webb.rb`, a formula for its archives. A tap is a repository `homebrew-tap` with that file under `Formula/`; a new version is a copy of the new file. It comes with the first release. Homebrew's own collection builds from source and asks for a project that is known already, so it comes later.

A formula rather than a cask: Homebrew quarantines what a cask downloads, and macOS would then refuse a program that is not notarized.

## Making a release

Once, before the first:

1. In the organization's settings, under Packages, allow public packages.
2. In the repository's settings, under Releases, switch on release immutability.
3. In the repository's settings, under Rules, let only the owner make, move and delete tags `v*`.

Every time:

1. In `CHANGELOG.md`, put what is under Unreleased under `## [0.1.0] - 2026-12-31`, and commit it to `main`.
2. `git tag v0.1.0 && git push origin v0.1.0`.
3. When the run has ended, copy `webb.rb` to the tap.

After the first, make the package public on its settings page, if GitHub created it private. This cannot be undone. Then remove from the README and [install.md](../install.md) that there is no release.

If a run fails, nothing is announced yet. After a passing problem, run its failed jobs again. Otherwise delete the tag, fix, and tag again; once the release is out, the fix is a new version.

## Why not a release tool

As of December 2026, Caddy and ntfy release with GoReleaser, and Miniflux with `make` in a workflow. What GoReleaser would do for webb is a loop over four platforms, a checksum and a template, together about twenty lines of `packaging/archives.sh` that anyone can run and read. It would add a configuration of its own, a tool with access to publish, and its deprecations to follow. Firecrawl and Crawl4AI publish images only (Crawl4AI's is 2.2 GB), and changedetection.io runs its browser in a second container with `SYS_ADMIN`; one image that a profile of three calls keeps in the sandbox is simpler to start and safer.
