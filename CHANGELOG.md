# Changelog

Each release is a numbered build, from Build 1 on. Codenames span many builds: **Paw**, then **Tom**.

## Build 22 · Paw

### Features

- **IPv6 next to a ban:** many homes have 256 networks to switch between. Somebody who comes from the same block as a banned user is now flagged if something else fits too, such as a similar name or a new account right after the ban. The address alone does nothing, because some providers share a block between homes
- **Websites in Python:** one file to copy, for Django, Flask, FastAPI and others. See [the guide](https://github.com/trapcat-net/trapcat/tree/main/plugins/web#python)
- **`trapcat backup FILE`** copies all bans and other data while Trapcat runs, for safety or to move to another server. See [docs/backup.md](https://github.com/trapcat-net/trapcat/blob/main/docs/backup.md)

### Notes

- The license is still AGPL-3.0. At its end it now says in plain words what you may do, and that other apps may not use the name or logo of Trapcat
- The database does not change

## Build 21 · Paw

For websites and cloud servers, and the panel in more games. **If you use the script for servers in Lua, please update.**

### Security

- **Script for game servers in Lua (Build 19 and 20): every player could use the admin commands**, for example `/tcban`.
  The game server gives the right `command.tcban` to everybody as soon as a script adds that command, and Trapcat took it
  for the right of an admin. Now it asks for `command`, or for `trapcat.tcban` for a single command.
  **To update:** run `trapcat install-script` again and restart the game server. If you gave somebody `command.tckick` or
  similar, write `trapcat.tckick` instead. Then look through `trapcat bans` for bans that no admin made.
  The scripts in Pawn and the plugin in Java do not have this mistake

### Features

- **Websites in PHP and Node.js:** one file to copy, and two lines at the login. A banned account is recognized from any IP. See [the guide](https://github.com/trapcat-net/trapcat/tree/main/plugins/web)
- **Any site behind nginx:** nginx asks Trapcat about the IP of each visitor, without programming. Other web servers can use the new `GET /v1/gate`
- **Container:** Trapcat for Docker, without root, with its own daily download of the lists. See [docs/docker.md](https://github.com/trapcat-net/trapcat/blob/main/docs/docker.md)
- **The panel `/tc` in every game:** on servers scripted in Lua and with plugins in Java it is in the chat. Answer with `/tc 1`, `/tc 2` and so on. Players download nothing
- `trapcat setup --listen` sets where the API listens, and `TRAPCAT_CONFIG` where the config is

### Fixes

- The log now also warns about a wrong token from scripts of game servers
- Script in Lua: a new ban also counts right away if Trapcat stops, not only after 30 seconds

### Notes

- Only the newest build has downloads from now on. Older builds keep their page with the changes
- The database does not change

## Build 20 · Paw

A plugin for game servers in Java, and the result of a long security check. Please update.

### Features

- **Plugin for game servers with plugins in Java:** checks players before they get in, follows the bans of the server's own `/ban`, and has the `/tcban` commands. `trapcat install-script` installs it. See [the guide](https://github.com/trapcat-net/trapcat/tree/main/plugins/java)

### Changes

- The box with the names, behind the logo in the admin window, opens with a cover instead of a black screen
- **Proof of origin:** you can check that a download was built on GitHub from the public code: `gh attestation verify FILE --repo trapcat-net/trapcat`
- Every change is checked for libraries with known vulnerabilities, and the tools that build a release are pinned to exact versions

### Fixes

- Releases are built with Go 1.27.5. Earlier builds used Go 1.26.0, which has known vulnerabilities in its network and TLS code. Please update
- A banned user could get in with a name longer than 256 bytes, because the check then ended with an error. Long names are cut now
- Invisible characters, Greek letters, small capitals and letters in black boxes no longer hide the name of a banned user
- A ban from your service is no longer lost if its reason or the name of the admin is too long or has a line break
- Somebody who tries thousands of names no longer pushes the attempts and appeal codes of others out of the list
- `tcban` with an IP, and commands with a number, no longer hit somebody else if a player has that IP or number as their name
- A name full of emoji no longer stops the Discord message
- Lists are never downloaded without encryption, also not after a redirect, and a range as wide as half of the internet in a list is ignored
- **Linux:** other users of the server could read the database with IPs and names. The services also have fewer rights now. Copy the new files from `deploy/systemd`
- **Windows:** the setup takes the data folder over if somebody without rights made it before
- The log warns about requests with a wrong token, and about users with a local IP, which means that your service sends the IP of its proxy

### Notes

- The panel `/tc` is not in this plugin yet
- On servers that do not check accounts, the plugin works only with IP, name and signs such as a VPN, because anybody could use the account of somebody else
- The database does not change

## Build 19 · Paw

Bans can block an IP on the whole server, and there is a script for game servers in Lua.

### Features

- **Blocking on the firewall**, for cloud servers: a ban blocks the IP on the whole computer, and an unban opens it again. Uses nftables on Linux and the Windows firewall on Windows. See [docs/firewall.md](https://github.com/trapcat-net/trapcat/blob/main/docs/firewall.md)
- **You cannot lock yourself out easily:** your own IP under `actions: never_block:`, whoever is logged in on a Linux server, trusted users and local addresses are never blocked
- **Block whoever touches the decoy port**, if you want: `honeypot: block_hours: 24`. Off by default, and it always ends by itself
- `trapcat firewall --show` lists what is blocked, until when, and what stays open and why
- **Script for game servers scripted in Lua:** checks players before they get in, follows the bans of the usual admin panel, and has the `/tcban` commands. `trapcat install-script` installs it. See [the guide](https://github.com/trapcat-net/trapcat/tree/main/plugins/lua)
- The setup for Windows asks a cloud server whether a ban should block, and for your own IP

### Changes

- The line at the bottom of the admin window is plain text with thin lines between the parts, without boxes. It also shows whether the firewall works

### Fixes

- Two Trapcat programs that opened a new database at the same moment could stop each other

### Notes

- Nothing blocks on the firewall after an update until you turn it on. On Linux, copy and enable `trapcat-firewall.service`
- The panel `/tc` is not in the Lua script yet
- The Lua script was tested outside a real game server, with stand-ins for the functions of the game. Please [report](https://github.com/trapcat-net/trapcat/issues) what does not work
- The database does not change

## Build 18 · Paw

A panel in the game: ban, kick and look up players with a few clicks.

### Features

- **Panel in the game:** type `/tc` to see who is online, which banned players came back, and all bans. Pick a player for Info, Kick, Cooldown or a ban, and lift bans, without typing a command. It works with the normal game client; players install nothing
- **Right click** on a user in the admin window opens a menu with what you can do with them
- **Columns stay as you leave them** the next time you open the window. A right click on the titles has **Reset Columns**

### Changes

- The toolbar buttons have no frames any more, until the mouse is over them
- **BANNED PLAYER IS BACK** now stands on a light red line, so nobody misses it
- The title of the window no longer shows the address of the server, so it is not in your screenshots. Hold the mouse over **Connected** at the bottom to see it
- The build of Trapcat is at the bottom right

### Notes

- The panel needs this build of Trapcat **and** its new script on the game server. Run `trapcat install-script` with the server's folder again, then restart the game server. If you use `trapcat.inc`, also add `Trapcat_Dialog` to `OnDialogResponse`, see [the guide](https://github.com/trapcat-net/trapcat/tree/main/plugins/pawn)
- If your gamemode already has a command `/tc`, choose another one with `panel = /trapcat` in `trapcat.ini`
- The older scripts keep working, without the panel. The database does not change

## Build 17 · Paw

A setup for Windows, and a brighter cat.

### Features

- **Setup for Windows:** installs Trapcat and the admin window, and asks what you protect: a game server, a website or app, a cloud server, or custom. See [docs/windows.md](https://github.com/trapcat-net/trapcat/blob/main/docs/windows.md)
- **Trapcat runs in the background on Windows** as a service with few rights, also after a restart, and downloads its lists every day
- `trapcat setup --use game|app|server` writes a first config with a new token, on every system
- **Settings** in the admin window, under File. For a website, app or cloud server it leaves out Online, Kick and Cooldown

### Changes

- **New icon:** bright green, easy to see on a dark taskbar
- The names behind the logo now move up, as at the end of a film
- Softer colors for the admin and the reason in the details. The selected row keeps its red, yellow or purple text
- On Windows, the config is now looked for in `C:\ProgramData\Trapcat`

### Notes

- For a cloud server, Trapcat only records who scans it. It does not block anybody there on its own yet
- The setup is not signed, so Windows may say that the publisher is unknown
- The script for game servers and the database do not change

## Build 16 · Paw

A new look for the admin window: find everything at a glance.

### Features

- **Toolbar with big icons** for everything an admin does. Buttons that do not fit the selected row are gray
- **Online:** a new tab with who is on the server now, with internet provider, country and VPN. Select a player, then **Kick**, **Cooldown**, **Ban** or **Info**, without typing a command
- **Tabs with icons and numbers**, so you see at once that somebody came back
- **Colors and icons in the lists:** red for blocked, yellow for let in but suspicious, purple for a VPN
- **Details on the right** instead of below, with more room for the list. The admin who banned and the reason stand out in their own boxes
- Click the logo in the corner to see who made Trapcat
- API: `GET /v1/players` lists who is on the game servers

### Changes

- The lists refresh every 5 seconds instead of 10
- What the buttons do is also written in the tab **Terminal**

### Notes

- **Online**, **Kick** and **Cooldown** need this build of Trapcat on the server, and the script of Build 15 or newer on the game server. The rest also works with an older Trapcat
- The script for game servers and the database do not change

## Build 15 · Paw

Ban, kick and look up players with a command, in the game and in the admin window.

### Features

- **Commands:** `/tcban` (forever), `/tctban` (for some time), `/tckick`, `/tccd` (cooldown: kicks a player and keeps them out for some minutes), `/tcunban` and `/tcinfo` (IP, provider, country and VPN). They work in the game and in a terminal, and take a name, a part of it, or the player's number
- **Terminal** in the admin window: a new tab for the same commands without the slash. `tcplayers` lists who is on the server
- The same on the command line of the server, such as `trapcat tckick Tom spam`
- **Who may use them in the game:** server (RCON) admins, the accounts you list under `commands: admins:` in the config, and players your gamemode vouches for with `TrapcatAdmin`. Admins cannot ban or kick each other from the game
- API: `POST /v1/commands`, and `POST /v1/simple/sync` and `/v1/simple/command` for scripts of other game servers

### Notes

- The commands need the new script. Run `trapcat install-script DIR` again and restart the game server. If you use `trapcat.inc` in your own script, copy the new one and call `Trapcat_Command` in `OnPlayerCommandText`
- For the commands, the script tells Trapcat about once a second who joined or left. Trapcat keeps the list of players only in memory, with hashed accounts
- A cooldown keeps out the account and the IP, is not a ban, and ends when Trapcat restarts
- A player on cooldown is told when they can join again. The simple API then answers `block 100 wait 240`, with the seconds left
- The database does not change, so you can go back to Build 14 at any time. Take `commands` out of the config then, or Build 14 warns about it

## Build 14 · Paw

Keep your own `/ban` command. Trapcat reads your server's bans and tells you when a banned player is back.

### Features

- **Banned player is back:** one clear message with who it is, the old and the new IP with internet provider and country, who banned them and why, and the evidence. It is in the new tab **Came Back** in the admin window, on Discord, in `trapcat back` and in the log. It only appears when the evidence is strong
- **Bans from your game server:** Trapcat reads the bans that the server makes with its own ban system, from a MySQL or MariaDB database or from the server's ban file. It only reads, and notices when you unban somebody. `trapcat server-bans` tests the settings. See [docs/server-bans.md](https://github.com/trapcat-net/trapcat/blob/main/docs/server-bans.md)
- **Ready-made filterscript** for servers scripted in Pawn: `trapcat install-script DIR` copies it into the server's folder with its settings. Your gamemode does not change, except for one optional line that tells Trapcat the account after a login. See [plugins/pawn](https://github.com/trapcat-net/trapcat/tree/main/plugins/pawn)
- **Trial mode:** with `actions.trial: true` Trapcat only reports whom it would block, and lets everybody in. Good for trying it out on a busy server
- `COMMANDS.txt` lists all commands on one page
- Bans show who made them: `trapcat ban --by`, `banned_by` in the API, and the new last argument of `Trapcat_Ban`

### Changes

- Names of internet providers no longer start with the short handle of the network
- The table of internet providers is now also used, and downloaded, with `storage.keep_seen_days: 0`. Turn it off with `detection.providers_url: ""`
- `trapcat.inc` compiles without a warning on version 3.10.10 of the compiler
- `GET /v1/bans` can list an IP twice, once for a ban from Trapcat and once for one from the server. The new field `server` tells them apart

### Notes

- The country is where the provider's address is registered. That can differ from where the player is, and it is never used as evidence
- The systemd service may now read, but not change, files below `/home`, for the ban file of a game server. Copy the new `trapcat.service` if you use one
- After this update the database cannot be opened by Build 13 or older. To go back, use the backup that Trapcat makes when it first starts with this build

## Build 13 · Paw

For players who are blocked by mistake.

### Features

- **Appeal codes:** a blocked user gets a short random code, such as `K7M-4QX`, to give to an admin. `trapcat appeal CODE` or **Appeal Code** in the admin window shows who they are and why they were blocked. The code tells the user nothing about the reasons. It is in the API answer, in the Discord message, and shown to players by `trapcat.inc`
- **Trusted users:** `trapcat trust CODE` or **Trust** in the admin window lets a user in from now on, for example the brother of a banned player on the same IP. Trust belongs to an account and never to an IP alone, and a ban on that account is always stronger. `trapcat trusted` lists them and `trapcat untrust ID` removes one
- **Automatic backup:** Trapcat copies its database before an update changes it, and does not start if that fails. The backup is next to the database, ends in `.bak`, and is deleted after 30 days. See [how to go back](https://github.com/trapcat-net/trapcat/blob/main/docs/architecture.md#storage)

### Changes

- **The honeypot no longer bans.** Somebody who knew your honeypot port could trick honest users into connecting to it, for example with a hidden link on a web page, and get them banned. A hit now adds +20 to the score and never flags or blocks on its own, not even with `detection.banned_ip_blocks: true`. It is also left out of the ban list that services copy. See [docs/honeypot.md](https://github.com/trapcat-net/trapcat/blob/main/docs/honeypot.md)
- Honeypot hits are forgotten after 7 days unless `honeypot.ban_days` says otherwise. It was forever before
- `trapcat unban` also makes Trapcat forget a honeypot hit

### Notes

- Existing honeypot bans are converted when Trapcat starts, and keep their end. They disappear from the list of bans. A ban that also has a name or client ID stays a ban
- After this update the database cannot be opened by Build 12 or older. To go back, use the backup that Trapcat makes when it first starts with this build
- Appeal codes need the new `trapcat.inc`. The one from Build 11 or 12 keeps working without them
- The simple API now adds the code behind the score: `block 85 K7M-4QX`. If you wrote your own client for it, check that it can handle this

## Build 12 · Paw

Fixes for problems that would show up on a busy server.

### Fixes

- **Shared IPs:** when two people were banned on the same IP, the last ban set the end for both. A short ban could free somebody who was banned forever, and the other way around. Every name and client ID now has its own end, and banning an IP again never shortens the ban. To shorten one, unban it first
- **Broken database:** Trapcat answered `allow` for everybody when it could not read the bans. It now answers with an error, so your service uses its own copy of the ban list
- **Honeypot floods:** many connections to the honeypot could slow every check down to seconds, and stop Trapcat completely when the system ran out of open files. Checks no longer wait for anything that is being saved, and the honeypot recovers
- `trapcat ban --for` with a very long time could ban forever or not at all. More than 100 years is now refused
- Discord did not tell you when a flagged user was blocked a moment later, for example after the login
- A user who was checked when joining and again after the login was listed twice, and banning the first entry left out the client ID

### Changes

- Typing mistakes in the config are reported by every command instead of being ignored
- When you unban a user who is also banned on another IP, `trapcat unban` and the admin window tell you
- The admin window keeps its place in the list when it refreshes
- `GET /v1/bans` has a new field `same_user`
- Updated two libraries with known security problems. Only the admin window used the affected parts

### Notes

- After this update the database cannot be opened by Build 11 or older. Copy the file at `storage.path` first if you may want to go back

## Build 11 · Paw

Connects game servers scripted in Pawn.

### Features

- `trapcat.inc`, an include for multiplayer servers scripted in Pawn. Four calls check every player who joins, check again with the account after the login, kick those who are blocked, and send bans to Trapcat. See [plugins/pawn](https://github.com/trapcat-net/trapcat/tree/main/plugins/pawn); it is also in the download, under `plugins/pawn`
- When Trapcat is down, the include kicks players whose IP is in its copy of the ban list and keeps new bans until they can be sent. Everybody who got in meanwhile is checked once Trapcat is back
- A simple API with forms and plain text, for script languages that cannot send headers or JSON: `/v1/simple/connection`, `/v1/simple/ban` and `/v1/simple/bans`. See [docs/api.md](https://github.com/trapcat-net/trapcat/blob/main/docs/api.md#simple-api)

### Notes

- Tested on a real server with test bots, not yet on a public server with players. Reports are welcome
- The database did not change, so you can go back to Build 10

## Build 10 · Paw

### Features

- Trapcat notices a banned user who changes IP, name and client ID at once: a brand-new user (+5) who first shows up within 30 minutes after a ban (+25) or uses the same internet provider as a recently banned user (+25). Together these flag, and never block on their own
- `trapcat lists update` also downloads a table of internet providers (about 11 MB, public domain, by iptoasn.com). `detection.providers_url: ""` turns that off

### Changes

- **Privacy:** to know who is new, Trapcat now keeps a hash of the client ID of every user, also those it allows, with the first and last visit. No IP or name is kept with it, and it is deleted 180 days after the last visit. `storage.keep_seen_days: 0` turns this off
- The setting `detection.tcp_fingerprint` is gone: it never did anything. Old configs that contain it still work
- The systemd service no longer asks for network admin rights, which Trapcat does not use
- README and docs no longer describe firewall blocking and fingerprinting as if they already work

### Notes

- The check for new users starts after a week, once Trapcat knows your regulars. It needs client IDs from your service
- Run `trapcat lists update` once after updating to get the provider table
- After this update the database cannot be opened by Build 9 or older. Copy the file at `storage.path` first if you may want to go back

## Build 9 · Paw

Closes several ways for a banned user to get back in.

### Features

- A ban on an IPv6 address now covers its whole `/64` network, so switching to another address of the same connection no longer helps. Existing bans are converted when Trapcat starts
- `detection.banned_ip_blocks: true` blocks a banned IP on its own instead of only flagging it. Off by default, because IPs are shared
- `trapcat watch` posts to Discord when the agent stops answering and when it is back. Includes a systemd service
- `GET /v1/bans` supports `ETag`, so a service can keep a copy of the ban list for when Trapcat is down. [docs/api.md](docs/api.md#when-trapcat-does-not-answer) explains how
- The API returns `range` for bans, what the ban covers: an IP, or a `/64` network

### Fixes

- With `honeypot.ban_days` set, a banned user could connect to the honeypot to replace a long ban with a short one. The honeypot no longer shortens a ban
- `/v1/health` now fails with status 503 when the database cannot be read
- Discord sends one message per IPv6 network, so changing addresses cannot flood the channel
- The honeypot docs said that real services refuse a trapped address. They only flag it, unless another signal agrees or `banned_ip_blocks` is on

### Notes

- After this update the database cannot be opened by Build 8 or older. Copy the file at `storage.path` first if you may want to go back
- For IPv6, `ip` in ban answers is now the first address of the banned network

## Build 8 · Paw

### Features

- Discord notifications: set `actions.notify.discord_webhook` and Trapcat posts every flag and block to your channel, with the name, IP, score and reasons
- New minimalist app icon for `trapcat-gui`: the cat head and keyhole from the repository cover, on a transparent background

### Notes

- At most one Discord message per user and service every 10 minutes, and messages are sent in the background, so an attack cannot flood your channel or slow Trapcat down
- Mentions are switched off and user names are escaped, so a user called `@everyone` cannot ping your server
- Client IDs are never sent, and the webhook URL never appears in logs or errors
- A webhook URL that is not a Discord webhook is refused when Trapcat starts

## Build 7 · Paw

### Features

- Honeypot: a decoy port (`honeypot.listen`). Anyone who connects is recorded and banned, and the connection is held open (a tarpit) to waste a scanner's time
- A honeypot ban also protects your real services: the ban list blocks that address the next time it connects through the API
- New glossy 3D app icon for `trapcat-gui`, made from the organization avatar (also the Windows `.exe` icon)

### Notes

- The honeypot is off by default. Point it at a port that no real service uses
- Connections from localhost are recorded but never banned, so you can test without locking yourself out
- It never sends anything harmful: it only records, bans, and stalls

## Build 6 · Paw

### Features

- `trapcat-gui`, a simple admin window for Windows, Linux and macOS: see who tried to get in and why, ban and unban
- Trapcat remembers flagged and blocked users for 30 days (`storage.keep_attempts_days`, 0 turns it off). Users who are allowed are never recorded
- API: `GET /v1/attempts`, `GET /v1/bans`, `DELETE /v1/bans/{ip}`, and `POST /v1/bans` with `attempt_id` to ban a user who tried to get in

### Changes

- Releases are named by build number only: tags are `build-6` instead of `v0.1.5`, and files are named `trapcat_build-6_…`
- `trapcat version` prints `trapcat Build 6 · Paw`

### Notes

- The database is upgraded on first start. Build 5 and older cannot open it afterwards
- The programs are not signed yet, so Windows and macOS may show a warning

## Build 5 · Paw

### Features

- Trapcat recognizes a banned user on a new IP or VPN by client ID (+90, blocks on its own) or name (same +35, similar +25)
- Name matching sees through case, accents, look-alike letters, number tricks (`T0m`), added numbers (`Tom_99`) and small typos in longer names
- `trapcat ban` and `trapcat explain` take `--name` and `--client-id`
- `POST /v1/bans`: your service can ban a user with IP, name and client ID in one call
- `trapcat bans` shows names and the number of client IDs

### Privacy

- Client IDs are stored only as hashes. Names are stored as text, because similar names cannot be found from a hash
- Lifting a ban deletes its names and client IDs; those of expired bans are deleted when the next ban is added

### Notes

- A name match alone never flags or blocks: honest people share names
- Placeholder client IDs such as `unknown` or all zeros are ignored, so one ban cannot block everyone without an ID
- `detection.similar_names: false` turns off similar names; the same name still counts
- The database is upgraded on first start. Build 4 and older cannot open it afterwards, so back up `storage.path` first if you may want to go back

## Build 4 · Paw

### Features

- Local HTTP API: your service calls `POST /v1/connections` when someone connects and gets allow, flag or block with the reasons
- The running agent now judges real connections. Your service can refuse blocked users itself, without a firewall integration
- `GET /v1/health` for monitoring
- New config section `api` with `listen` and `token`. The API is off by default, and always requires a token when it is on
- API guide in `docs/api.md`

### Notes

- Names and client IDs can be sent already, but do not change the score yet
- `trapcat run` warns when the API is off, because it then has no connections to judge

## Build 3 · Paw

### Features

- VPN, datacenter and Tor detection from public lists (X4BNet/lists_vpn, Tor Project)
- `trapcat lists` shows each list, its weight and when it was updated
- `trapcat lists update` downloads the lists over https, validates them and keeps the old version if anything fails
- The running agent reloads changed lists within a minute, without a restart
- Weights per list (`vpn` +25, `datacenter` +20, `tor` +30), and your own lists in the config
- systemd timer `trapcat-lists.timer` refreshes the lists daily

### Notes

- A list match alone never flags or blocks. A banned IP that comes back on a VPN is blocked (60 + 25 = 85).
- `trapcat explain` shows list matches with their weight

## Build 2 · Paw

### Features

- Bans are stored in a local SQLite database (`storage.path`) and survive restarts
- `trapcat ban IP [--reason TEXT] [--for DURATION]`: durations like `30m`, `12h` or `7d`
- `trapcat unban IP` and `trapcat bans`
- `trapcat explain IP`: shows the score, the decision and every signal with its reason, without blocking
- The running agent sees bans added from the command line immediately
- Flags can come before or after the IP address

### Changes

- Requires Go 1.26 to build from source
- Database schema migrations run automatically on start; a database from a newer build is refused instead of damaged

## Build 1 · Paw

### Features

- `trapcat` CLI with `run`, `check-config` and `version`
- YAML configuration with defaults and validation
- Detection pipeline: event → collectors → scorer → enforcer + notifier
- Risk scoring 0-100 with flag and block thresholds, and a reason for every signal
- Ban-list collector: a banned IP alone flags but never blocks (IPs are shared)
- In-memory ban store with expiring bans
- Log-only enforcer (`actions.firewall: none`) for safe testing
- `trapcat version` shows the build number and codename
- Example config and systemd service

### Project

- CI: formatting, vet, tests with the race detector, golangci-lint, CodeQL
- Dependabot for Go modules and GitHub Actions
