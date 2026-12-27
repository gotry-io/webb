# webb in an AI assistant

With webb as a tool, an assistant reads pages itself: whole, with what scripts add, and with a clear answer when a page could not be read. webb speaks the [Model Context Protocol](https://modelcontextprotocol.io), which most assistants know. There are two ways to it, with the same tools:

- **[Started by the assistant's program](#add-it)** on your machine. It needs no account and no server.
- **[By the address of your server](#by-the-address-of-a-server),** for assistants that start no programs: those in a browser, on a phone, in a container or on another machine.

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

## By the address of a server

Your [server](../README.md#run-a-server) answers assistants at `/mcp`:

```bash
webb serve
```

is reached at `http://127.0.0.1:9322/mcp`. For an assistant's program on the same machine that is all. From anywhere else the server needs a token, which each of these sends with its requests ([a server for others](../README.md#run-a-server)), and over the internet an `https` address, from a proxy before it that speaks HTTPS.

**Claude Code** ([documentation](https://code.claude.com/docs/en/mcp))

```bash
claude mcp add --scope user --transport http webb http://127.0.0.1:9322/mcp
```

and for a server with a token, with `--header "Authorization: Bearer $WEBB_TOKEN"` after it. Claude Code keeps the token in its configuration. An `.mcp.json` can say `${WEBB_TOKEN}` instead, and take it from the environment.

**Codex** ([documentation](https://learn.chatgpt.com/docs/extend/mcp)) takes the token from the variable that is named:

```bash
codex mcp add webb --url https://webb.example.com/mcp --bearer-token-env-var WEBB_TOKEN
```

**Gemini CLI** ([documentation](https://geminicli.com/docs/tools/mcp-server/))

```bash
gemini mcp add --scope user --transport http --header "Authorization: Bearer $WEBB_TOKEN" webb https://webb.example.com/mcp
```

**Others:**

| Assistant | Where | What to give |
|---|---|---|
| [Claude](https://claude.com/docs/connectors/custom/add-unlisted) on the web, on the desktop and on phones | Customize > Connectors > Add custom connector | The address. As the way to sign in "API key", sent as `Authorization: Bearer`, and the token as the key |
| [Cursor](https://cursor.com/docs/mcp) (Grok Build) | `~/.cursor/mcp.json` | Under `mcpServers`: `"webb": {"url": "https://webb.example.com/mcp", "headers": {"Authorization": "Bearer ${env:WEBB_TOKEN}"}}` |
| [VS Code](https://code.visualstudio.com/docs/agents/reference/mcp-configuration) with Copilot | `.vscode/mcp.json` | Under `servers`: `"webb": {"type": "http", "url": "https://webb.example.com/mcp", "headers": {"Authorization": "Bearer ${input:webb}"}}`, and under `inputs`: `{"id": "webb", "type": "promptString", "description": "webb's token", "password": true}` |
| [Open WebUI](https://docs.openwebui.com/features/tools/mcp/) | Settings > Integrations, as an administrator | A connection of the type MCP with the address, "Bearer" and the token |
| [LibreChat](https://www.librechat.ai/docs/configuration/librechat_yaml/object_structure/mcp_servers) | `librechat.yaml` | Under `mcpServers`: `webb: {type: streamable-http, url: "https://webb.example.com/mcp", headers: {Authorization: "Bearer ${WEBB_TOKEN}"}}`. A private address has to stand in `mcpSettings.allowedAddresses` too |
| [n8n](https://docs.n8n.io/integrations/builtin/cluster-nodes/sub-nodes/n8n-nodes-langchain.toolmcp) | The node MCP Client Tool | The address, "HTTP Streamable", and the token as Bearer authentication |

- **Claude on the web, on the desktop and on phones** asks from Anthropic's servers, so yours has to be reached from the internet, by `https` at port 443. For a webb on your machine alone, Claude Desktop starts `webb mcp`, [as above](#add-it).
- **A program in a container** reaches a server on its host at `host.docker.internal`. To webb that is another machine: it needs a token, and on Linux also `--listen` with an address the container reaches, such as `0.0.0.0:9322`.
- **ChatGPT on the web and on phones does not work with a token.** It takes a server that logs people in with OAuth, or one that asks for nothing, and webb is neither to the internet ([why](design/mcp.md#who-may-ask)). OpenAI's [tunnel](https://developers.openai.com/api/docs/guides/secure-mcp-tunnels) leads it to a server without a token on your own machine; it needs an API key of OpenAI's. ChatGPT's desktop app shares the configuration of Codex.
- **A client that takes only a command** gets webb by `webb mcp`, and your server's monitors [with `--server`](#let-it-watch-pages).

An assistant that has your server's token can do what the server does: read any page the server may read, and write and delete monitors. When its options include `--allow-private` or `--allow-host`, [that holds for assistants too](#your-own-machine-and-network).

## Use it

Ask as you would anyway:

- "Read https://example.com/pricing and compare the plans."
- "Find what the documentation at docs.example.com says about backups."
- "Go through the guide at docs.example.com/guide and list what changed for version 3."

The assistant has three tools for this: `scrape` reads a page or a document, `map` finds pages on a site, and `crawl` reads many pages. Their options are those of the [command line and the API](design/api.md). Long pages and books reach the assistant in parts, and the first says which headings are in each, so it takes no more than it needs.

## Let it watch pages

A monitor goes on when the conversation has ended, so it lives on a [server](../README.md#run-a-server). An assistant that knows yours by its address can write and read its [monitors](design/monitoring.md). To one that starts `webb mcp`, name the server:

```bash
claude mcp add --scope user webb -- webb mcp --server http://127.0.0.1:9322
```

- "Watch the price on https://example.com/laptop and tell the team when it falls below 1,000."
- "What has changed on the pages I watch since yesterday?"
- "Which of my monitors cannot read their page, and why?"

It gets five more tools: to list monitors, read what changed, write a monitor, have one checked or paused, and delete one. Your client may ask you before each that changes something.

- **Where messages go is yours to say.** The server holds the address under a name, such as `WEBB_NOTIFY_TEAM`, and the assistant sees and uses only that name ([destinations](design/notifications.md#destinations)).
- `webb mcp` takes the token for the server from `WEBB_TOKEN` in its environment. A file has a place for it, `"env": {"WEBB_TOKEN": "…"}`.
- A login does not belong in a conversation, so the assistant cannot use one. Write a monitor of a page behind a login, or one with headers, with [`webb monitor`](../README.md#watch-pages) and a [session](design/sessions.md). The assistant can then read what it found.

## Your own machine and network

Through an assistant, webb reads the public internet only. A page can hold text that tries to lead an assistant astray, and one led to ask for your router or your intranet gets a refusal.

To let it read a page you are working on, or a wiki at home, name the host. In Claude Code, for the current project:

```bash
claude mcp add webb -- webb mcp --allow-host localhost
```

In a file it is `"args": ["mcp", "--allow-host", "localhost"]`. `--allow-host` can be repeated, and `--allow-private` allows every private network and your machine. For assistants that ask a server, `webb serve` takes both.

For an assistant, webb is logged in nowhere. What a page tells your assistant to do is still for the assistant to refuse and for you to watch: [what webb does about it, and what it cannot do](design/mcp.md#what-a-page-may-do-to-an-assistant).

## When something is wrong

- **The assistant does not show webb's tools.** Run `webb mcp` in a terminal. It should print one line and wait; Ctrl-C ends it. If it does, the path in the configuration is the likely reason.
- **Every page is refused as `address_not_allowed`.** A VPN client on your machine gives names made-up addresses, so webb cannot tell a public one from your own machine. [What to do](install.md#behind-a-tunnel).
- **Pages built by scripts come out empty.** webb found no browser. Install Chrome or Chromium, or name one with `--browser-path`.
- **The tools for monitors are missing.** `webb mcp` was started without `--server` and without `WEBB_SERVER`.
- **The client wants to log in, or speaks of OAuth or "Dynamic Client Registration".** The server did not get its token: webb has no other login. Give it as a header, `Authorization: Bearer` and the token.
- **"without a token, the server answers to localhost only"** says a server that was asked by another name, such as `host.docker.internal`. Start it with a token of at least 16 characters in `WEBB_TOKEN`, and give it to the assistant.
- **A later part of an answer is gone.** The server was started again, or nobody asked for the part within an hour. The assistant calls once more without `part`.
- **An answer is cut or given as a file.** Your client allows less than webb sends in one answer, which is up to 30,000 bytes. Its documentation says how to allow more.
