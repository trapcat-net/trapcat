# Trapcat architecture

Trapcat is one self-hosted Go binary that sits next to the services it protects.

```
users ──► [ trapcat agent ] ──► your service (game server, website, API, SSH)
               │
               ├─ collects signals   network: IP, internet provider, VPN/datacenter/Tor
               │                     service: names, client IDs, who is new
               ├─ risk score 0-100   above flag_above → notify admins, above block_above → block
               └─ enforcement        your service refuses the user, and optionally the firewall
```

## Principles

- **Self-hosted.** Data never leaves the server it protects.
- **Privacy first.** Store client IDs only as hashes, keep data for a limited time, never collect hardware serials or scan user devices.
- **Never block on IP alone.** Shared IPs (CGNAT, mobile networks) are common, so decisions combine several signals and every block can be explained and appealed. A ban-list match alone has weight 60, below the default block threshold of 80: it flags, it does not block. Admins who prefer to block can set `detection.banned_ip_blocks`.
- **Stay available.** If one signal source fails, the others still decide. Trapcat never blocks everyone because a lookup is down. Without the bans it gives no answer instead of "allow", so the service falls back to its own copy of the ban list.
- **Fail loudly on config.** A feature that is configured but not available in the running build stops trapcat at startup instead of silently not protecting.

## The pipeline

Every connection goes through the same steps:

```
event ──► collectors ──► signals ──► scorer ──► decision ──► answer + notifier  
                ▲                                               │
                └──────────────────── store ◄────────────────────┘
```

| Step | Package | What it does |
|---|---|---|
| Event | `internal/event` | One connection: IP, port, protocol, time, and identifiers the service knows (name, client ID) |
| Collectors | `internal/signals` | Each `Collector` looks at an event and returns `Signal`s with a weight and a human-readable reason. Today: the ban list, banned names and client IDs, new users, and VPN / datacenter / Tor IP lists |
| Scorer | `internal/score` | Adds the weights (clamped to 0-100) and returns a `Decision`: allow, flag or block, with the reasons |
| Answer | `internal/api` | The service that asked refuses the user |
| Notifier | `internal/notify` | Tells admins about flags and blocks: Discord, through a queue so a slow Discord never delays a decision |
| Store | `internal/store` | Bans with names and hashed client IDs, attempts, and which hashed client IDs were seen. SQLite on disk, plus an in-memory store for tests |
| Agent | `internal/agent` | Builds the pipeline from the config and runs events through it |

Every step is a Go interface, so new signal sources, firewalls, notification
channels and storage backends plug in without changing the rest.

`Agent.Evaluate` runs the pipeline up to the decision without acting on it;
`trapcat explain` uses it. `Agent.Handle` evaluates, records and notifies.

## Firewall

`trapcat firewall` (`internal/firewall`) blocks banned IPs on the whole computer. It is a second
process, because the agent talks to the network and should not have the right to change the firewall:
CAP_NET_ADMIN on Linux, a service of the system on Windows. The two share only the database and
`firewall.json` next to it, in which the firewall tells the agent every 20 seconds how it is going.

It follows the ban list and not the decisions: a block decision is about a person, often on an IP
that others use too, and is carried out by the service. Once a second it compares the ban list with what it
applied. On Linux it replaces its own nftables table in one transaction, with an end in the kernel for each
block. See [firewall.md](firewall.md) for what is never blocked.

## Input: the local API

Events come from the service itself: it calls `POST /v1/connections` when a
user connects, and `internal/api` turns the request into an `Event`, passes
it to `Agent.Handle` and returns the decision. Unlike packet capture, this
also delivers names and client IDs, and works on every operating system.

The API is off by default. When it is on, a token of at least 32 characters
is required, even on loopback, because any local process could otherwise
query it. See [api.md](api.md).

`/v1/simple/` offers the same as forms and plain text, for script languages without
headers or JSON. `plugins/pawn/trapcat.inc`, `plugins/lua/server.lua`
and `plugins/java` use it.

## Honeypot

`internal/honeypot` opens a decoy port (`honeypot.listen`). No real user talks
to it, so every connection is treated as an attacker: it is recorded as a
`honeypot` attempt, the address is remembered (loopback excepted), and the
connection is held open and idle (a tarpit) to waste the scanner's time. This is
not a ban: a web page can make the browser of an honest user connect, so the
`honeypot` signal is worth only +20. It cannot flag on its own, nor block together
with a banned IP, and the ban list that services copy leaves it out. The honeypot never
sends anything to or runs anything on the attacker's machine. Held connections
are capped so a flood cannot exhaust the server, and hits are saved one at a time so
that it does not slow down decisions about real users.

