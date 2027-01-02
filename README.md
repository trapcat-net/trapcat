<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/trapcat-wordmark-dark.svg">
    <img src="assets/trapcat-wordmark-light.svg" alt="Trapcat" height="90">
  </picture>
</p>

<p align="center">
  <b>Stops banned users from coming back, even with a new IP or VPN.</b><br>
  Self-hosted ban-evasion protection for servers, communities, websites, cloud services and games.
</p>

<p align="center">
  <img alt="status" src="https://img.shields.io/badge/status-early%20development-orange">
  <img alt="latest build" src="https://img.shields.io/github/v/release/trapcat-net/trapcat?display_name=release&label=latest&color=2f6b45">
  <img alt="license" src="https://img.shields.io/badge/license-AGPL--3.0-blue">
</p>

> 🚧 **Work in progress.** Risk scoring, bans by IP, name and client ID, VPN / datacenter / Tor detection and a local API for your service work today. Ready-made files connect websites in PHP, Node.js and Python, sites behind nginx, and game servers scripted in Pawn or Lua, or with plugins in Java, and Trapcat also reads the bans you make there.

## Why Trapcat?

Most tools block an **IP address**. A banned user changes IP, turns on a VPN, and is back in a minute.

**Other tools block IPs. Trapcat recognizes the person behind them.** It combines network signals (IP, internet provider, VPN, datacenter and Tor ranges) with service signals (names, client IDs, who is new) into one risk score, then flags or blocks.

- **Self-hosted:** one Go binary on your own server. No account, no cloud, player data stays with you.
- **Any service:** multiplayer game platforms and clients, websites, APIs, cloud services, SSH.
- **Explains itself:** every flag and block comes with its score and reasons.

## Install on Windows

