# Trapcat honeypot

A honeypot is a **decoy port**. No real user ever connects to it, so anyone who
does is most likely scanning your server. Trapcat records them, remembers their
address as suspicious, and then holds their connection open and idle so that scanning you costs *them*
time.

This is the legal, defensive version of a trap: Trapcat **never** sends anything
to the attacker's machine and never runs code on it. It only watches, remembers,
and stalls.

## Turn it on

```yaml
honeypot:
  listen: "0.0.0.0:2222"   # a port that NOTHING real on your server uses
  ban: true                # count it against the address (default: true)
  ban_days: 7              # for how long (default: 7); 0 = forever
  banner: ""               # optional text sent first, to look like a real service
```

Restart the agent. Pick a port that looks tempting to an attacker (a spare SSH,
database or admin port) but that none of your real services use.

## What happens when someone connects

1. Trapcat records them under the service name `honeypot`, so they show up in
   `trapcat-gui` and `GET /v1/attempts`.
2. It remembers the address for `ban_days` (unless `ban: false`). When it then
   connects to one of your **real** services, that counts +20.
3. It holds the connection open and idle for a while (a *tarpit*), so the
   attacker's scanner waits instead of moving on quickly.

## It is not a ban

The settings are called `ban` for historical reasons, but since Build 13 a
honeypot hit is no ban. Alone it lets a user in without even a flag, also with
`detection.banned_ip_blocks: true`, and it is not in the ban list that your
services copy. It only supports other signals, such as a VPN or a banned name.

The reason is that connecting proves little about a person. Somebody who knows
your honeypot port could put a hidden link to it on a web page, and the browser
of every visitor would connect. If that banned them, an attacker could lock out
your honest users.

If you are sure about somebody in the list, ban them yourself. `trapcat unban IP`
also makes Trapcat forget a honeypot hit.

## Block them for some hours

With `actions.firewall` turned on, `block_hours: 24` blocks whoever connects on the whole computer, for 24 hours
after the last time. It is off unless you set it, for the reason above. See
[docs/firewall.md](https://github.com/trapcat-net/trapcat/blob/main/docs/firewall.md#block-whoever-touches-the-decoy-port).

## Safety

- **Point it at an unused port.** Anything that connects becomes suspicious, so
  never put it on a port a real client, health check or load balancer uses.
- **Localhost never counts.** Connections from `127.0.0.1`/`::1` are recorded, but
  not held against the address, so you can test from the same machine.
- **It never changes a ban.** Somebody who is already banned stays banned.
- **It is bounded.** At most a few hundred connections are held at once; beyond
  that, extra ones are closed immediately, so a
  flood cannot exhaust the server.
- Low ports (below 1024) need extra privileges to open; a high port like 2222 is
  easier and just as effective.
