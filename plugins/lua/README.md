# Trapcat for FiveM and RedM

This script connects a FiveM or RedM server to Trapcat. It asks about every player **before** they get in,
and shows a banned one a message and an appeal code instead of the game. It runs only on the server.
Players download nothing.

Trapcat is an independent project. It is not affiliated with or endorsed by Cfx.re, Rockstar Games or Take-Two Interactive.

## Install

1. Run Trapcat on the same machine and [turn on the API](https://github.com/trapcat-net/trapcat/blob/main/docs/api.md#turn-it-on).
2. Let Trapcat copy the script into your server's data folder, the one with `resources` and `server.cfg` in it:

   ```
   trapcat install-script /home/fivem/server-data
   ```

3. Add this line to `server.cfg` and restart the server:

   ```
   exec trapcat.cfg
   ```

The console of the server then says `[trapcat] Connected.` If it says `NOT WORKING` or `NOT RUNNING`, the same
line tells you why.

By hand: copy `fxmanifest.lua` and `server.lua` into `resources/trapcat`, and put the settings below into `server.cfg`.

## Bans

- **txAdmin:** bans that you make there also count in Trapcat, so the player does not come back with a new IP or name.
  Two things to know: when you lift such a ban, lift it in Trapcat too (`tcunban NAME`), and somebody who was
  banned while not on the server must be banned in Trapcat as well, because their IP is not known.
- **Your own script:** call this in your ban command. Without days the ban is forever. It also kicks:

  ```lua
  exports.trapcat:ban(playerId, 'cheating', 7, GetPlayerName(source))
  ```

  It returns `false` if there is no such player.

## Commands

`/tc`, `/tcban`, `/tctban`, `/tckick`, `/tccd`, `/tcunban`, `/tcinfo` and `/tchelp` work in the chat, and all but `/tc` also
without the slash in the console of the server. [All commands](https://github.com/trapcat-net/trapcat/blob/main/COMMANDS.txt)

Who may use them:

- everybody with the right `command` in `server.cfg`, which `group.admin` usually has: `add_ace group.admin command allow`
- or only with one command: `add_ace group.moderator trapcat.tckick allow`. Write `trapcat.` here, not `command.`:
  the server gives `command.tckick` to every player by itself. `trapcat.tc` is the whole panel, also its bans
- the accounts under `commands: admins:` in the Trapcat config, written as `license:...`

**`/tc` opens a panel** in the chat: who is online, which banned players came back, and all bans. Answer with a
number: `/tc 1`, then for example `/tc 2` for the second player. `/tc back` goes back. Only you see it.

## Settings

In `trapcat.cfg`. Use `set` as here, never `setr` or `sets`: those would show the token to players.

| Setting | Default | Meaning |
|---|---|---|
| `trapcat_address` | `127.0.0.1:8787` | Where Trapcat is |
| `trapcat_token` | | The token from the Trapcat config |
| `trapcat_service` | | A name from `protect` in the Trapcat config. Can be left out if there is only one |
| `trapcat_identifier` | `license` | Which ID is the account: `license`, `license2`, `fivem`, `steam` or `discord` |
| `trapcat_message` | `You cannot join this server.` | What a banned player sees |
| `trapcat_appeal` | `To appeal, give an admin this code:` | Before the appeal code. `""` shows no code |
| `trapcat_strict` | `0` | `1` lets nobody in while Trapcat is down |
| `trapcat_txadmin` | `1` | `0` ignores bans from txAdmin |

```
set trapcat_message "You are banned. discord.gg/example"
```

`license` belongs to the player's copy of the game, and every player has one. Do not change `trapcat_identifier`
later: earlier bans have the old kind of ID and would then only match by IP and name.

## Your own reaction

```lua
AddEventHandler('trapcat:result', function(player, action, score)
    -- action is allow, flag or block. A player who is connecting has a number for that time only.
end)
```

Do not show players their score. It would help a banned one find out what to change.

## When Trapcat is down

- Banned IPs stay out: the script has a copy of the ban list, updated every 30 seconds and after each ban. It is lost when the server restarts.
- Everybody else gets in after at most 5 seconds, and is checked when Trapcat is back.
- New bans wait and are sent when Trapcat is back. They are lost if the server restarts first.

## Good to know

- If your server is behind a proxy, tell it which addresses the proxy has (`sv_proxyIPRanges`). Otherwise all players
  seem to have the IP of the proxy, and one ban would hit everybody.
- The token is sent without encryption. Keep Trapcat on the same machine or in a private network.
- About once a second the script tells Trapcat who is on the server, so that commands find them.
  Trapcat keeps this only in memory.