Download `trapcat-setup_build-N_windows.exe` from the [latest release](https://github.com/trapcat-net/trapcat/releases/latest) and choose what you protect. It sets up everything, and Trapcat then runs in the background.

<p align="center"><img src="assets/setup.png" alt="The Trapcat setup asks what you protect: game server, website or app, cloud server, or custom" width="503"></p>

On a cloud server, a ban blocks the IP on the [whole server](#blocking-on-the-firewall). See [docs/windows.md](docs/windows.md).

## Install on Linux

Unpack the archive from the [latest release](https://github.com/trapcat-net/trapcat/releases/latest), then as root:

```bash
install trapcat /usr/local/bin/
trapcat setup --use game        # or app, or server
trapcat lists update
cp deploy/systemd/trapcat.service deploy/systemd/trapcat-lists.* /etc/systemd/system/
systemctl enable --now trapcat trapcat-lists.timer
```

For `--use server`, also let bans [block on the firewall](#blocking-on-the-firewall):

```bash
cp deploy/systemd/trapcat-firewall.service /etc/systemd/system/
systemctl enable --now trapcat-firewall
```

## In a container

For apps in Docker: copy one service into your compose file. See [docs/docker.md](docs/docker.md).

## Quick start (development)

```bash
git clone git@github.com:trapcat-net/trapcat.git
cd trapcat
go mod tidy          # first time only: downloads dependencies, writes go.sum
make test
make build
./bin/trapcat check-config --config configs/trapcat.example.yaml
./bin/trapcat run --config configs/trapcat.example.yaml
```

The example config stores its data in `/var/lib/trapcat/`. For local testing, point `storage.path` and `detection.lists_dir` at a folder you can write to.

## Commands

| Command | What it does |
|---|---|
| `trapcat setup --use game` | Write a first config for a `game`, `app` or `server`, or change what an existing one is used for |
| `trapcat run` | Start the agent |
| `trapcat service install` | On Windows: run the agent in the background |
| `trapcat check-config` | Validate a config file |
| `trapcat ban IP [--name NAME] [--client-id ID] [--reason TEXT] [--for 7d]` | Ban a user, forever or for a while |
| `trapcat unban IP` | Lift a ban |
| `trapcat bans` | List active bans |
| `trapcat backup FILE` | Copy the bans and all other data to a new file, also [to move to another server](docs/backup.md) |
| `trapcat appeal CODE` | Show why the user with this appeal code was blocked |
| `trapcat trust CODE [--note TEXT]` | Let this user in from now on |
| `trapcat trust --client-id ID [--name NAME] [--note TEXT]` | The same for a user who was not blocked |
| `trapcat trusted` | List trusted users |
| `trapcat untrust ID` | Stop trusting a user |
| `trapcat explain IP [--service NAME] [--name NAME] [--client-id ID]` | Show the risk score and the reason behind it, without blocking |
| `trapcat back` | List banned players who came back |
| `trapcat tckick Tom spam` | Kick a player who is on the server; `trapcat tchelp` lists [all of these commands](#commands-in-the-game) |
| `trapcat server-bans` | Test reading the bans that your game server makes |
| `trapcat install-script DIR` | Put the ready-made script into a game server's folder |
| `trapcat lists` | Show the VPN, datacenter and Tor lists and when they were updated |
| `trapcat lists update` | Download the latest lists |
| `trapcat watch` | Alert on Discord when the agent stops answering |
| `trapcat version` | Print the version and build |

Every command takes `--config FILE` (default `/etc/trapcat/config.yaml`, on Windows `C:\ProgramData\Trapcat\config.yaml`). Bans are stored in a local SQLite database at `storage.path`, so they survive restarts, and the running agent sees new bans immediately.

```console
$ trapcat ban 203.0.113.7 --reason "ban evasion"
banned 203.0.113.7, expires: never

$ trapcat explain 203.0.113.7
IP:        203.0.113.7
Service:   game-server (udp/40000)
Score:     60 / 100
Decision:  FLAG  (flag above 50, block above 80)

Signals:
  +60  banned_ip  IP 203.0.113.7 is on the ban list (ban evasion)
```

[COMMANDS.txt](COMMANDS.txt) lists all of them on one page.

By default a ban-list match alone flags but does not block: IPs are shared, so blocking needs more than one signal. If you would rather block, set `detection.banned_ip_blocks: true`.

Banning an IP again never shortens the ban. To shorten one, `trapcat unban` it first.

A ban on an IPv6 address covers its whole `/64` network. One home connection gets all of those addresses, so switching to another one does not help. Addresses right next to that network are a small hint too: they count only together with other evidence, such as a similar name.

## Banned player is back

Keep banning with your game server's own command. Trapcat [reads those bans](docs/server-bans.md) from the server's database or ban file, and tells you when the same person is back with a new name or IP:

```
BANNED PLAYER IS BACK: Tom_2 is Tom
Old IP: 203.0.113.7  Home Net, Germany
New IP: 198.51.100.20  VPN Company, Netherlands (VPN)
Banned: yesterday by Admin1, reason: cheating
Evidence: same account, uses a VPN
```

You see it in the admin window, on Discord, with `trapcat back` and in the log. It only appears when the evidence is strong; weaker suspicions stay in the normal list.

**Not sure yet?** Start with `actions.trial: true`. Trapcat then only reports whom it would block, and lets everybody in.

## Commands in the game

With the script for game servers in [Pawn](plugins/pawn/) or [Lua](plugins/lua/), or the plugin for [Java](plugins/java/) servers, admins can act without leaving the game. The same commands work without the slash in the **Terminal** tab of the admin window, and on the server as `trapcat tcban ...`.

**`/tc` opens a panel**, as a window on servers in Pawn and in the chat elsewhere: who is online, who came back, and all bans. Pick a player to kick or ban them with a few clicks or numbers. Or type a command:

| Command | What it does |
|---|---|
| `/tcban Tom cheating` | Ban forever, by account, name and IP |
| `/tctban Tom 7d spam` | Ban for some time |
| `/tckick Tom spam` | Kick |
| `/tccd Tom 10 calm down` | Cooldown: kick, and keep out for 10 minutes |
| `/tcunban Tom` | Lift a ban or a cooldown |
| `/tcinfo Tom` | IP, internet provider, country and VPN, shown only to you |

Server (RCON) admins can use them right away. Let others use them by their account:

```yaml
commands:
  admins: [1, 77]   # account IDs, never names: anybody can take the name of an admin
```

## Same person, new IP

Ban a user with their name and client ID, and Trapcat recognizes them when they come back from somewhere else:

```console
$ trapcat ban 203.0.113.7 --name Tom --client-id a1b2c3 --reason cheating
banned 203.0.113.7, expires: never

$ trapcat explain 198.51.100.1 --name T0m_99 --client-id a1b2c3
Score:     100 / 100
Decision:  BLOCK  (flag above 50, block above 80)

Signals:
  +90  banned_client_id  client ID belongs to a banned user, ban on 203.0.113.7 (cheating)
  +25  similar_name      name "T0m_99" is similar to banned user "Tom", ban on 203.0.113.7 (cheating)
```

A client ID blocks on its own. A name alone never does, because honest people share names. Client IDs are stored only as hashes.

## Brand-new user, right after a ban

Somebody who changes IP, name and client ID at once matches no ban. Trapcat still notices when a brand-new user shows up right after one, on the same internet provider:

```console
$ trapcat explain 198.51.100.77 --name Somebody --client-id d4e5f6
Score:     55 / 100
Decision:  FLAG  (flag above 50, block above 80)

Signals:
  +5   new_user          client ID was never seen before today
  +25  joined_after_ban  first seen 4 min after the ban on 198.51.100.1 (cheating)
  +25  same_provider     new user on the same internet provider (Home Net, AS64500) as a recent ban on 198.51.100.1 (cheating)
```

This only flags, because honest people can be new too. It needs client IDs from your service and starts after a week of learning who your regulars are. For that, Trapcat keeps a hash of each client ID and the dates of the first and last visit, and no IP or name; `storage.keep_seen_days: 0` turns it off. See [docs/architecture.md](docs/architecture.md#new-users).

## Wrongly blocked? Appeal codes and trusted users

Brothers share an IP, and honest people use VPNs. When Trapcat blocks somebody, it gives them a short code to show an admin. It is random and does not tell them why they were blocked.

```console
$ trapcat appeal K7M-4QX
Name:      Brother
IP:        203.0.113.7
Service:   game-server
Decision:  BLOCK, 85 / 100
Tries:     2, last on 2026-12-27 14:24 UTC

Reasons:
  IP 203.0.113.7 is on the ban list (cheating)
  IP 203.0.113.7 is on the vpn list

To let them in from now on: trapcat trust K7M-4QX
```

- **Trust belongs to an account**, never to an IP alone. Until Trapcat has seen the user's client ID, it recognizes them by their exact name on the same IP.
- **A ban on the user's own client ID is stronger than trust**, so a mistake does not let a banned account in.

## Admin window

`trapcat-gui` shows admins who tried to get in and why, and who is online, and can ban, kick, trust users and look up appeal codes. Its terminal takes the [same commands as the game](#commands-in-the-game). It is a separate, small program for Windows, Linux and macOS.

<p align="center"><img src="assets/gui.png" alt="The Trapcat admin window with a banned player who came back" width="720"></p>

Download it from the [latest release](https://github.com/trapcat-net/trapcat/releases/latest) and see [docs/gui.md](docs/gui.md) for how to connect.

## Discord notifications

Get a message in a Discord channel whenever Trapcat flags or blocks someone. Create a webhook in the channel (**Channel settings → Integrations → Webhooks**) and paste its URL:

```yaml
actions:
  notify:
    discord_webhook: "https://discord.com/api/webhooks/..."
```

Each message shows the name, IP, score, every reason and, for a block, the appeal code. Trapcat sends at most one message per user every 10 minutes, plus one if a flagged user is then blocked, never pings anyone (a user called `@everyone` stays harmless), and never sends client IDs. Keep the webhook URL secret: anyone who has it can post to your channel.

`trapcat watch` uses the same webhook to tell you when Trapcat itself stops answering, because your services may let everyone in while it is down. Run it next to the agent with the included `trapcat-watch.service`.

## Honeypot (decoy port)

Open a fake port that none of your real services use. Whoever connects is most likely scanning your server, so Trapcat remembers the address, lists it for admins, and holds the connection open to waste the scanner's time.

```yaml
honeypot:
  listen: "0.0.0.0:2222"   # a port nothing real uses
```

A hit adds +20 on your real services for 7 days. It never keeps anyone out on its own, because honest people can be tricked into connecting. Trapcat never sends anything to the attacker or runs code on their machine. See [docs/honeypot.md](docs/honeypot.md).

## Blocking on the firewall

For a cloud server, where no program asks Trapcat who may get in: a ban blocks the IP on the whole computer, and an unban opens it again. It uses nftables on Linux and the Windows firewall on Windows.

```yaml
actions:
  firewall: nftables          # on Windows: windows
  never_block: [203.0.113.5]  # your own IP, so that you never lock yourself out
honeypot:
  block_hours: 24             # optional: also block whoever touches the decoy port, for a day
```

A small program of its own does this, so the part that talks to the network never gets the right to change your firewall. When it stops, everything is open again. For a game server or an app you do not need it: there Trapcat keeps out the person, not only the IP. See [docs/firewall.md](docs/firewall.md).

## VPN, datacenter and Tor detection

Trapcat downloads public lists of VPN, datacenter and Tor exit ranges and checks every connection against them. Run `trapcat lists update` once after installing; the included systemd timer (`trapcat-lists.timer`) then refreshes them daily, and a running agent picks up new lists within a minute.

| List | Default weight | Source |
|---|---|---|
| `vpn` | +25 | [X4BNet/lists_vpn](https://github.com/X4BNet/lists_vpn) |
| `datacenter` | +20 | [X4BNet/lists_vpn](https://github.com/X4BNet/lists_vpn) |
| `tor` | +30 | [Tor Project exit list](https://check.torproject.org/torbulkexitlist) |

**No list blocks on its own.** Many honest users have a VPN, so a list match only adds to the score. Together with another signal, it tips the decision:

```console
$ trapcat explain 2.26.8.1
Score:     100 / 100
Decision:  BLOCK  (flag above 50, block above 80)

Signals:
  +60  banned_ip   IP 2.26.8.1 is on the ban list (ban evasion)
  +25  vpn         IP 2.26.8.1 is on the vpn list
  +20  datacenter  IP 2.26.8.1 is on the datacenter list
```

Want to block every VPN? Raise its weight above `block_above` in the config. You can also add your own lists: any https URL with one IP or CIDR per line.

## Connect your service

Your service asks Trapcat about every user who connects, and refuses the connection if the answer is `block`. Turn the API on with `api.listen` and `api.token` in the config, then:

```console
$ curl -s http://127.0.0.1:8787/v1/connections \
    -H "Authorization: Bearer $TRAPCAT_TOKEN" \
    -d '{"ip": "203.0.113.7", "service": "game-server", "identifiers": {"name": "Tom"}}'
{"action":"flag","score":60,"signals":[{"name":"banned_ip","weight":60,"reason":"IP 203.0.113.7 is on the ban list (ban evasion)"}]}
```

It works from any language that can send an HTTP request. Your service can also ban users with `POST /v1/bans`. See [docs/api.md](docs/api.md) for the details.

**Websites in PHP, Node.js or Python** copy one file and ask at the login. A banned account is recognized from any IP:

```php
$result = $trapcat->check(Trapcat::visitorIp(), $user['name'], $user['id']);
if (!$result['allowed']) exit('To appeal, send us this code: ' . $result['code']);
```

**Any site behind nginx** can keep banned IPs out without programming. See [plugins/web](plugins/web/) for both.

**Game servers scripted in Pawn** need no HTTP code of their own. `trapcat install-script DIR` copies a ready-made filterscript into the server's folder, and your gamemode stays as it is. If you would rather have it in your own script, copy [`trapcat.inc`](plugins/pawn/) and add four calls:

```pawn
Trapcat_Init();                         // when the server starts
Trapcat_Check(playerid);                // when a player joins
Trapcat_SetAccount(playerid, account);  // after the login
Trapcat_Ban(playerid, "cheating", 7);   // in your ban command, for 7 days
```

Both kick blocked players, keep a copy of the banned IPs for when Trapcat is down, and check everybody who got in meanwhile once it is back. See [plugins/pawn](plugins/pawn/).

**Game servers scripted in Lua** get the same with `trapcat install-script DIR` and one line in the server's config. Players are checked before they get in. See [plugins/lua](plugins/lua/).

**Game servers with plugins in Java** need only `trapcat install-script DIR` and a restart. Bans from the server's own `/ban` count too. See [plugins/java](plugins/java/).

See [docs/architecture.md](docs/architecture.md) for how the pipeline works.

## Project layout

```
cmd/trapcat/        the trapcat binary (CLI entry point)
cmd/trapcat-gui/    the admin window
internal/agent/     the detection pipeline
internal/api/       local HTTP API for your services
internal/client/    client for the API
internal/console/   commands such as /tcban, and who is on the servers
internal/config/    config loading and validation
internal/event/     a connection attempt
internal/signals/   evidence collectors (ban list, IP lists)
internal/honeypot/  decoy port (notices and tarpits scanners)
internal/identity/  name comparison and client ID hashing
internal/iplist/    fast IP range lists, downloading and loading
internal/setup/     writes the first config
internal/score/     risk score and decisions
internal/store/     ban storage
internal/firewall/  blocks banned IPs on the whole computer
internal/notify/    admin notifications
internal/wire/      JSON types of the API
internal/version/   version and build information
internal/watch/     alerts when the agent stops answering
configs/            example configuration
plugins/web/        for websites: PHP, Node.js, Python and nginx
plugins/java/       plugin for game servers with plugins in Java
plugins/lua/        script for game servers scripted in Lua
plugins/pawn/       include and filterscript for game servers scripted in Pawn
deploy/systemd/     systemd services and list-update timer
deploy/windows/     the setup for Windows
deploy/docker/      for the container
docs/               architecture and design notes
assets/             logo and wordmark
```

## Roadmap

- [x] Project skeleton: config, CLI, agent
- [x] Detection pipeline with risk score and reasons
- [x] Ban list in a local database (SQLite) with `ban` / `unban` / `bans`
- [x] `trapcat explain` to show why a user was flagged or blocked
- [x] VPN, datacenter and Tor detection from public lists
- [x] Local HTTP API, so any service can ask for a decision
- [x] Match names and client IDs with banned users
- [x] Admin window: who tried to get in, ban and unban
- [x] Honeypot: a decoy port that notices and tarpits scanners
- [x] Discord notifications
- [x] IPv6 network bans, and an alert when Trapcat is down
- [x] Notice brand-new users right after a ban
- [x] Include for game servers scripted in Pawn
- [x] Appeal codes, trusted users, and a backup before each database update
- [x] Bans made on the game server itself, "banned player is back" with provider and country, trial mode
- [x] Trapcat commands in the game and in the admin window
- [x] Admin window with icons, and who is online with one click to kick or ban
- [x] Setup for Windows that asks what you protect
- [x] A Trapcat panel in the game
- [x] Bans that block on the firewall, on Linux and Windows
- [x] Script for game servers scripted in Lua
- [x] Plugin for game servers with plugins in Java
- [x] Ready-made files for websites in PHP, Node.js and Python and for nginx, and a container
- [ ] TCP/IP fingerprinting
- [ ] Integrations for more multiplayer game platforms
- [ ] eBPF/XDP blocking, Helm chart

## Credits

VPN and datacenter lists by [X4BNet/lists_vpn](https://github.com/X4BNet/lists_vpn) (MIT), built from [IPLocate.io](https://www.iplocate.io) ASN data (CC BY-SA 4.0). Tor exit list by [the Tor Project](https://www.torproject.org). Internet provider and country data by [iptoasn.com](https://iptoasn.com) (public domain). Trapcat does not ship these lists; each server downloads them from the source.

## Security

Found a vulnerability? Please report it privately, see [SECURITY.md](SECURITY.md).

## License

```
 TTTTTTTTTT RRRRRRRRR    AAAAAA   PPPPPPPPP   CCCCCCCCC   AAAAAA   TTTTTTTTTT
 TTT::::TTT R::RRRR::R  A::AA::A  P::PPPP::P C::CCCCCCC  A::AA::A  TTT::::TTT
    T::T    R::R  R::R A::A  A::A P::P  P::P C::C       A::A  A::A    T::T
    T::T    R::RRRR::R A::AAAA::A P::PPPP::P C::C       A::AAAA::A    T::T
    T::T    R:::::::R  A::::::::A P:::::::P  C::C       A::::::::A    T::T
    T::T    R::R  R::R A::A  A::A P::P       C::CCCCCCC A::A  A::A    T::T
    TTTT    RRRR  RRRR AAAA  AAAA PPPP        CCCCCCCCC AAAA  AAAA    TTTT
```

[AGPL-3.0](LICENSE). In short:

- **You may** use Trapcat for free, for yourself, your server or your company.
- **You may** change it, share it, and build a similar app from it. If you share that app or let others use it over a network, its source code must be open under the same license.
- **You may not** use "Trapcat" or its logo as the name or logo of your app. Saying that it is based on Trapcat is fine.
