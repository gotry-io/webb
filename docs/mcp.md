# webb in an AI assistant

With webb as a tool, an assistant reads pages itself: whole, with what scripts add, and with a clear answer when a page could not be read. webb speaks the [Model Context Protocol](https://modelcontextprotocol.io), which most assistants know. It runs on your machine, started by the assistant's program, and needs no account and no server.

## Add it

`webb` has to be [installed](../README.md#install).

**Claude Code**

```bash
claude mcp add --scope user webb -- webb mcp
```

Without `--scope user` it is added for the current project only. ([Documentation](https://code.claude.com/docs/en/mcp))

**Codex**

```bash
codex mcp add webb -- webb mcp
```

or in `~/.codex/config.toml` ([documentation](https://developers.openai.com/codex/mcp)):

```toml
[mcp_servers.webb]
command = "webb"
args = ["mcp"]
```

**Gemini CLI**

```bash
gemini mcp add --scope user webb webb mcp
```

([Documentation](https://geminicli.com/docs/tools/mcp-server/))

**Claude Desktop, Cursor, VS Code and others** read a JSON file:

```json
{
  "mcpServers": {
    "webb": {
      "command": "webb",
      "args": ["mcp"]
    }
  }
}
```

| Assistant | File | Beside `command` and `args` |
|---|---|---|
| [Claude Desktop](https://modelcontextprotocol.io/docs/develop/connect-local-servers) | `claude_desktop_config.json`, opened by Settings > Developer > Edit Config. Start Claude Desktop again afterwards | |
| [Cursor](https://cursor.com/docs/mcp) (Grok Build) | `~/.cursor/mcp.json`, or `.cursor/mcp.json` in a project | `"type": "stdio"` |
| [VS Code](https://code.visualstudio.com/docs/copilot/customization/mcp-servers) with Copilot | `~/.copilot/mcp-config.json`, or `.mcp.json` in a project | `"type": "stdio"`, `"tools": ["*"]` |

A program with windows often does not know the folders your terminal looks in. If it cannot find `webb`, give the whole path as `command`: `which webb` prints it.

## Use it

Ask as you would anyway:

- "Read https://example.com/pricing and compare the plans."
- "Find what the documentation at docs.example.com says about backups."
- "Go through the guide at docs.example.com/guide and list what changed for version 3."

The assistant has three tools for this: `scrape` reads a page or a document, `map` finds pages on a site, and `crawl` reads many pages. Their options are those of the [command line and the API](design/api.md). Long pages reach the assistant in parts, so it takes no more than it needs.

## Let it watch pages

A monitor goes on when the conversation has ended, so it lives on a [server](../README.md#run-a-server). Name yours, and the assistant can also write and read its [monitors](design/monitoring.md):

```bash
claude mcp add --scope user webb -- webb mcp --server http://127.0.0.1:9322
```

- "Watch the price on https://example.com/laptop and tell the team when it falls below 1,000."
- "What has changed on the pages I watch since yesterday?"
- "Which of my monitors cannot read their page, and why?"

It gets five more tools: to list monitors, read what changed, write a monitor, have one checked or paused, and delete one. Your client may ask you before each that changes something.

- **Where messages go is yours to say.** The server holds the address under a name, such as `WEBB_NOTIFY_TEAM`, and the assistant sees and uses only that name ([destinations](design/notifications.md#destinations)).
- A server that wants a token gets it from `WEBB_TOKEN` in the environment of `webb mcp`. A file has a place for it, `"env": {"WEBB_TOKEN": "…"}`.
- A login does not belong in a conversation, so the assistant cannot use one. Write a monitor of a page behind a login, or one with headers, with [`webb monitor`](../README.md#watch-pages) and a [session](design/sessions.md). The assistant can then read what it found.

## Your own machine and network

Through an assistant, webb reads the public internet only. A page can hold text that tries to lead an assistant astray, and one led to ask for your router or your intranet gets a refusal.

To let it read a page you are working on, or a wiki at home, name the host. In Claude Code, for the current project:

```bash
claude mcp add webb -- webb mcp --allow-host localhost
```

In a file it is `"args": ["mcp", "--allow-host", "localhost"]`. `--allow-host` can be repeated, and `--allow-private` allows every private network and your machine.

For an assistant, webb is logged in nowhere. What a page tells your assistant to do is still for the assistant to refuse and for you to watch: [what webb does about it, and what it cannot do](design/mcp.md#what-a-page-may-do-to-an-assistant).

## When something is wrong

- **The assistant does not show webb's tools.** Run `webb mcp` in a terminal. It should print one line and wait; Ctrl-C ends it. If it does, the path in the configuration is the likely reason.
- **Every page is refused as `address_not_allowed`.** A VPN client on your machine gives names made-up addresses, so webb cannot tell a public one from your own machine. [What to do](install.md#behind-a-tunnel).
- **Pages built by scripts come out empty.** webb found no browser. Install Chrome or Chromium, or name one with `--browser-path`.
- **The tools for monitors are missing.** `webb mcp` was started without `--server` and without `WEBB_SERVER`.
- **An answer is cut or given as a file.** Your client allows less than webb sends in one answer, which is up to 30,000 bytes. Its documentation says how to allow more.
