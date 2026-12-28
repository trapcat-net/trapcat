# Trapcat for servers scripted in Pawn

These scripts connect a multiplayer server scripted in Pawn to Trapcat. They ask
about every player who joins and kick those Trapcat blocks. They use the server's own
`HTTP()` function, so there is no plugin to install.

There are two ways. Use one of them, not both:

- **The ready-made filterscript.** Works next to any gamemode, with nothing to compile.
- **The include `trapcat.inc`,** if you would rather have it in your own script.

## The filterscript

1. Run Trapcat on the same machine and [turn on the API](https://github.com/trapcat-net/trapcat/blob/main/docs/api.md#turn-it-on).
2. Let Trapcat copy the script and its settings into your server's folder:

   ```
   trapcat install-script /home/gameserver
   ```

3. Add the script to the server's config, as that command tells you, and restart the server.

The server log then says `[trapcat] Connected`.

**One line is worth adding to your gamemode.** Without it, Trapcat knows only the IP and
name. Put it where a login or a new registration succeeded, with the number of the account in
your database:

```pawn
CallRemoteFunction("TrapcatLogin", "ii", playerid, accountid);
```

For your bans there is nothing to add: Trapcat can
[read them from your database or ban file](https://github.com/trapcat-net/trapcat/blob/main/docs/server-bans.md).
If that does not fit your server, call this in your ban command. The reason must not be
empty, 0 days is forever, and it also kicks:

```pawn
CallRemoteFunction("TrapcatBan", "isi", playerid, "cheating", 7);
```

**Panel and commands.** `/tc` opens a panel with who is online, which banned players came back, and all
bans. Pick a player to see their provider and country, or to kick or ban them. If your gamemode has a `/tc` of its own,
add for example `panel = /trapcat` to `scriptfiles/trapcat.ini`.

Server (RCON) admins, and the accounts under `commands: admins:` in the Trapcat
config, can use `/tc`, `/tcban`, `/tctban`, `/tckick`, `/tccd`, `/tcunban`, `/tcinfo` and `/tchelp` in the
game. If your gamemode has admin levels of its own, let it decide instead, after the login:

```pawn
if (IsMyAdmin(playerid)) CallRemoteFunction("TrapcatAdmin", "ii", playerid, 1);
```

Accounts in the config need `TrapcatLogin`. If a command does nothing, check that your gamemode
does not answer `/tc...` itself.

`filterscript/trapcat.pwn` is the source. To send players who appeal somewhere else, or to
change another setting, compile it yourself with your server's library.

## The include

1. Run Trapcat on the same machine and [turn on the API](https://github.com/trapcat-net/trapcat/blob/main/docs/api.md#turn-it-on).
2. Copy `trapcat.inc` to your compiler's `include` folder.
3. Create `trapcat.ini` in the server's `scriptfiles` folder:

   ```ini
   address = 127.0.0.1:8787
   token = the token from the Trapcat config
   service = game-server
   ```

   `service` is a name from `protect` in the Trapcat config. You can leave it out
   if there is only one. The token is a secret, so do not share this file.
4. Add four calls to your script, after the include of your server's library and
   its HTTP functions. [`example.pwn`](example.pwn) shows them in place.

| Call | Where |
|---|---|
| `Trapcat_Init()` | `OnGameModeInit` |
| `Trapcat_Check(playerid)` | `OnPlayerConnect` |
| `Trapcat_SetAccount(playerid, account)` | After a correct password or a new registration |
| `Trapcat_Ban(playerid, reason, days, admin)` | In your ban command. Also kicks; without `days` the ban is forever. `admin` is optional: the name of who bans |

For the commands and the panel `/tc`, add `if (Trapcat_Command(playerid, cmdtext)) return 1;` to
`OnPlayerCommandText`, and to `OnDialogResponse`:

```pawn
if (Trapcat_Dialog(playerid, dialogid, response, listitem, inputtext)) return 1;
```

The panel uses dialog number 28787. If your script has that one, define another as `TRAPCAT_DIALOG`. `Trapcat_SetAdmin(playerid, true)` lets a player use them until they leave.

The server log then says `[trapcat] Connected`. If it says `NOT RUNNING` or
`NOT WORKING`, the same line tells you why.

## Do not skip the account

Without `Trapcat_SetAccount` (or `TrapcatLogin`), Trapcat only knows the IP and name, and somebody who
changes both gets in. With it, a banned account is blocked from any IP, and a new
account made right after a ban is flagged.

- Send the account's number from your database, which never changes.
- Call it only after the login worked. Otherwise somebody could claim the account
  of another player.
- Do not send the player serial that the server offers. Several players can have
  the same one, so a ban would also block honest players.

## Your own reaction

Add this to tell admins in the game, or to change what happens. It also works in a gamemode
next to the filterscript, if you add `forward OnTrapcatResult(playerid, action, score);`:

```pawn
public OnTrapcatResult(playerid, action, score)
{
	// TRAPCAT_ALLOW, TRAPCAT_FLAG, TRAPCAT_BLOCK or TRAPCAT_NO_ANSWER
	return 0; // 1 = do not kick a blocked player
}
```

It runs for each check: when a player joins, and again after the login. Do not
tell players their score. It would help a banned one find out what to change.

## Appeals

A blocked player also sees a code, such as `K7M-4QX`. An admin can look it up with
`trapcat appeal K7M-4QX` or in the admin window, see why the player was blocked, and let
them in from then on. Say where to send it with a define before the include:

```pawn
#define TRAPCAT_APPEAL "Blocked by mistake? Post this code on our website:"
```

Set it to `""` to show no code.

## When Trapcat is down

- The include keeps a copy of the banned IPs, updated every 30 seconds, and
  kicks players on it, without a code and even if they are trusted. The copy is lost when the game server restarts.
- Everybody else gets in, and is checked as soon as Trapcat is back.
- Bans from `Trapcat_Ban` are kept, up to 16, and sent when Trapcat is back. They
  are lost if the game server restarts first.
- To let nobody in meanwhile, kick on `TRAPCAT_NO_ANSWER` in `OnTrapcatResult`.

## Good to know

- Players can be on the server for a moment before the answer arrives, usually
  a few milliseconds and at most 2 seconds.
- `HTTP()` sends the token without encryption. Keep Trapcat on the same machine,
  or in a private network.
- About once a second the script tells Trapcat who joined, logged in or left, so that commands
  find them. Trapcat keeps this only in memory.
- To change a setting, define it before the include, such as
  `#define TRAPCAT_MESSAGE "You are banned from this server."` The settings are at the
  top of `trapcat.inc`.
