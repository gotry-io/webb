# The command line

```
webb scrape <url>...     Read pages
webb crawl <url>         Read a site
webb map <url>           List a site's addresses
webb serve               Run the server
webb mcp                 Give an AI assistant webb as a tool
webb version             Print the version
```

`webb help <command>` lists a command's options.

## Output

- Results go to standard output, and everything else to standard error, so output can be piped.
- `webb scrape` prints Markdown. With `--formats` naming one other format it prints that, and with several, or with `--json`, it prints JSON as the API gives it.
- `webb crawl` prints one JSON object per line as pages are read. With `--output <directory>` it writes one Markdown file per page instead, in folders that follow the addresses.
- `webb map` prints one address per line.
- When a limit leaves pages or addresses out, a line on standard error says how many.
- Progress is shown only when standard error is a terminal.

## The server

`webb serve` runs until it is told to stop (`SIGINT`, `SIGTERM`), finishes the requests under way within 10 seconds, and leaves its crawls to go on at the next start.

- `--listen` is `127.0.0.1:9322` unless said otherwise. An address that other machines can reach needs `WEBB_TOKEN`.
- `--data` is the directory it keeps its [data](../architecture.md#storage) in: `~/.local/share/webb`, or `~/Library/Application Support/webb` on macOS, unless said otherwise.
- Its pages come from the public internet only. `--allow-host` names a host of a private network it may read, and `--allow-private` allows all of them ([ADR 0006](../adr/0006-addresses-it-may-reach.md)).
- `WEBB_NOTIFY_<NAME>` in its environment holds the address of a [destination](notifications.md#secrets) that monitors then name.
- It logs to standard error, one line an event: its start and stop, each crawl's start and end, each check of a monitor, and what could not be sent. Addresses that were asked for are not logged, since they can hold secrets.

## For an assistant

`webb mcp` is started by an AI assistant's program and answers it on standard input and output, until the input ends or it is told to stop ([mcp.md](mcp.md)). It reads the public internet only, unless `--allow-host` or `--allow-private` allow more, as the server does.

## Exit status

| Status | Meaning |
|---|---|
| 0 | Everything asked for was read |
| 1 | Something could not be read; what could was printed |
| 2 | The command was not understood |

A failure is one line on standard error: `webb: https://example.com/a: refused: example.com refused the request: status 403`.

## Options

Options have the API's names, defaults and [meaning](api.md), in the form of the command line: `include_paths` is `--include-paths`. Lists are given by repeating the option, and lists of plain words with commas too: `--formats markdown,links`.

- of a page: `--formats`, `--content main|all`, `--include`, `--exclude`, `--browser auto|always|never`, `--wait-for`, `--wait`, `--mobile`, `--viewport 1280x800`, `--full-page`, `--inline-images`, `--pdf-pages`, `--headers "Name: value"`, `--languages`, `--insecure`, `--timeout`.
- which addresses belong: `--scope path|host|domain`, `--external-links`, `--include-paths`, `--exclude-paths`, `--match-full-url`, `--sitemap include|only|skip`, `--ignore-query`.
- `scrape`: those of a page, and `--json`, `--output`.
- `crawl`: those of a page and of which addresses belong, and `--limit`, `--max-depth`, `--ignore-robots`, `--delay`, `--concurrency`, `--output`.
- `map`: those of which addresses belong, and `--search`, `--limit`, `--timeout`, `--json`.
- `serve`: `--listen`, `--data`, `--allow-private`, `--allow-host`, `--browser-pages`.
- `mcp`: `--allow-private`, `--allow-host`, `--browser-pages`.
- everywhere pages are read: `--browser-path`, `--browser-url`, `--no-sandbox`, `--proxy`.

`WEBB_TOKEN`, `WEBB_PROXY`, `WEBB_BROWSER_PATH` and `WEBB_BROWSER_URL` can be set in the environment. The token is read from there only, since a command line can be seen by other users of the machine.
