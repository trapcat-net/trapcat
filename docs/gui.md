# Trapcat admin window

`trapcat-gui` is a small desktop program for admins. It shows who tried to get
in, why Trapcat noticed them, and who is banned. It also shows who is online. It can
ban, kick, trust users and look up appeal codes, and has a terminal for commands.

![The admin window](https://github.com/trapcat-net/trapcat/raw/main/assets/gui.png)

On Windows, the [setup](https://github.com/trapcat-net/trapcat/blob/main/docs/windows.md) installs it together with Trapcat.
It is also a separate download, because servers do not need it. It runs on Windows,
Linux and macOS, and talks to the running agent through the
[API](https://github.com/trapcat-net/trapcat/blob/main/docs/api.md), so the API
must be turned on (`api.listen` and `api.token` in the config).

## Connect

- **Open Trapcat on This Computer** reads the address and token from the config
  file. It uses `/etc/trapcat/config.yaml`, or `C:\ProgramData\Trapcat\config.yaml` on
  Windows, and asks for the file if it is not there. `trapcat-gui --config FILE` does the same.
- **Connect to Another Server** asks for the address and token. The token is
  not saved.

The API is plain HTTP. For a remote server, keep it on `127.0.0.1` and open an
SSH tunnel on your computer:

```bash
ssh -N -L 8787:127.0.0.1:8787 you@your-server
```

Then connect to `127.0.0.1:8787`.

## The window

- **Right click** on a user for a menu with what you can do with them.
- **Columns:** drag the line between two titles. Trapcat remembers the widths. To undo it, right-click the
  titles and choose **Reset Columns**.
- Hold the mouse over **Connected** at the bottom left to see the address of the server.
- If bans also [block on the firewall](https://github.com/trapcat-net/trapcat/blob/main/docs/firewall.md), the line at the
  bottom shows how many IPs it blocks. **Firewall NOT WORKING** means that bans do not block there; `trapcat firewall --show`
  on the server says why.

## Came Back

Banned players who came back, and how Trapcat knows. Select one to see the old and new IP
with internet provider and country, who banned them, and the evidence. Only strong evidence
puts somebody here; see [when Trapcat says that somebody is back](https://github.com/trapcat-net/trapcat/blob/main/docs/server-bans.md#when-trapcat-says-that-somebody-is-back).

**Let in (trial)** means that Trapcat would have blocked them, but `actions.trial` is on. The
line at the bottom of the window then says so too.

## Tried to Get In

Users who were flagged or blocked, newest first. Select one to see why.

- **Blocked:** Trapcat told your service to refuse the user.
- **Let in:** the user looked suspicious, but not enough to block.
- **Tries:** how often the same user came back from the same IP.

**Ban** bans the selected user with everything that is known: IP, name and
client ID. With nobody selected it asks for an IP.

**Trust** always lets the selected user in from now on, unless they are banned
themselves.

**Appeal Code** is for a user who says they were blocked by mistake. Enter the code
they were shown to see who they are and why they were blocked, and trust them
if you agree.

Users who look fine are never listed. Others are forgotten after 30 days; you
can change that with `storage.keep_attempts_days`.

## Online

Who is on the server now. Select a player, then:

- **Kick:** they can join again at once.
- **Cooldown:** kicks, and keeps their account and IP out for 5 minutes to 24 hours. This is not a ban.
- **Ban:** bans by account, name and IP, and kicks.
- **Info:** provider, country, VPN, and whether they are banned or trusted. Without a selection it asks for a
  player or an IP.

Purple rows are players with a VPN, Tor or datacenter address. Many honest players use one.

The tab needs Trapcat Build 16 or newer and, on the game server, the
[script](https://github.com/trapcat-net/trapcat/tree/main/plugins/pawn) of Build 15 or newer.

## Bans

All active bans. **Unban** lifts the selected one. Bans **from** the server were made with
your game server's [own ban system](https://github.com/trapcat-net/trapcat/blob/main/docs/server-bans.md), so lift them there. An IPv6 ban covers a whole
`/64` network, because one home connection gets all of it.

## Trusted

Users who always get in. **Untrust** makes Trapcat judge the selected one like
everybody else. Banning a user also ends their trust.

This tab stays empty with a Trapcat older than Build 13.

The lists refresh every 5 seconds, or press F5.

## Terminal

![The terminal in the admin window](https://github.com/trapcat-net/trapcat/raw/main/assets/terminal.png)

Type a command and press Enter. The Up key brings back earlier ones.

```
> tcplayers
> tcinfo Tom
> tctban Tom 7d cheating
```

`tchelp` lists all commands. They need the script of Build 15 or newer on your game server, because
it tells Trapcat who is online and kicks. [COMMANDS.txt](https://github.com/trapcat-net/trapcat/blob/main/COMMANDS.txt)
explains each one.

## Settings

**File → Settings** says what Trapcat protects: a game server, a website or app with accounts, or
a cloud server. **Online**, **Kick** and **Cooldown** are only shown for a game server. Who is
flagged or blocked does not change.

It works for Trapcat on this computer. On another server, run `trapcat setup --use app` there and restart Trapcat.

## Unsigned program

The program is not signed yet, so Windows and macOS may warn the first time you
open it. You can compare the download with `checksums.txt` from the release.
[SECURITY.md](https://github.com/trapcat-net/trapcat/blob/main/SECURITY.md#checking-a-download) shows how to check where it was built.
