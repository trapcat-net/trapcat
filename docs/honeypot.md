# Trapcat honeypot

A honeypot is a **decoy port**. No real user ever connects to it, so anyone who
does is scanning or attacking your server. Trapcat records them, bans them, and
then holds their connection open and idle so that scanning you costs *them*
time.

This is the legal, defensive version of a trap: Trapcat **never** sends anything
to the attacker's machine and never runs code on it. It only watches, bans, and
stalls.

## Turn it on

```yaml
honeypot:
  listen: "0.0.0.0:2222"   # a port that NOTHING real on your server uses
  ban: true                # ban addresses that connect (default: true)
  ban_days: 0              # how long; 0 = forever
  banner: ""               # optional text sent first, to look like a real service
```

Restart the agent. Pick a port that looks tempting to an attacker (a spare SSH,
database or admin port) but that none of your real services use.

## What happens when someone connects

1. Trapcat records them under the service name `honeypot`, so they show up in
   `trapcat-gui` and `GET /v1/attempts`.
2. It bans the address (unless `ban: false`). When it then connects to one of
   your **real** services, the ban counts +60: enough to flag it, and to block it
   together with another signal such as a VPN. To block it on the ban alone, set
   `detection.banned_ip_blocks: true`.
3. It holds the connection open and idle for a while (a *tarpit*), so the
   attacker's scanner waits instead of moving on quickly.

## Safety

- **Point it at an unused port.** Anything that connects gets banned, so never
  put it on a port a real client, health check or load balancer uses.
- **Localhost is never banned.** Connections from `127.0.0.1`/`::1` are recorded
  but not banned, so you can test from the same machine without locking yourself
  out.
- **It never shortens a ban.** With `ban_days` set, somebody who is already
  banned for longer stays banned for longer.
- **Shared addresses.** One curious person in a school or cafe bans the address
  for everybody there. If you turn on `banned_ip_blocks`, consider a short
  `ban_days`, such as 1.
- **It is bounded.** At most a few hundred connections are held at once; beyond
  that, extra ones are still recorded and banned, then closed immediately, so a
  flood cannot exhaust the server.
- Low ports (below 1024) need extra privileges to open; a high port like 2222 is
  easier and just as effective.
