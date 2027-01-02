# Trapcat on Windows

Download `trapcat-setup_build-N_windows.exe` from the
[latest release](https://github.com/trapcat-net/trapcat/releases/latest) and open it. It installs
Trapcat, which then runs in the background, and the [admin window](https://github.com/trapcat-net/trapcat/blob/main/docs/gui.md).

![What do you protect?](https://github.com/trapcat-net/trapcat/raw/main/assets/setup.png)

The setup is not signed yet, so Windows may say that the publisher is unknown. You can compare
the file with `checksums.txt` from the release.
[SECURITY.md](https://github.com/trapcat-net/trapcat/blob/main/SECURITY.md#checking-a-download) shows how to check where it was built.

## What do you protect?

| Choice | What you get | What you still have to do |
|---|---|---|
| **Game server** | Everything: who is online, kick, cooldown, ban, commands in the game | Turn the script on in the config of the game server. For a server that is not scripted in Pawn or Lua and has no plugins in Java, use the [API](https://github.com/trapcat-net/trapcat/blob/main/docs/api.md) |
| **Website or app** | Bans by account, name and IP, for anything with user accounts | Let it ask Trapcat about each user: with the [ready-made files](https://github.com/trapcat-net/trapcat/tree/main/plugins/web) for PHP, Node.js, Python and nginx, or the [API](https://github.com/trapcat-net/trapcat/blob/main/docs/api.md) |
| **Cloud server** | A [decoy port](https://github.com/trapcat-net/trapcat/blob/main/docs/honeypot.md) that records who scans your server. A ban [blocks the IP](https://github.com/trapcat-net/trapcat/blob/main/docs/firewall.md) on the whole server | Put your own IP into the setup, so that you never lock yourself out. Ban whom you do not want |
| **Custom** | You choose the port and each part | |

You can change the choice later in the admin window, under **File → Settings**. It decides what the
window shows, and not who is flagged or blocked.

## What the setup does

- Puts the program into `C:\Program Files\Trapcat`.
- Writes the config, with a new token, into `C:\ProgramData\Trapcat`. The bans and the log
  `trapcat.log` are there too. Only you, administrators and Trapcat itself can read that folder.
- Adds the Windows service **Trapcat**. It starts with Windows and runs with few rights, as `LocalService`.
- Adds the scheduled task **Trapcat lists**, which downloads the VPN, datacenter and Tor lists every day.
- For a cloud server, adds the service **Trapcat Firewall**, which keeps the rules `Trapcat bans ...` in the
  Windows firewall. It runs as Windows itself, because `LocalService` may not change the firewall, and does nothing else.
- Opens the decoy port in the Windows firewall, if you chose one. No other port is opened.

After you change `config.yaml`, restart the services **Trapcat** and **Trapcat Firewall** in the Windows app *Services*.
After you turn `actions.firewall` on or off, run `trapcat service install` as administrator instead.

If you [read bans from a file](https://github.com/trapcat-net/trapcat/blob/main/docs/server-bans.md) of your game server,
let `LocalService` read that file: right-click it, then **Properties → Security**.

## Update and uninstall

To update, open the setup of the new build. Your bans and settings stay.

To uninstall, use **Settings → Apps** in Windows. It asks whether to delete your bans and settings too.

## Without questions

```
trapcat-setup_build-N_windows.exe /S /USE=game /PORT=40000 /SCRIPT="C:\my game server"
trapcat-setup_build-N_windows.exe /S /USE=server /DECOY=2222 /NEVER=203.0.113.5
```

`/USE` is `game`, `app` or `server`. `/NEVER` is your own IP, and `/FIREWALL=0` or `1` turns blocking on the firewall off or on. The exit code is 0 if everything worked.

## By hand

The zip file needs no setup. In a terminal that runs as administrator:

```
trapcat setup --use game --port 40000
trapcat lists update
trapcat service install
```

`trapcat service remove` takes the service away again. Protect `C:\ProgramData\Trapcat` yourself then:
the config in it holds the token.
