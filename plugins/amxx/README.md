# Trapcat for Counter-Strike 1.6 (AMX Mod X)

This plugin connects a Counter-Strike 1.6 server to Trapcat. It asks about every player as they connect, and kicks a banned one with a
message and an appeal code before they are in the game. It runs only on the server. Players download nothing.

It needs AMX Mod X 1.9 or newer, and nothing else: the module `sockets` comes with it. It was tested with 1.10. Other games
of the same engine should work too, but were not tested.

Trapcat is an independent project. It is not affiliated with or endorsed by Valve or the AMX Mod X team.

## Install

1. Run Trapcat on the same machine and [turn on the API](https://github.com/trapcat-net/trapcat/blob/main/docs/api.md#turn-it-on).
2. Let Trapcat copy the plugin into your server's folder, the one with `cstrike` in it:

   ```
   trapcat install-script /home/hlds/server
   ```

3. Restart the server.

The log of AMX Mod X, in `addons/amxmodx/logs`, then says `[trapcat.amxx] Connected.` If it says `NOT WORKING` or
`NOT RUNNING`, the same line tells you why.

By hand, in `cstrike/addons/amxmodx`: copy `trapcat.amxx` into `plugins`, add a line `trapcat.amxx` to `configs/plugins.ini`, and
put the settings below into `configs/trapcat.ini`.

## Servers that let in players without Steam

On a server where everybody needs Steam, the SteamID belongs to one account, and Trapcat recognizes a banned player by it on any
IP and with any name.

Add-ons such as dproto and Reunion also let in others. Their ID is made up, or is what the player's program says it is. The
plugin then does **not** use IDs. Trapcat works only with the IP, the name and signs such as a VPN, which is much weaker: a banned
player with a new IP **and** a new name is not recognized.

The plugin notices most such add-ons by itself and says so in the log. To be sure, set `accounts = 0`.

## Bans

- **`amx_ban`, `amx_banip`, `amx_addban` and the ban menu** also count in Trapcat, within a second. Trapcat reads them from the log
  of AMX Mod X, so `amxx_logging` must be `1` (the default) or `3`.
- When you lift such a ban, lift it in Trapcat too: `tcunban NAME`.
- Somebody who was banned by SteamID while not on the server must be banned in Trapcat as well, because their IP is not known.
- **A plugin with its own database of bans:** Trapcat can read them, see
  [Bans made on your game server](https://github.com/trapcat-net/trapcat/blob/main/docs/server-bans.md).
- **Your own plugin:** include `trapcat.inc` and call this in your ban command. `0` days is forever. It also kicks:

  ```pawn
  trapcat_ban(id, "cheating", 7, "Admin1");
  ```

## Commands

`tcban`, `tctban`, `tckick`, `tccd`, `tcunban`, `tcinfo` and `tchelp` work in the console of the game and of the server, and in the chat with a
slash: `/tcban`. [All commands](https://github.com/trapcat-net/trapcat/blob/main/COMMANDS.txt)

Who may use them:

- admins with the flag `d` (ban). For `tckick`, `tccd` and `tchelp` the flag `c` (kick) is enough
- the SteamIDs under `commands: admins:` in the Trapcat config, if the plugin uses IDs

Players are found by name or by number: `tckick Tom` or `tckick 5`. The panel `/tc` is not in this plugin.

## Settings

In `addons/amxmodx/configs/trapcat.ini`. They are read when the map changes.

| Setting | Default | Meaning |
|---|---|---|
| `address` | | Where Trapcat is: an IP and a port, like `127.0.0.1:8787` |
| `token` | | The token from the Trapcat config |
| `service` | | A name from `protect` in the Trapcat config. Can be left out if there is only one |
| `message` | `You cannot join this server.` | What a banned player sees |
| `appeal` | `To appeal, give an admin this code:` | Before the appeal code. Empty shows no code |
| `accounts` | `auto` | `1` always uses SteamIDs, `0` never |

## When Trapcat is down

- Banned IPs stay out: the plugin has a copy of the ban list, updated every 10 seconds. After a change of the map it is empty
  until Trapcat answers again.
- Everybody else gets in, and is checked when Trapcat is back.
- New bans wait, also over a change of the map, and are sent when Trapcat is back.

## Good to know

- The token is sent without encryption. Keep Trapcat on the same machine or in a private network.
- About once a second the plugin tells Trapcat who is on the server, so that commands find them. Trapcat keeps this
  only in memory.
- To compile it yourself: `amxxpc trapcat.sma`
