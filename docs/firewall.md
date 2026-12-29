# Blocking on the firewall

Trapcat can block banned IPs on the **whole computer**: SSH, websites, game servers, everything. A ban
blocks, and an unban opens again a second later, wherever you do it: in the admin window, in a terminal,
in the game or through the API.

This is mostly for a cloud server, where no program asks Trapcat who may get in. For a game server or an
app you do not need it, because there Trapcat keeps out the *person* and not only the IP. An IP can belong
to a whole family, a school or a mobile network, and on the firewall a ban keeps all of them out.

## Turn it on

`trapcat setup --use server` and the setup for Windows (**Cloud server**) turn it on for you. Otherwise,
in the config:

```yaml
actions:
  firewall: nftables          # on Windows: windows
  never_block: [203.0.113.5]  # your own IP
```

**On Linux** it needs the package `nftables`. Then, as root:

```bash
cp deploy/systemd/trapcat-firewall.service /etc/systemd/system/
systemctl enable --now trapcat-firewall
systemctl restart trapcat
```

**On Windows**, in a terminal that runs as administrator:

```
trapcat service install
```

See what is blocked, and what is banned but stays open, and why:

```console
$ trapcat firewall --show
Blocked on the firewall:
  203.0.113.7         until 2027-01-05 14:00 UTC
  2001:db8:1:2::/64   forever
Banned, but open on the firewall:
  198.51.100.9        it is in actions.never_block
```

The admin window shows **Firewall blocks 2 IPs** at the bottom, or **Firewall NOT WORKING**.

## Never lock yourself out

These are never blocked, even if you ban them:

- what is in `actions.never_block`: IPs, or networks such as `203.0.113.0/24`. **Put your own IP there.**
- on Linux, every address that somebody is or was logged in from, for example with SSH, since the firewall
  program started. Trying passwords is not enough for that
- the IPs of trusted users
- this computer itself, and local addresses such as `192.168.1.5`

If your IP at home changes from time to time, that list cannot know the new one. Banning is still your own
decision, so look twice at an IP before you ban it.

If something went wrong and you still get in, for example through the console of your hoster, stop the
service: `systemctl stop trapcat-firewall`, or **Trapcat Firewall** in the Windows app *Services*. That opens everything.

## Block whoever touches the decoy port

Off unless you turn it on:

```yaml
honeypot:
  listen: "0.0.0.0:2222"
  block_hours: 24      # 1 to 720; 0 is off
```

Whoever connects to the [decoy port](https://github.com/trapcat-net/trapcat/blob/main/docs/honeypot.md) is then
blocked for 24 hours after the last time. It always ends by itself. `trapcat unban IP` ends it earlier.

Think about it first: somebody who knows your decoy port could put a hidden link to it on a web page, and
your honest visitors would be blocked for that time. For a server that only you use, that does not matter.
For a website or a game server, leave it off.

## How it works

`trapcat firewall` is a program of its own next to the agent. It only reads the ban list, and it is the only
part that may change the firewall. The agent, which talks to the network, keeps running without that right.

- **Linux:** it has its own table `inet trapcat` in nftables and touches no other rule. Blocks also count for
  the ports of containers. The kernel itself ends each block on time.
- **Windows:** it keeps rules named `Trapcat bans 1`, `Trapcat bans 2` and so on in the Windows firewall. The
  firewall must be turned on in Windows.
- When it stops, it opens everything again. If it is killed, Linux still ends the blocks that have an end.
  Windows keeps all of them until it starts again, which happens by itself after a few seconds.
- In trial mode it blocks nobody.
- If another program empties the firewall, Trapcat puts its blocks back within 10 seconds.

Behind a proxy or load balancer, such as a CDN, the firewall only sees the address of the proxy, so a ban
of a visitor's IP does not block there.
