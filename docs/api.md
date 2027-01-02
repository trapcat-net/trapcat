# Trapcat API

A small HTTP API on your own server. Your service asks Trapcat about every
user who connects, and gets back **allow**, **flag** or **block** with the
reasons. Your service then refuses the connection if the answer is `block`,
so this works on any system, without a firewall.

## Turn it on

The API is off by default. Create a token:

```bash
openssl rand -hex 32
```

Put it in the config and restart the agent:

```yaml
api:
  listen: 127.0.0.1:8787
  token: "paste the token here"
```

The token is a secret. Make sure only the user that runs Trapcat can read
the config file (`chmod 600 /etc/trapcat/config.yaml`), and never send the
token to clients.

Keep `listen` on `127.0.0.1` when your service runs on the same machine. The
API is plain HTTP: if it must be reachable from another machine, use a
private network or a TLS proxy, and restrict access with a firewall.

## POST /v1/connections

Call this once when a user connects.

```bash
curl -s http://127.0.0.1:8787/v1/connections \
  -H "Authorization: Bearer $TRAPCAT_TOKEN" \
  -d '{"ip": "203.0.113.7", "service": "game-server", "identifiers": {"name": "Tom", "client_id": "a1b2c3"}}'
```

**Behind a proxy**, such as a CDN, a load balancer or nginx, every visitor seems to have the
IP of the proxy. Send the visitor's own IP, which the proxy passes on in a header. Accept that header only
from your own proxy and take the entry that your proxy added, usually the last one in
`X-Forwarded-For`: visitors can send the header too, and would get in with any IP they like, or get
somebody else banned.

| Field | Required | Meaning |
|---|---|---|
| `ip` | yes | The user's IPv4 or IPv6 address, without a port |
| `service` | if you protect more than one | A service name from `protect` in the config |
| `identifiers` | no | What your service knows about the user. Use `name` and `client_id` where you can. At most 16, names up to 32 bytes. Of a `name` the first 256 bytes count |

Trapcat compares `name` and `client_id` with those of banned users. Other
identifiers are accepted but not used yet.

**`client_id` must belong to one person**, such as an account ID or an ID your
client software creates once per installation, and users should not be able to
choose it freely. A match blocks on its own, so never send a value that many
users share. If you have no ID for a user, leave it out. Without an ID, Trapcat
cannot tell whether a user is new, so decide yourself whether to let in a client
that should have one.

Answer:

```json
{
  "action": "block",
  "score": 85,
  "signals": [
    {"name": "banned_ip", "weight": 60, "reason": "IP 203.0.113.7 is on the ban list (ban evasion)"},
    {"name": "vpn", "weight": 25, "reason": "IP 203.0.113.7 is on the vpn list"}
  ],
  "code": "K7M-4QX"
}
```

| `action` | What your service should do |
|---|---|
| `allow` | Let the user in |
| `flag` | Let the user in; admins may want to take a look |
| `block` | Refuse the connection |

Do not show `signals` to the user: they tell a banned user what to change.

If this is a banned user who came back, with strong evidence, `back` says who:

```json
"back": {
  "name": "Tom_2", "banned": ["Tom"],
  "old": {"ip": "203.0.113.7", "provider": "Home Net", "country": "Germany", "kind": ""},
  "new": {"ip": "198.51.100.20", "provider": "VPN Company", "country": "Netherlands", "kind": "VPN"},
  "banned_at": "2026-12-26T12:00:00Z", "banned_by": "Admin1", "reason": "cheating",
  "evidence": ["same account", "uses a VPN"]
}
```

In trial mode (`actions.trial` in the config) the action is never `block`. An answer that would
have been `block` is `flag` with `"trial": true`.

`code` is only there for `block`. Do show it to the user: they can give it to an admin
to appeal, and it says nothing about the reasons. The admin looks it up with
`trapcat appeal CODE` or in the admin window. It is missing if
`storage.keep_attempts_days` is 0, because Trapcat then remembers no attempts.

### Ready-made files

