# The command line

```
webb scrape <url or file>...       Read pages, and files
webb crawl <url>                   Read a site
webb map <url>                     List a site's addresses

webb session login <url>...        Log in once, in a window, to read pages behind a login
webb session import <file> <url>... Take a login from a file of a browser or another tool
webb session set <name> <file>     Give a server a login under a name
webb session list                  List the logins of a server
webb session delete <name>...      Delete logins from a server

webb monitor add <name> <url>...   Watch pages, or a site
webb monitor list                  List the monitors
webb monitor show <name>...        Show monitors, their pages or their checks
webb monitor check <name>...       Check now, and say what was found
webb monitor pause <name>...       Stop checking for a while
webb monitor resume <name>...      Check on schedule again
webb monitor delete <name>...      Delete monitors with all they hold
webb monitor apply <file>...       Write the monitors of files
webb changes [<name>]              Show what changed, and follow it

webb destination list              List where a server's monitors can send changes
webb destination test <name>...    Send a test message

webb import changedetection <file> Print a backup of changedetection.io as monitors

webb serve                         Run the server
webb backup <file>                 Copy a server's data, also while it runs
webb mcp                           Give an AI assistant webb as a tool
webb version                       Print the version
```

The first three read by themselves, and a [session](#a-login) is a file they take. `import` reads a file too. Monitors live on a [server](#the-server), which the commands about them [talk to](#which-server).

`webb help <command>` begins with examples that can be typed as they stand. The command's own options follow, and then those it shares with others, by what they are about. `webb --help` and `webb --version` are understood, too.

## Output

- Results go to standard output, and everything else to standard error, so output can be piped.
- `webb scrape` prints Markdown, or the one thing it was asked for instead: another format, the [`--product`](products.md) or the [`--fields`](extraction.md) as a line of JSON, the `--entries` as a line of JSON each, or what a [language model](language-models.md) made of the page, the answer to `--ask` as a line of JSON and the `--summary` as text. Asked for several, or with `--json`, it prints JSON as the API gives it, an object a line. With `--output <file>` it writes that to a file, which stays as it is when no page can be read.
- **A page that could not be read** has a line of its own among the JSON of `webb scrape --json` and `webb crawl`, with its `url`, `read_at` and `error`, as among [the pages of a crawl](api.md#its-pages). So a program that reads the lines knows of each page what became of it, and need not read what standard error says to people. Without `--json`, `webb scrape` prints what it was asked for and nothing else.
- `webb crawl` prints one JSON object per line as pages are read. With `--output <directory>` it writes a file per page instead, in folders that follow the addresses: Markdown, or what `webb scrape` would print, and with `--json` what is printed without `--output`. It then prints the name of each file once it is written.
- `webb map` prints one address per line.
- When a limit leaves pages or addresses out, a line on standard error says how many. When there is nothing to print, one says why: what the paths or the search left out, or `robots.txt`.
- A picture is not printed into a terminal: `--output` names a file for it.
- `webb monitor list`, `show` and `webb changes` print for people: times are those of the machine's own time zone, and what a page said stands without control characters, so that a page cannot steer the terminal. With `--json` they print the API's JSON, one object a line: a monitor, a page, a check or a change.

## A file

```
$ webb scrape report.pdf
$ curl -s https://example.com/export | webb scrape -
```

`webb scrape` reads files of the kinds it reads from the web: [documents](documents.md), saved pages, text.

- **An argument with `://` is an address.** Any other that names a file is that file, and what names none is an address without its scheme: `example.com`. `-` is standard input.
- **What a file holds decides what it is,** and its name where the content does not say: `.csv`, `.tsv`, `.md`. At most 32 MB are read, as from the web.
- **It is read without a browser** and asked of nobody. So options that say how to ask a site or show a page, such as `--headers`, `--session` or `--actions`, are a mistake with one, and a page that only its scripts would fill carries a warning. In the JSON, `url` is the file as it was named, `final_url` is empty and `status` is 0. Links that a saved page has without their host stay so.

Files are for the command line alone. The server and the tools for an assistant read addresses: whoever may ask them for a page is not to be able to read the files of their machine.

## A login

What a session is and does: [sessions.md](sessions.md).

```
$ webb session login https://app.example.com --output work.json
Log in in the window that has opened, and press Enter here when you are done.
work.json holds a session for https://app.example.com: cookies: 3, local storage: 0, which ends on 2026-12-31 or before. Whoever has the file is logged in as you.
The pages also asked https://api.example.com, where it is not sent. If something is missing on a page later, log in again and name these too.

$ webb scrape https://app.example.com/reports --session work.json
```

- `login` needs a screen, and Chrome or Chromium on the same machine. `import` needs neither.
- Both write the file as a whole, and readable by its user only. A file that is there is replaced.
- What `scrape` and `crawl` read with it renews the file. With `webb monitor add`, `--session` is the name that the [server](sessions.md#on-a-server) has for one.
- `set` gives a server a login, in place of the one it has under that name: logging in again is the usual reason to give one. `list` and `delete` are about a server's, too. None of them shows what is in a login.

## Monitors

What a monitor is and does: [monitoring.md](monitoring.md).

### The commands

Comparable tools, from their documentation in December 2026:

| Tool | Commands |
|---|---|
| `gcloud scheduler jobs` | `create`, `update`, `list`, `describe`, `run`, `pause`, `resume`, `delete` |
| `temporal schedule` | `create`, `update`, `list`, `describe`, `trigger`, `toggle`, `delete` |
| `gh workflow` | `list`, `view`, `run`, `enable`, `disable`; `gh run watch` waits for the end |
| `kubectl` | `get`, `describe`, `delete`; files with `apply`, `diff`, `--dry-run=server` |
| `systemctl`, `journalctl` | `list-timers` shows the last and the next time; `--follow`, `--lines`, `--after-cursor` |
| Gatus, urlwatch | files only |

They agree on the thing first and then what is done to it, and on nearly the same words. webb takes these, with the API's names where it has some: `check`, `pause`, `resume`.

- **`add`** watches the pages named, or with `--site` the site at an address, as `webb crawl` reads it. It takes the [options](#options) of a crawl, and `--schedule`, which it needs, `--timezone`, `--notify`, `--notify-when`, `--notify-about`, `--notify-summary`, `--notify-screenshot` and `--keep-days`. What is as by default is not written. A name that is taken is refused, with what would change, because writing a monitor replaces it whole; `--replace` says that this is meant.
- **`add` says what its first check found,** in the words of `check`, so that a mistyped address or a page that asks for a login shows now and not in a day. It names the first page with its title, each value that [rules](extraction.md) took from it, how large its screenshot is where that is compared, and of a list how many entries it has, with the first and what of them is told: a selector that takes the wrong thing, or `nothing`, shows at once, too. With conditions it says how they stand on that page. It waits up to 30 seconds: few pages take longer, and for a large site a line says how to look later. The monitor is written either way, and ending the command does not end the check. After `--replace` the same holds if the monitor now reads anything else.
- **`add --dry-run`** writes nothing, as `(dry run)` behind the name says. It says what writing would do, and reads the first page to say the same of it: what the rules take from it, which [lines](reading.md#lines) its texts and patterns find, and what the [conditions](monitoring.md#conditions) make of the rest, with the numbers they take. The exit status is 1 when the page cannot be read.
- **Without `--notify` a line says that nobody is told,** since a watch that is silent looks like one that has seen nothing.
- **`list`** has a line for each: its state, how many pages it holds, when it was checked and will be, and what is wrong.
- **`show`** prints a monitor as it stands [in a file](#monitors-in-a-file), with how it is doing as comments, so that `webb monitor show pricing > monitors.yaml` begins a file. The values of headers, what actions type and what is secret in a destination are `…` in it. A comment then names the options to be filled in, and a file that still holds the mark is refused. `--pages` lists its pages, with why one could not be read, what a reader should know of it, and what [differed and was not told](monitoring.md#what-is-compared), and `--checks` its last checks.
- **`check`** waits until the check has ended, one that is under way if there is one. It shows what changed, as `webb changes` does, says how many pages it read, and gives the [warnings](reading.md#warnings) of those that have any. The exit status is 1 when something could not be read. Ending the command does not end the check.
- **`delete`** asks nothing: it was told the names.

There is no command that changes one option of a monitor. What is told of it is written whole, on one line or in a file, so it stands somewhere to be read.

### Changes

```
$ webb changes pricing
2026-12-01 09:30  pricing  changed  Plans and prices
  https://example.com/pricing
  - Pro: $20 a month
  + Pro: $25 a month
```

`webb changes` shows the newest 20, the last one at the end, of all monitors or of one, and with `--url` of one page. A difference is shown up to 4,000 characters, and `--json` gives it whole. The pages a monitor begins with are counted on one line, since nothing changed on them. Where there is nothing to show, a line on standard error names the command that says how the pages stand: they may never have been read.

A monitor with [conditions](monitoring.md#conditions) shows what became of each, and a change that met none is marked as held back:

```
2026-12-01 10:00  laptop  changed, held back  Example Laptop
  https://example.com/laptop
  not met: price falls by 5%: $1,299.00 → $1,249.00 (read as 1249)
  price: $1,259.00 → $1,249.00
```

What a [language model](language-models.md#a-monitor) said of a change stands there too:

```
2026-12-01 10:00  pricing  changed, held back  Plans and prices
  https://example.com/pricing
  Summary by claude-opus-5-6: A customer quote took the place of an older one.
  It does not matter, says claude-opus-5-6: only a quote was replaced.
  - “It just works.”
  + “We would not go back.”
```

One of a page that [looks different](screenshots.md#the-difference) says where. With `--screenshots <directory>`, a picture of it, [before above after](screenshots.md#what-a-person-is-shown), is written there, and the file's name stands below the change:

```
$ webb changes pricing-page --screenshots pictures
2026-12-01 09:30  pricing-page  changed  Plans and prices
  https://example.com/pricing
  The page looks different in one place:
  ~ 96 × 28, 374 pixels down, 420 across
  pictures/pricing-page-5f0c93ae-1024.png
```

So are those that `notify_screenshot` has [beside a text's change](screenshots.md#beside-a-change-of-what-a-page-says). Where there is none, the reason stands in the place of the name: `No picture: …`.

- `--last 50` shows more of them.
- `--follow` goes on with what comes, until it is stopped.
- `--cursor` begins after a change, and gives all that came since.

A program that reads along keeps the `id` of the last change it has worked through, and begins after it the next time. It gets every change once, in order, whatever came between:

```bash
webb changes --follow --json --cursor "$(cat last)" | while read -r change; do
  … && jq -r .id <<< "$change" > last
done
```

An id of another data directory is refused as `unknown_cursor`, since nobody could say what was missed.

While it follows, a server that does not answer is asked again until it does, and a line on standard error says so. One that did not answer at first is an error: the address may be wrong.

### Where changes are sent

`webb destination list` gives the names and kinds of the [destinations](notifications.md#which-there-are-and-whether-they-work) that `--notify` can name, and `webb destination test phone` sends one a message to try it. The exit status is 1 when it was not taken. They are written in the [server's](#the-server) environment, so no command adds one.

### Monitors in a file

For people who keep them in Git:

```yaml
# monitors.yaml
monitors:
  pricing:
    urls: [https://example.com/pricing]
    page:
      include: [.plans]
    schedule: every 30m
    notify: [team]

  docs:
    site: https://docs.example.com/guide
    limit: 500
    schedule: daily at 9:00
    timezone: Europe/Berlin
```

```
$ webb monitor apply monitors.yaml --dry-run
created    docs (dry run)
changed    pricing (dry run): schedule (every 1h, now every 30m)
unchanged  terms

In none of the files, and left as they are: old-page
```

Under each name stands what the [API](api.md#monitoring) takes, under the same names, and read as strictly.

- **Nothing is written unless everything can be.** The server first checks every monitor of the files, as `--dry-run` has it do, and only when it would take them all is one written. A mistake names the file, the line and the monitor: `monitors.yaml:8: pricing: schedule: …`.
- **A monitor that is in no file stays,** and is named at the end. `--delete-others` deletes these, with their history. Several files are applied in one command, so that a server's monitors can be spread over them and still be compared as one: `webb monitor apply monitors/*.yaml`.
- `--dry-run` says what would be written and deleted, and does neither. What may be secret is not shown; that it changed is said. Of a monitor that would be written and has conditions, or lines that are chosen, it also says what they make of its first page, as `webb monitor add --dry-run` does.
- A monitor that says the same is not touched. One that is paused stays paused.
- `apply` does not wait for the checks that follow. `webb monitor list` says how they went.
- A file without monitors is a mistake, and so is a name that comes twice.

**Why nothing is deleted unless it is asked for.** A monitor's history goes with it, and a server may have monitors from the command line, from an assistant or from another file. Kubernetes and Docker Compose decided the same: `kubectl apply` deletes only with `--prune`, and its documentation recommends deleting by name; `docker compose up` names what it does not know and removes it with `--remove-orphans`. Remembering which file wrote a monitor would tell such monitors apart. It would be a second truth beside the file, and Kubernetes has been looking for a sound way since version 1.5.

**Why YAML.** Three formats were compared:

| | For | Against |
|---|---|---|
| YAML | Tools that watch and tools that build use it (Gatus, Prometheus, urlwatch, GitHub Actions). Rules for [entries](extraction.md#entries) nest four levels deep and stay readable. What the API takes and shows is JSON, and can be pasted as it is | `#` begins a comment, `*` an alias, and a word without quotes may be a number |
| TOML | Every text is in quotes, so nothing is misread | Rules become headers such as `[monitors.blog.page.entries.fields.url]` |
| JSON | It is the API's | No comments |

YAML's traps are closed by reading strictly: every option knows what it takes, an option without a value, which is what `include: #price` says, is a mistake, and so is a second document or a key that comes twice.

There are no shared defaults. A destination has [a name](notifications.md#secrets) already, so its address changes in one place, and the rest is seldom the same. Who has many alike uses what YAML has: an anchor (`&usual`) on one monitor, and `<<: *usual` in the others. What a monitor says itself then replaces what it takes from there, `page` as a whole.

YAML is read by [go.yaml.in/yaml](https://github.com/yaml/go-yaml) (MIT and Apache-2.0, no dependencies of its own, kept by the YAML organization). The standard library has no reader for it, and this one says the line of each value.

### From another program

`webb import changedetection backup.zip > monitors.yaml` prints the watches of a changedetection.io as such a file, with a comment at each monitor on what came over differently and what did not. It asks no server. What becomes of each option: [import.md](import.md). The second word names the program, so that another can stand beside it.

### Which server

`--server` or `WEBB_SERVER` names it, `http://127.0.0.1:9322` unless said otherwise. Its token is read from `WEBB_TOKEN` only.

- **A token goes to a server on the internet over `https` only,** since it is sent with each request and whoever reads it on its way has the server. That is the rule for [a language model's key](language-models.md#naming-a-model), with the same exceptions: this machine and private networks, by an address such as `10.0.0.5` or a name such as `webb` or `webb.internal`. Else the command ends before it asks, and says what helps: the `https` address, or a tunnel, such as `ssh -L 9322:127.0.0.1:9322 <host>` with `http://127.0.0.1:9322`.

The requests go through `internal/fetch`, as all do, to this server and to no other: a redirect is not followed, so the token is sent nowhere else. The proxy for reading pages is not used for them.

## The server

`webb serve` runs until it is told to stop (`SIGINT`, `SIGTERM`), finishes the requests under way within 10 seconds, and leaves its crawls to go on at the next start.

- `--listen` is `127.0.0.1:9322` unless said otherwise. An address that other machines can reach needs `WEBB_TOKEN`, which has at least 16 characters. `WEBB_FEED_TOKEN`, with as many, lets feed readers in, to [the feed](notifications.md#its-login) alone.
- At `/mcp` it answers AI assistants, under the same rules as the API ([mcp.md](mcp.md#by-address)).
- `--data` is the directory it keeps its [data](../architecture.md#storage) in: `~/.local/share/webb`, or `~/Library/Application Support/webb` on macOS, unless said otherwise.
- Its pages come from the public internet only. `--allow-host` names a host of a private network it may read, and `--allow-private` allows all of them ([ADR 0006](../adr/0006-addresses-it-may-reach.md)).
- When its address or its data directory is in use already it does not start, and says which option names another. When it finds no browser it starts and says so, and so does each page that needs one.
- `WEBB_NOTIFY_<NAME>` in its environment holds the address of a [destination](notifications.md#secrets) that monitors then name.
- `WEBB_MODEL_URL`, `WEBB_MODEL` and `WEBB_MODEL_KEY` name a [language model](language-models.md#naming-a-model), for the requests and monitors that ask for one. `--model-daily-tokens` is what it may [use in a day](language-models.md#bounds), 1,000,000 unless said otherwise.
- It logs to standard error, one line an event: its start and stop, each crawl's start and end, each check of a monitor, and what could not be sent. Addresses that were asked for are not logged, since they can hold secrets.

### A copy of its data

`webb backup <file>` writes all that a server keeps to one file, while the server runs or not. It reads the [data directory](../architecture.md#storage) itself, the usual one or that of `--data`, and asks no server: what it copies holds the logins of [sessions](sessions.md), which the API shows to nobody. So it runs where the server does, as the same user.

- The copy is made by SQLite's `VACUUM INTO`: all of it as it was at one moment. Copying `webb.db` by other means while a server writes can give a broken one.
- The file appears once it is whole, in place of one of that name, and is readable by its user only. `-` is standard output, to have it leave a container.
- To use it, put it into an empty directory as `webb.db`. There it is a directory of its own, whose changes have ids of their own: a [cursor](api.md) that a program kept from before is refused, since the numbers of changes go on from the copy's last one, and it would miss some without a word.

## For an assistant

`webb mcp` is started by an AI assistant's program and answers it on standard input and output, until the input ends or it is told to stop ([mcp.md](mcp.md)). It reads the public internet only, unless `--allow-host` or `--allow-private` allow more, as the server does. With `--server` or `WEBB_SERVER` it also has the monitors of a server. An assistant that takes an address asks [the server](#the-server) itself.

## Exit status

| Status | Meaning |
|---|---|
| 0 | Everything asked for was read, or done |
| 1 | Something could not be read or done; what could was printed |
| 2 | The command, or a file it was given, was not understood; nothing was done |

`webb monitor add` ends with 1 when its first check could not read a page, as `check` does. The monitor is there and goes on trying, but a script that sets monitors up should not take a mistyped address for one that is watched. When the check takes longer than the command waits, nothing has failed yet, and it ends with 0.

A crawl that read no page ends with 1 whatever kept it from them, such as `robots.txt` or `--include-paths`, so that a script does not go on with nothing.

A command that is ended early says no more, leaves nothing of the browser behind, and ends with 1: by Ctrl-C, by `kill`, with its terminal, or when whoever reads its output has enough, as in `webb crawl https://example.com | head`.

A failure is one line on standard error: `webb: https://example.com/a: refused: example.com refused the request: status 403`. Where webb knows what helps, a line below says it: how to start a server that does not answer, whether `WEBB_TOKEN` is missing or wrong, which command lists the names there are.

A mistake is said as it was typed, with what was probably meant when that is plain: `webb: there is no option --field; did you mean --fields?`. That is a name webb has that is nearly the same, or that holds the word given, as `--max-depth` holds `--depth`. A few words that other programs have for the same are known as well, such as curl's `-H` and `fetch`, and an address alone is taken for one to `scrape`. A word that is no address behind those of `monitor add` is taken for the rest of a `--schedule every 30m` without its quotation marks. webb asks and does not guess: nothing is done.

## Options

Options have the API's names, defaults and [meaning](api.md), in the form of the command line: `include_paths` is `--include-paths`. Lists are given by repeating the option, and lists of plain words with commas too: `--formats markdown,links`.

- of a page: `--formats`, `--content main|all`, `--include`, `--exclude`, `--include-lines`, `--exclude-lines`, `--browser auto|always|never`, `--identity webb|browser|auto`, [`--actions`](actions.md), `--wait-for`, `--wait`, `--mobile`, `--viewport 1280x800`, `--full-page`, `--consent-banners`, `--addresses all|links|none`, `--inline-images`, `--pdf-pages`, [`--body`, `--method`](reading.md#forms-and-search-apis), [`--headers "Name: value"`](#secrets), `--session`, `--languages`, `--insecure`, `--timeout`.
- of a page's [product](products.md), and its [values and entries](extraction.md): `--product`, `--fields`, `--entries`.
- of what a [language model](language-models.md) makes of a page: `--ask`, `--summary`.
- which addresses belong: `--scope path|host|domain`, `--external-links`, `--include-paths`, `--exclude-paths`, `--match-full-url`, `--sitemap include|only|skip`, `--ignore-query`.
- `scrape`: those of a page, and `--json`, `--output`.
- `crawl`: those of a page and of which addresses belong, and `--limit`, `--max-depth`, `--ignore-robots`, `--delay`, `--concurrency`, `--json`, `--output`.
- `map`: those of which addresses belong, and `--search`, `--limit`, `--timeout`, `--json`.
- `session login`: `--output`; `session import`: `--output`; `session list`: `--json`.
- `monitor add`: those of a page and of `crawl` but `--json` and `--output`, and `--site`, `--schedule`, `--timezone`, `--notify`, `--notify-when`, `--notify-about`, `--notify-summary`, `--notify-screenshot`, `--keep-days`, `--replace`, `--dry-run`. `--notify` and `--notify-when` are repeated for several, since commas belong to what they take.
- `monitor show`: `--pages`, `--checks`, `--json`; `monitor list`: `--json`.
- `monitor apply`: `--dry-run`, `--delete-others`.
- `import changedetection`: none.
- `changes`: `--url`, `--last`, `--cursor`, `--follow`, `--screenshots`, `--json`.
- `destination list`: `--json`.
- all of `monitor`, `changes` and `destination`, and `session set`, `list` and `delete`: `--server`.
- `serve`: `--listen`, `--data`, `--allow-private`, `--allow-host`, `--browser-pages`, `--model-daily-tokens`; `backup`: `--data`.
- `mcp`: `--allow-private`, `--allow-host`, `--browser-pages`, `--server`.
- `scrape`, `crawl`, `map`, `serve`, `mcp` and `session login`, which open pages: `--browser-path`, `--browser-url`, `--no-sandbox`, `--proxy`.
- `scrape`, `crawl` and `serve`, which may ask a language model: [`--model-url`, `--model`, `--model-input`](language-models.md#naming-a-model).

`scrape`, `crawl` and `map` read this machine and its networks when an address they are given is there, by its name or by where that leads: `webb scrape http://localhost:3000`. From an address on the internet they are led to none there, by a redirect or by a page's scripts ([ADR 0006](../adr/0006-addresses-it-may-reach.md)).

`--proxy` takes the `http`, `https` or `socks5` address of a proxy, through which everything goes out, or the name of one that the environment holds as [`WEBB_PROXY_<NAME>`](reading.md#proxies). `scrape` and `crawl` also take several names with commas, for [a page that refuses](refusals.md#several-ways-out). `monitor add` has it too, for its page: names that the server's environment holds. The proxy looks names up itself, so webb's check of where they lead covers [only what can be seen from here](../adr/0006-addresses-it-may-reach.md): a server whose proxy stands in a private network can be made to read what that proxy reaches.

`--fields` takes one field and is repeated for others, since most rules are short:

```bash
webb scrape https://example.com/pricing --fields price=.plan-pro\ .price --fields 'buy=.plan-pro a@href'
webb scrape https://example.com/blog/feed.xml --entries '{}'
webb scrape https://example.com/blog --entries '{"selector": ".post", "fields": {"title": "h2", "url": "a@href"}}'
```

What follows the `=` is the field as the API has it: a selector, or an object when it begins with `{`, as in `--fields 'price={"path": "offers.0.price"}'`. No selector begins so. `--entries` is an object with rules of its own, and is written as in the API. A longer one is kept in a file: `--entries "$(cat posts.json)"`.

`--actions` takes one action, is repeated for others, and is done in this order. Before the `=` stands what to do and after it with what, or the action is the object the API has:

```bash
webb scrape https://example.com/shop --actions click=.show-all --actions scroll=10
webb scrape https://example.com/shop --actions '{"fill": "[name=q]", "with": "desk lamp"}' --actions press=Enter
```

`--ask` takes a question in words, or the object the API has when it begins with `{`:

```bash
webb scrape https://example.com/pricing --include .plans --ask "The plans, with their monthly price in dollars"
webb scrape https://example.com/pricing --ask "{\"schema\": $(cat plans.schema.json)}"
```

`WEBB_TOKEN`, `WEBB_FEED_TOKEN`, `WEBB_SERVER`, `WEBB_PROXY`, `WEBB_BROWSER_PATH`, `WEBB_BROWSER_URL`, `WEBB_MODEL_URL`, `WEBB_MODEL`, `WEBB_MODEL_KEY` and `WEBB_MODEL_INPUT` can be set in the environment, `WEBB_PROXY_<NAME>` for each [proxy](reading.md#proxies) with a name, `WEBB_BLOCK_<NAME>` for the file of each [list of hosts](reading.md#keeping-hosts-out) to keep out of a page, and a server's [`WEBB_NOTIFY_<NAME>`](notifications.md#destinations). `NO_COLOR` keeps differences without color in a terminal. A variable that is probably one of these, mistyped, is said on standard error, and the command goes on: `webb: the environment has WEBB_TOKN; did you mean WEBB_TOKEN?`.

### Secrets

A command line stays in the shell's history, and other users of the machine can see it. So an option that may hold a secret takes it from a file, too: with `@` and a file's name in place of its value, it is given once for each line of the file. With `@-` the lines come from standard input, as a password manager prints them. curl's `--header` takes both in this way.

```bash
webb scrape https://api.example.com/orders --headers @headers.txt
pass show example-key | webb scrape https://api.example.com/orders --headers @-
```

- These are `--headers`, with a `Name: value` on each line, and `--actions`, for the password that `fill` types.
- `--body @query.json` sends the whole file, without the line break at its end.
- The token is read from `WEBB_TOKEN` only, and a language model's key from `WEBB_MODEL_KEY`.
- A proxy with a password is given in `WEBB_PROXY` or [by name](reading.md#proxies), a login as [a file or a name](#a-login), and a destination by [its name](notifications.md#secrets).
