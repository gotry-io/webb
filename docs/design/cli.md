# The command line

```
webb scrape <url>...     Read pages
webb crawl <url>         Read a site
webb map <url>           List a site's addresses
webb serve               Run the server
webb version             Print the version
```

`webb help <command>` lists a command's options.

## Output

- Results go to standard output, and everything else to standard error, so output can be piped.
- `webb scrape` prints Markdown. With `--format` naming one other format it prints that, and with several, or with `--json`, it prints JSON in the API's shape.
- `webb crawl` prints one JSON object per line as pages are read. With `--output <directory>` it writes one Markdown file per page instead, in folders that follow the addresses.
- `webb map` prints one address per line.
- Progress is shown only when standard error is a terminal.

## The server

`webb serve` runs until it is told to stop (`SIGINT`, `SIGTERM`), finishes the requests under way within 10 seconds, and leaves its jobs to go on at the next start.

- `--listen` is `127.0.0.1:9322` unless said otherwise. An address that other machines can reach needs `WEBB_TOKEN`.
- `--data` is the directory it keeps its [data](../architecture.md#storage) in: `~/.local/share/webb`, or `~/Library/Application Support/webb` on macOS, unless said otherwise.
- Its pages come from the public internet only. `--allow-host` names a host of a private network it may read, and `--allow-private` allows all of them ([ADR 0006](../adr/0006-addresses-it-may-reach.md)).
- It logs to standard error, one line an event: its start and stop, and each job's start and end. Addresses that were asked for are not logged, since they can hold secrets.

## Exit status

| Status | Meaning |
|---|---|
| 0 | Everything asked for was read |
| 1 | Something could not be read; what could was printed |
| 2 | The command was not understood |

A failure is one line on standard error: `webb: https://example.com/a: refused: status 403`.

## Options

Options carry the API's names in the form of the command line: `includeTags` is `--include-tags`. Lists are given by repeating the option or with commas.

- of a page: `--format`, `--full-page` (the page with its frame), `--include-tags`, `--exclude-tags`, `--browser auto|always|never`, `--wait-for`, `--mobile`, `--header`, `--language`, `--insecure`, `--timeout`.
- `scrape`: those of a page, and `--json`, `--output`.
- `crawl`: those of a page, and `--limit`, `--max-depth`, `--include-paths`, `--exclude-paths`, `--entire-domain`, `--subdomains`, `--external-links`, `--sitemap`, `--ignore-query`, `--ignore-robots`, `--delay`, `--concurrency`, `--output`.
- `map`: `--search`, `--limit`, `--sitemap`, `--subdomains`, `--ignore-query`, `--timeout`, `--json`.
- `serve`: `--listen`, `--data`, `--allow-private`, `--allow-host`, `--browser-pages`.
- everywhere pages are read: `--browser-path`, `--browser-url`, `--no-sandbox`, `--proxy`.

`WEBB_TOKEN`, `WEBB_PROXY`, `WEBB_BROWSER_PATH` and `WEBB_BROWSER_URL` can be set in the environment. The token is read from there only, since a command line can be seen by other users of the machine.