For PHP, Node.js, Python and nginx you need no code of your own: see [plugins/web](https://github.com/trapcat-net/trapcat/tree/main/plugins/web).

### Errors

Errors look like `{"error": "what went wrong"}`.

| Status | Meaning |
|---|---|
| 400 | The request is wrong; the message says which field |
| 401 | The token is missing or wrong |
| 404 | There is no such ban, attempt or trusted user |
| 409 | The user cannot be trusted, because they are banned themselves, or the ban must be lifted on the game server |
| 413 | The request is larger than 16 KiB |
| 500 | Trapcat could not judge the connection, for example because its database cannot be read, or could not save the ban; see its log |

### When Trapcat does not answer

Use a short timeout, such as one second, and call the API without blocking your
service's main loop. Then decide what a missing answer means. Treat a timeout, a
refused connection and every status other than 200 the same way:

1. **Check your own copy of the ban list** and refuse the user if their IP is in
   it. This keeps known IPs out during an outage. Fetch
   [`GET /v1/bans`](#get-v1bans) once a minute to keep the copy fresh.
2. **Otherwise let the user in.** This is the right default: a stopped agent
   should not lock everyone out. If you are under attack, or a wrong guess is
   expensive, refuse them instead, but make it a setting that you can switch off
   quickly.

The copy only knows IPs. Names, client IDs and VPN lists are not checked while
Trapcat is down, so also run [`trapcat watch`](#get-v1health) to hear about it.

## GET /v1/gate

For a web server or proxy that can ask about each request before it passes it on. It sends the IP of the
visitor in the header `X-Real-IP`, and the service as `?service=` if you protect more than one.

The answer is an empty 204 if the visitor may go on and 403 if not. `X-Trapcat-Action` has the
action and `X-Trapcat-Code` the appeal code. An answer is kept for 10 seconds or until a ban changes. Names and accounts are not
known here, so also check users when they log in.

## POST /v1/bans

Call this when an admin bans someone, so that Trapcat knows the person and not
only the IP.

```bash
curl -s http://127.0.0.1:8787/v1/bans \
  -H "Authorization: Bearer $TRAPCAT_TOKEN" \
  -d '{"ip": "203.0.113.7", "reason": "cheating", "duration_seconds": 604800, "identifiers": {"name": "Tom", "client_id": "a1b2c3"}}'
```

| Field | Required | Meaning |
|---|---|---|
| `ip` | yes | The user's IP address. `trapcat unban` uses it to lift the ban |
| `reason` | no | Shown to admins. Cut after 512 bytes |
| `banned_by` | no | The admin who bans, shown to other admins. Cut after 64 bytes |
| `duration_seconds` | no | How long the ban lasts. Leave it out to ban forever |
| `identifiers` | no | `name` and `client_id`, as in `/v1/connections` |

The answer has status 201:

```json
{"ip": "203.0.113.7", "range": "203.0.113.7", "expires": "2027-01-01T12:00:00Z", "ignored": []}
```

`range` is what the ban covers. For IPv6 that is the whole `/64` network, such as
`2001:db8:1:2::/64`, because one home connection gets all of it and can switch to
a new address at any time.

`expires` is `null` for a ban without an end. `ignored` lists identifiers that
could not be used, such as the client ID `unknown`; the ban is saved without
them.

To ban a user from the list of attempts, send `attempt_id` instead of `ip` and
`identifiers`. Trapcat then bans the IP, name and client ID of that attempt.

There is one ban per IP, or per IPv6 `/64`. Banning it again replaces the reason and
adds the new name and client ID. It never shortens a ban: the later end counts, for the
IP and for each name and client ID on its own, because several people can share an IP.
`expires` in the answer is the end of the ban on the IP. To shorten a ban, lift it first.

## GET /v1/attempts

Users who were flagged or blocked, newest first. `?limit=` sets how many, from
1 to 1000 (default 200). `?code=` returns only the attempt with this appeal code,
or status 404.

```json
{"attempts": [{
  "id": 12, "ip": "203.0.113.7", "service": "game-server", "name": "Tom",
  "action": "flag", "score": 60, "reasons": ["IP 203.0.113.7 is on the ban list"],
  "first": "2026-12-25T12:00:00Z", "last": "2026-12-25T12:05:00Z", "tries": 3, "code": "K7M-4QX"
}]}
```

The same user on the same IP and service is one attempt; `tries` counts them,
and `action`, `score` and `reasons` are those of the last try. `action` is `trial` for a user
who was only let in because of trial mode, and `back` is there as described above if it was a banned
user coming back. Client IDs are never returned.

## Trusted users

Users whom an admin vouches for. For them Trapcat answers `allow`, unless their own
client ID is banned.

`GET /v1/trusted` lists them. `client_id` says whether it is known. Until then the user
is recognized by the same name on the same IP.

```json
{"trusted": [{
  "id": 3, "ip": "203.0.113.7", "name": "Brother", "client_id": true,
  "note": "Tom's brother", "created": "2026-12-27T12:00:00Z"
}]}
```

`POST /v1/trusted` adds one and answers with status 204. Send `attempt_id` to trust the
user of an attempt, or `client_id` and optionally `name`. `note` is optional.

```json
{"attempt_id": 12, "note": "Tom's brother"}
```

`DELETE /v1/trusted/{id}` stops trusting a user and answers with status 204.

## GET /v1/bans

All active bans. `range` is what the ban covers: an IP, or a `/64` network for
IPv6. `client_ids` is how many client IDs are known. `same_user` lists other bans with
the same client ID: after lifting one, the user stays banned until those are lifted too.

```json
{"bans": [{
  "ip": "2001:db8:1:2::", "range": "2001:db8:1:2::/64", "reason": "cheating", "names": ["Tom"], "client_ids": 1,
  "same_user": ["203.0.113.7"], "banned_by": "Admin1", "server": false,
  "created": "2026-12-25T12:00:00Z", "expires": null
}]}
```

`server` is true for a ban that was made with the game server's own
[ban system](https://github.com/trapcat-net/trapcat/blob/main/docs/server-bans.md). An IP can have such a ban and one from Trapcat, so it can be in the list
twice. A `created` in 1970 means that the server does not say when.

With `"trial": true` next to `bans`, Trapcat is in trial mode, so do not refuse anybody
because of your copy.

To keep a copy, send the `ETag` header of the last answer back as
`If-None-Match`. If nothing changed, the answer is an empty 304. Check `expires`
yourself: a ban in your copy can end while Trapcat is down.

## DELETE /v1/bans/{ip}

Lifts the ban on an IP. For IPv6, any address in the banned network works. Answers with status 204, 404 if it is not banned, or 409 if the ban was made on the game server
itself.

## Simple API

For script languages that can send a form but no headers or JSON. These take a
normal form (`application/x-www-form-urlencoded`) with the token as the field
`token`, and answer in plain text. For servers scripted in Pawn there is a
[ready-made include](https://github.com/trapcat-net/trapcat/tree/main/plugins/pawn).

```console
$ curl -s http://127.0.0.1:8787/v1/simple/connection \
    -d "token=$TRAPCAT_TOKEN" -d ip=203.0.113.7 -d name=Tom -d client_id=1234
block 85 K7M-4QX
```

| Request | Fields besides `token` | Answer |
|---|---|---|
| `POST /v1/simple/connection` | `ip`, `service`, `name`, `client_id` | `allow`, `flag` or `block`, then the score, and for `block` the appeal code if there is one |
| `POST /v1/simple/ban` | `ip`, `reason`, `duration_seconds`, `name`, `client_id`, `banned_by` | `ok`, with status 201 |
| `POST /v1/simple/bans` | `version`, `offset`, `limit` (1 to 1000, default 50) | The ban list, in pages. Empty in trial mode |

The fields mean the same as above. Errors have the same status codes and look like
`error: what went wrong`. The token is only accepted in the body, because URLs end
up in logs.

While an admin's cooldown keeps a user out, `/v1/simple/connection` answers `block 100 wait 240`: the
last number is how many seconds are left. The JSON API has it as `wait_seconds`.

The ban list starts with its version and the `offset` of the next page, or 0 on the
last page. Then comes one ban per line, newest first: what it covers, and when it
ends as Unix time, or 0 for never.

```
41-1798300000000000000 50
203.0.113.7 0
2001:db8:1:2::/64 1798386400
```

Send the version along for the next pages. Status 409 means that the list changed
in between, so start again from `offset` 0. When you ask for the first page with the version
you already have, the answer is `same`.

### Commands for your own game script

`/tcban` and the [other commands](https://github.com/trapcat-net/trapcat/blob/main/COMMANDS.txt) need to
know who is on the server. The scripts for servers in Pawn and Lua and the plugin for Java servers do this already. For another
game, send `POST /v1/simple/sync` about once a second:

| Field | Meaning |
|---|---|
| `service` | As above |
| `session` | What the last answer started with; empty the first time |
| `players` | News since the last answer. One line per player who joined or changed: number, serial, IP, client ID and name, separated by tabs. Only the number for a player who left |

The serial is any number from 1 that differs between players who get the same number one after another.

The first line of the answer is the session. If it is not the one you sent, Trapcat ignored the news, so
send all players again. Each further line is a player to kick: number, serial and a message for them.
It is repeated until you report that they left. Without news for 15 seconds, the server counts as gone.

When a player types a command, send `POST /v1/simple/command` with `session`, `player` (the number),
`serial` and `command`. Add `admin=1` only if your server knows that this player is an admin; without it,
their client ID must be under `commands: admins:` in the config. Show the answer only to that player: it can
hold an IP address. Both answers use the Windows-1252 code page, or UTF-8 if you send `utf8=1`.

The panel `/tc` works with this request too, as text in the chat. To show it in windows of your game instead, send `POST /v1/simple/panel` with `session`, `player`, `serial` and `admin` as above, and:

| Field | Meaning |
|---|---|
| `dialog` | `0` opens the panel. Later, the number of the dialog that the player answered |
| `button` | `1` for the left button or a row of a list, `0` for the right button |
| `row` | Which row of a list, from 0. Otherwise `-1` |
| `input` | What the player typed |

The first line of the answer has the number of the next dialog and its kind: `0` text, `1` text with an
input, `2` list. Then follow the title, the left button and the right button, each on a line, and the text
or the rows. If the number is `0`, show no dialog; the second line, if there is one, is a message for the player.

## GET /v1/players

Lists who is on the game servers that send `/v1/simple/sync`.

```json
{"connected": true, "players": [{"ref": "#5.12@9f2c41d07a6be385", "id": 5, "server": "game-server", "name": "Tom",
  "ip": "203.0.113.7", "provider": "Home Net", "country": "Germany", "kind": "", "logged_in": true}]}
```

`connected` is false if no game server reports its players. `kind` is `VPN`, `Tor`, `datacenter` or empty.
Use `ref` in a command instead of the name to mean exactly this player: `tckick #5.12@9f2c41d07a6be385 spam`.

## POST /v1/commands

Carries out a command as the terminal in the admin window does.

```bash
curl -s http://127.0.0.1:8787/v1/commands \
  -H "Authorization: Bearer $TRAPCAT_TOKEN" -d '{"command": "tckick Tom spam"}'
```

```json
{"ok": true, "text": "Kicked Tom (player 5). Reason: spam"}
```

`ok` is false if nothing was done, and `text` says why.

## GET /v1/health

Returns `{"status":"ok"}` while the agent is running and can read its database,
and status 503 if it cannot. It needs no token, so monitoring can use it.

`trapcat watch` uses it: it checks every 10 seconds and posts to your Discord
webhook after three failed checks in a row, and again when Trapcat is back. Run
it next to the agent with `deploy/systemd/trapcat-watch.service`. It runs on the
same computer, so it cannot report that the whole computer is down.