## Attempts

`Agent.Handle` records every flagged or blocked user, so admins can see who
tried to get in. Allowed users are never listed; only their hashed client ID is
kept, see [New users](#new-users). The same user on the same IP
and service is one row with a counter (a check before the login and one after it are the
same visit), at most 10,000 rows are kept, and rows
older than `storage.keep_attempts_days` are deleted every hour. Client IDs are
stored as hashes, as in bans.

Each attempt has a random appeal code of six characters. A blocked user is told the code,
and an admin finds the attempt with it. It holds no information itself, and only works as
long as the attempt is kept.

## A banned player is back

A `Signal` can point to a ban. `signals.FindReturned` takes the signals that point to the same
person, adds those that say nothing about who it is (at most 30 points each, so a VPN that an admin
gave 90 points does not turn strangers into banned players), and counts a shared IP as 60 even
with `detection.banned_ip_blocks`. More than 80 is strong evidence. At least one of them must be the
account, the name or the IP itself; the time of joining or the provider is not enough. The agent
then adds provider and country of both addresses and stores the result with the attempt, as a
`back.Report`. The window, Discord, the terminal and the log all show that same report.

## Bans from the game server

`internal/serverbans` reads the bans that a server makes with its own ban system, from a MySQL
query or a ban file (see [server-bans.md](server-bans.md)). They are stored next to trapcat's own bans with
`server = 1`, always as a whole: what is no longer there was lifted. MySQL is read in a
read-only transaction. Reading fails closed: after an error the last copy stays.

## Trial mode

With `actions.trial`, `Agent.Handle` turns every `block` into a `flag` that is marked as trial,
and `/v1/simple/bans` is empty so that services do not refuse anybody from their copy either.

## Trusted users

An admin can vouch for a user, typically after an appeal. All signals of that user are then
replaced by one called `trusted`, with weight 0. Only `banned_client_id` is stronger.

- If the client ID is known, it alone decides who the trusted user is.
- A service may ask before the login, without a client ID. Then the exact name together
  with the IP (for IPv6 the `/64`) stands in for it. Somebody on the same IP who takes that
  name gets to the login, but not past it with another account.
- A user trusted without a client ID gets the first one seen with that name and IP.
- Banning the client ID, or the name on that IP, ends the trust.

Trapcat keeps the hashed client ID, IP and name of trusted users until they are removed.

## Storage

Bans live in one SQLite file (`storage.path`). The agent and CLI commands
such as `trapcat ban` open the same file, so a new ban applies to the next
connection without restarting the agent. The schema version is kept in
SQLite's `user_version`; migrations run on start, and a database written by
a newer build is refused rather than modified. Reading uses its own connections, so
decisions do not wait while something is written.

Before a migration, the database is copied next to it, as `trapcat.db.schema-6.bak` for
one with schema 6. Without that copy the migration does not run. To go back to the build
before:

1. Stop Trapcat.
2. Delete the database and the files ending in `-wal` and `-shm` next to it.
3. Rename the `.bak` file to the name of the database, and start the older build.

Changes made since the update are lost. Backups hold data about users like the database
does, so they are deleted after 30 days.

A ban is never shortened by banning the same IP again. Each name and client ID in it has
its own end, because people who share an IP can be banned for different times.

A ban on a public IPv6 address covers its `/64`, the network one customer gets,
and is stored under the first address of it. Networks that unrelated people share
(link-local, private, NAT64 and Teredo addresses) are banned by exact address.
Attempts keep the exact address.

Many providers give a home a whole block of 256 such networks (a `/56`), and the router may get
another one after a restart. A ban does not cover the block, because with other providers
it belongs to several homes. An address next to a banned network gets the signal `near_banned_ip`
(+30) instead. Alone it does nothing, but it flags together with the same or a similar name,
or for a new user right after the ban. It is skipped on VPN, datacenter and Tor lists.

## When the agent is down

A service that gets no answer decides on its own, so an outage is a way in.
Three things limit it: services can keep a copy of the ban list (`GET /v1/bans`
with an `ETag`), `/v1/health` fails when the database does, and `trapcat watch`,
a separate process, tells Discord when the agent stops answering. See
[api.md](api.md#when-trapcat-does-not-answer).

## Recognizing a person

A ban can hold names and client IDs next to the IP. The identity collector
compares them with those of every new user:

| Signal | Weight | Alone | On a banned IP (+60) |
|---|---|---|---|
| `banned_client_id` | +90 | block | block |
| `banned_name` (same name) | +35 | allow | block |
| `similar_name` | +25 | allow | block |

Same means equal apart from case, accents, symbols and look-alike letters.
Similar also ignores number tricks (`T0m`), added numbers and repeated
letters, and allows one typo from 6 letters and two from 10.

A name with the default `vpn` and `datacenter` lists reaches 80 at most, which
flags. With a Tor exit that is on those lists too, the same name blocks.

Client IDs are stored as SHA-256 hashes. That keeps them out of plain sight,
but somebody with the database could still guess short IDs, so protect the
file. Names are stored as text, because similar names cannot be found from a
hash. Unbanning deletes both.

The agent keeps banned names in memory. Every change to the bans raises a
revision number in the database, and names are loaded again when it changes,
so a ban from the command line counts for the next connection.

## New users

Somebody who changes IP, name and client ID at once matches no ban. What is left
is the timing: they show up as a brand-new user soon after the ban. The newcomer
collector gives a user whose client ID was first seen within the last 24 hours:

| Signal | Weight | When |
|---|---|---|
| `new_user` | +5 | always |
| `joined_after_ban` | +25 | first seen within 30 minutes after a ban |
| `same_provider` | +25 | on the internet provider of a user banned in the 24 hours before |

All three add up to 55, which flags. Honest new users can match too, so these
never block on their own. They do block together with, for example, a banned IP
(+60) or the name of a banned user (+35).

- Only bans on a known user count, meaning a name or client ID is in the ban.
  An IP alone says too little about who might come back.
- `same_provider` is skipped for addresses on a VPN, datacenter or Tor list,
  because strangers share those, and for the banned network itself and the ones next to it.
- For the first 7 days nobody is called new, since every regular would be.
- Users without a client ID are not judged.

To know who is new, Trapcat keeps the SHA-256 hash of each client ID with the
first and last visit, and no IP or name. A hash is deleted
`storage.keep_seen_days` (180) after the last visit; 0 turns all of this off. At
most a million are kept.

Providers come from the public-domain table of [iptoasn.com](https://iptoasn.com),
which `trapcat lists update` downloads (about 11 MB) next to the IP lists. The country in it
is where a network is registered. That is not always where it is used: providers in Kosovo, for
example, are registered under Albania.

## IP lists

VPN, datacenter and Tor lists are plain text files, one IP or CIDR per line,
in `detection.lists_dir`. `trapcat lists update` downloads them over https
(max 64 MiB per source), checks that the result contains addresses, and
replaces the file atomically, so a failed download keeps the old list.

In memory each list is a sorted slice of merged ranges per address family;
a lookup is one binary search (about 140 ns for 50,000 ranges). The agent
checks the files once a minute and swaps in a new version without locking
the hot path. A list that is missing is skipped with a warning.

List weights stay below the flag threshold by default: a VPN is a reason
to look closer, not proof of ban evasion.

## Code layout

```
cmd/trapcat/        CLI entry point
cmd/trapcat-gui/    admin window (Tk, no C compiler needed)
internal/agent/     the pipeline
internal/api/       local HTTP API
internal/back/      the report about a banned player who came back
internal/client/    client for the API, used by the admin window
internal/console/   commands such as /tcban, the panel in the game, who is on the game servers, and cooldowns
internal/config/    configuration loading and validation
internal/event/     the Event type
internal/firewall/  blocks banned IPs in nftables or the Windows firewall, a process of its own
internal/honeypot/  decoy port that notices and tarpits scanners
internal/identity/  name comparison and client ID hashing
internal/iplist/    IP range sets, list files and downloads
internal/notify/    notifiers
internal/score/     scoring and decisions
internal/serverbans/  bans from the game server's own database or ban file
internal/signals/   Signal type, Collector interface, ban-list, identity and IP-list collectors
internal/store/     Store interface, SQLite and in-memory stores, schema migrations
internal/version/   build information
internal/watch/     alerts when the agent stops answering
internal/wire/      JSON types shared by the API and its client
plugins/web/        for websites: PHP, Node.js, Python and nginx
plugins/java/       plugin for game servers with plugins in Java
plugins/lua/        script for game servers scripted in Lua
plugins/pawn/       include and filterscript for game servers scripted in Pawn
```

## Releases

Each public release is a numbered **build**: Build 1, Build 2, and so on, with
the git tag `build-1`, `build-2`, … Pushing such a tag publishes the release.
Only the newest build has downloads: `deploy/release/retire.sh` takes them away
from the older ones, after it has checked the new files.
A codename spans many builds: **Paw** first, then **Tom**.
