# Installing and running webb

There is no release yet: until then, only [from source](#from-source) works. The files that are downloaded below, `compose.yaml`, `seccomp.json` and `webb.service`, are in the repository's folder `packaging`.

| Way | For |
|---|---|
| [Install script](#install-script) | The command, or a server on your own machine |
| [Container](#container) | A server; Chromium and fonts are in it |
| [Archive](#archive) | Doing it by hand |
| [From source](#from-source) | Changing webb, or trying what is not released |

Outside the container, webb uses the Chrome or Chromium it finds for pages with scripts. On Debian that is `apt install chromium`. Ubuntu's Chromium is a snap, which keeps other programs out; take [Google Chrome](https://www.google.com/chrome/) there.

## Install script

```bash
curl -fsSL https://github.com/gotry-io/webb/releases/latest/download/install.sh | sh
```

downloads the archive for your machine, compares its checksum and puts `webb` in `~/.local/bin`. It needs no root and changes nothing else. `WEBB_INSTALL_DIR` names another directory and `WEBB_VERSION` another version:

```bash
curl -fsSL https://github.com/gotry-io/webb/releases/latest/download/install.sh | sudo WEBB_INSTALL_DIR=/usr/local/bin sh
```

To remove webb, delete that file, its [data](#backing-up), and `~/.cache/webb`, on macOS `~/Library/Caches/webb`.

## Container

Take the two files, make a token, start:

```bash
curl -fsSLO https://github.com/gotry-io/webb/releases/latest/download/compose.yaml
curl -fsSLO https://github.com/gotry-io/webb/releases/latest/download/seccomp.json
(umask 077 && echo "WEBB_TOKEN=$(openssl rand -hex 32)" > .env)
docker compose up --detach --wait
```

If it does not start, `docker compose logs webb` says why. webb now answers on `http://127.0.0.1:9322`, to whoever shows the token:

```bash
. ./.env
curl http://127.0.0.1:9322/v1/scrape -H "Authorization: Bearer $WEBB_TOKEN" -d '{"url": "https://example.com"}'
```

| In `compose.yaml` | Meaning |
|---|---|
| `WEBB_TOKEN` | Needed: inside a container webb listens to all of its network, and does not start without a token |
| `ports` | This machine only. For others, put [a proxy that speaks HTTPS](#behind-a-proxy) before it: the token is sent with each request |
| `data` | The volume that holds everything webb keeps. A directory in its place must belong to user 10001 |
| `seccomp.json` | Lets Chromium set up [its sandbox](#the-sandbox) |
| `mem_limit` | 2 GB are plenty for the two pages webb shows at a time, and the two PDFs it reads. Heavy pages, or more of them (`--browser-pages`), need more |
| `tmpfs`, `read_only`, `cap_drop` | Chromium's working files are kept in memory, and the container can change nothing but its data |

The commands are in the image as well, and find the token there:

```bash
docker compose exec webb webb monitor list
```

[Options of the server](design/cli.md#the-server) go into `command`, after those the image has itself, and what the server reads from its environment [into `.env`](#what-the-server-reads-from-its-environment):

```yaml
    command: [serve, --listen, 0.0.0.0:9322, --data, /data, --allow-host, wiki.example.com]
```

One command, without a server, beside `seccomp.json`:

```bash
docker run --rm --security-opt seccomp=seccomp.json ghcr.io/gotry-io/webb scrape https://example.com
```

The image is there for amd64 and arm64. `latest` and `0.1` are built again each week with the current Chromium; `0.1.0` stays as it was published ([names](design/release.md#versions-and-names)).

## Archive

From the [releases](https://github.com/gotry-io/webb/releases), take the one for your system, and put the `webb` in it where your `PATH` leads:

```bash
curl -fsSLO https://github.com/gotry-io/webb/releases/latest/download/webb-linux-amd64.tar.gz
tar -xzf webb-linux-amd64.tar.gz webb
sudo install webb /usr/local/bin/
```

If you downloaded it with a web browser on macOS, allow it with `xattr -d com.apple.quarantine webb`.

### Checking a download

A checksum shows that a file arrived whole:

```bash
curl -fsSLO https://github.com/gotry-io/webb/releases/latest/download/SHA256SUMS
sha256sum --check --ignore-missing SHA256SUMS   # on macOS: shasum -a 256
```

An attestation shows that this repository's workflow made it. The [GitHub CLI](https://cli.github.com) checks it, for a file and for the image:

```bash
gh attestation verify webb-linux-amd64.tar.gz --repo gotry-io/webb
gh attestation verify oci://ghcr.io/gotry-io/webb:latest --repo gotry-io/webb
```

## From source

With [Go](https://go.dev/dl/):

```bash
go install github.com/gotry-io/webb/cmd/webb@latest
```

With Docker, the image, and the server as [above](#container) with `image: webb` in `packaging/compose.yaml`:

```bash
git clone https://github.com/gotry-io/webb
cd webb
docker build --tag webb .
```

## Running as a service

### systemd

With `webb` in `/usr/local/bin`:

```bash
sudo curl -fsSL -o /etc/systemd/system/webb.service https://github.com/gotry-io/webb/releases/latest/download/webb.service
sudo systemctl enable --now webb
```

It runs as a user of its own, keeps its data in `/var/lib/webb`, and answers this machine only. For others, add `--listen` with `sudo systemctl edit webb` and set a token:

```ini
[Service]
ExecStart=
ExecStart=/usr/local/bin/webb serve --data ${STATE_DIRECTORY} --listen 0.0.0.0:9322
```

```bash
sudo install -m 600 /dev/null /etc/webb.env
echo "WEBB_TOKEN=$(openssl rand -hex 32)" | sudo tee /etc/webb.env > /dev/null
sudo systemctl restart webb
```

`journalctl -u webb` shows what it says.

### launchd

On macOS, for the user who is logged in, with `webb` in `~/.local/bin`; `go install` puts it into `~/go/bin`. Save as `~/Library/LaunchAgents/io.gotry.webb.plist`:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>io.gotry.webb</string>
	<key>ProgramArguments</key>
	<array>
		<string>/bin/sh</string>
		<string>-c</string>
		<string>exec "$HOME/.local/bin/webb" serve 2>> "$HOME/Library/Logs/webb.log"</string>
	</array>
	<key>EnvironmentVariables</key>
	<dict>
		<key>WEBB_NOTIFY_PHONE</key>
		<string>ntfy://ntfy.sh/my-topic</string>
	</dict>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ExitTimeOut</key>
	<integer>15</integer>
</dict>
</plist>
```

```bash
launchctl bootstrap gui/$(id -u) ~/Library/LaunchAgents/io.gotry.webb.plist
```

`launchctl bootout gui/$(id -u)/io.gotry.webb` stops it, as is needed for a change of this file to count.

### Behind a proxy

To reach the server from other machines, let it have a token, listen on `127.0.0.1` as before, and stand behind a proxy with a certificate. This is all [Caddy](https://caddyserver.com) needs, which gets the certificate itself:

```text
webb.example.com {
	reverse_proxy 127.0.0.1:9322
}
```

nginx needs a certificate from elsewhere, such as from `certbot`, and two limits of its own raised: it takes no request over 1 MB, where a crawl of many addresses or a file of many monitors is [up to 4 MB](design/api.md#conventions), and gives up on an answer after a minute, which a slow page may take longer than:

```nginx
server {
	listen 443 ssl;
	server_name webb.example.com;
	ssl_certificate /etc/letsencrypt/live/webb.example.com/fullchain.pem;
	ssl_certificate_key /etc/letsencrypt/live/webb.example.com/privkey.pem;
	client_max_body_size 4m;
	location / {
		proxy_pass http://127.0.0.1:9322;
		proxy_read_timeout 180s;
	}
}
```

Other machines then name the server with `WEBB_URL=https://webb.example.com`, and give its token in `WEBB_TOKEN`.

### What the server reads from its environment

Its token, that of its [feed](recipes/watching.md#in-a-feed-reader), the [places changes are sent to](design/notifications.md#destinations), such as `WEBB_NOTIFY_PHONE`, the [proxies](recipes/reading.md#a-page-as-another-country-sees-it), such as `WEBB_PROXY_BERLIN`, and the [language model](design/language-models.md#naming-a-model) are variables. A service does not see those of your terminal:

| Service | Where they go | To have a change count |
|---|---|---|
| Docker Compose | `.env` beside `compose.yaml`, a `NAME=value` a line, with `'…'` around a value that has a `$` | `docker compose up --detach --wait` |
| systemd | `/etc/webb.env`, a `NAME=value` a line; make it as [above](#systemd), so that only root reads it | `sudo systemctl restart webb` |
| launchd | `EnvironmentVariables` in the file above | `launchctl bootout …`, and `bootstrap` again |

`webb destination list` then names the places, and `webb destination test phone` sends a message to one.

### Taking monitors along

A service has [data of its own](#backing-up), and begins without the monitors of a server that you ran in a terminal. While that one still runs, write them into a file:

```bash
webb monitor show $(webb monitor list | awk 'NR > 1 {print $1}') > monitors.yaml
```

Then stop it, start the service and hand them over:

```bash
webb monitor apply monitors.yaml
```

## Updating

| Installed with | Update |
|---|---|
| the script | run it again, and restart the service |
| Docker Compose | `docker compose pull && docker compose up --detach --wait` |
| `go install` | run it again |

A crawl goes on where it stopped. A new version brings the data to its own form when it starts, and an older one does not open it afterwards: [back up](#backing-up) before an update you may want to undo. What changed is in the [changelog](../CHANGELOG.md).

## Backing up

Everything a server keeps is in one directory:

| | |
|---|---|
| Container | the volume `data`, at `/data` |
| systemd | `/var/lib/webb` |
| `webb serve` | `~/.local/share/webb`, on macOS `~/Library/Application Support/webb` |

This copies it into one file, also while the server runs:

```bash
webb backup webb-backup.db
```

The service of systemd keeps its data as a user of its own: `sudo webb backup --data /var/lib/webb webb-backup.db`. With Compose:

```bash
docker compose exec --no-TTY webb webb backup --data /data - > webb-backup.db
```

Keep the file as you would a password. It holds the logins of your [sessions](design/sessions.md).

To go back to it, stop the server, and put the file as `webb.db` into its directory in place of all that is there. With Compose:

```bash
docker compose stop
docker compose run --rm --no-TTY --entrypoint sh webb -c 'umask 077 && rm -rf /data/* && cat > /data/webb.db' < webb-backup.db
docker compose start
```

## The sandbox

Pages with scripts run in Chromium, and Chromium keeps each of them in a sandbox. When it cannot set one up, webb does not go on without: pages are read plainly, with a warning, and those that are empty without their scripts fail with `browser`.

- **In a container** Docker refuses the calls the sandbox is made with. `seccomp.json` is Docker's own list of rules with those three allowed. Where you cannot name a file, as in some web interfaces, the capability `SYS_ADMIN` together with `no-new-privileges` works too, at the price of [more allowed calls](design/release.md#the-sandbox).
- **On a Linux host** it works as installed on most systems. Ubuntu allows it only to programs it knows, which Google Chrome's package is and a Chromium you downloaded is not.
- **`--browser never`** reads a page without Chromium, as the server sends it.
- **`--no-sandbox`** starts Chromium without it. A page that breaks out of Chromium then has what webb has: the token, the data and the network. Use it for pages you trust.

## A browser elsewhere

`--browser-url` names the DevTools address of a Chrome or Chromium that runs elsewhere, such as in a container of its own. webb opens its pages there, each in a context of its own whose way out is webb's. When it connects, webb has the browser ask for an address on the browser's own machine, which leads nowhere, and sees whether the question comes to webb. A browser that asks past webb is given no page, and neither is one that cannot reach the machine webb runs on, at the address from which webb connects to it. The failure is `browser` and says which of the two it is. Other engines that speak the DevTools protocol may not know of a proxy for each page.

How the browser itself behaves is settled when it is started. webb starts its own with these options, and cannot check them in another one:

```bash
chromium --headless --remote-debugging-port=9222 --user-data-dir=/tmp/browser \
	--proxy-server=http://127.0.0.1:1 \
	--host-resolver-rules="MAP * ~NOTFOUND , EXCLUDE 127.0.0.1" \
	--disable-component-update \
	--webrtc-ip-handling-policy=disable_non_proxied_udp \
	--force-webrtc-ip-handling-policy=disable_non_proxied_udp \
	--disable-checker-imaging --disable-gpu-rasterization \
	--disable-features=Translate,PreconnectToSearch,AimEnabled,AutofillServerCommunication,OptimizationHints,WebRtcHideLocalIpsWithMdns,HttpsUpgrades,HttpsFirstBalancedModeAutoEnable,BackgroundResourceFetch
```

| Without | |
|---|---|
| `proxy-server`, which leads nowhere, and `disable-component-update` | Chrome asks Google for updates, models and who is signed in, past webb and its `--proxy` |
| `PreconnectToSearch`, `AimEnabled`, `AutofillServerCommunication` | With each page it also connects to its search engine, and tells Google what fields the page's forms have |
| `host-resolver-rules` | A page can have it look up a name that webb never sees. The address to leave out is webb's own, as the browser reaches it |
| the two for WebRTC, one for Chrome and one for a headless shell, and `WebRtcHideLocalIpsWithMdns` | A page can send UDP to any address the browser can reach, a private one among them, and ask the local network for a name |
| `HttpsUpgrades`, `HttpsFirstBalancedModeAutoEnable` | Chrome asks for `https` in place of `http`, and a public site that does not speak it fails with `network` and `ERR_BLOCKED_BY_CLIENT` |
| `BackgroundResourceFetch` | Chrome tells of a script only once all of it has come. One that takes over 4 seconds is then taken for one that brings nothing, and the page [for ready](design/reading.md#when-a-page-is-ready) without what the script builds |
| `disable-checker-imaging` and `disable-gpu-rasterization` | A large image may be missing in a [screenshot](design/screenshots.md#a-picture-that-holds-still), and looks a little different in each, which a monitor of screenshots may take for a change |

Google's `chrome-headless-shell` and Debian's `chromium-headless-shell`, which is in the image, ask nothing of Google and leave `http` as it is. They need `host-resolver-rules`, `BackgroundResourceFetch` in `disable-features`, the option for WebRTC and those for images.

Chrome on a machine with a mail program opens a letter there for any page that leads to a `mailto:` address, without asking. No option keeps it from that. webb starts its own Chrome with a profile that does: `{"policy": {"url_blocklist": ["mailto:*"]}}` in the file `Default/Preferences` of the `user-data-dir`, written before the first start. In a container there is no such program.

Every page webb opens there names webb. For the windows a page opens itself, its service workers and its shared workers to do so too, start the browser with `--user-agent` as well: its own, which `navigator.userAgent` tells, and `webb/` with the version behind it.

## Behind a tunnel

VPN clients such as Surge and Clash can give every name an address they made up, from 198.18.0.0/15, and look the name up themselves once something connects to it (`fake-ip`, enhanced mode). webb cannot tell there whether a name is public or leads to your own machine, so `webb serve` and `webb mcp` refuse it as `address_not_allowed` ([why](adr/0006-addresses-it-may-reach.md)). Two ways lead on:

- **`--allow-private`** reads every name. webb may then also reach this machine and your network, for whoever may ask it: any program on the machine when there is no token, and an assistant that a page led astray.
- **Real addresses.** Have the tunnel give them, for all names or for those webb is to read, such as with `fake-ip-filter` in Clash and `always-real-ip` in Surge.

`--allow-host example.com` allows a single host. The commands `scrape`, `crawl` and `map` read every name anyway.
