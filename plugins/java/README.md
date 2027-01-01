# Trapcat for Minecraft (Java Edition)

This plugin connects a Minecraft server to Trapcat. It asks about every player **before** they get in, and shows a
banned one a message and an appeal code instead of the world. It runs only on the server. Players download nothing.

It is made for servers that load Bukkit plugins, such as Paper, Spigot and Purpur, from version 1.8.8 on. It was tested with Paper 26.3. It does not run on
Folia, or on servers with only Forge, NeoForge or Fabric.

Trapcat is an independent project. It is not an official Minecraft product, and not approved by or associated with Mojang
or Microsoft. It is also not affiliated with PaperMC or SpigotMC.

## Install

1. Run Trapcat on the same machine and [turn on the API](https://github.com/trapcat-net/trapcat/blob/main/docs/api.md#turn-it-on).
2. Let Trapcat copy the plugin into your server's folder, the one with `server.properties` and `plugins` in it:

   ```
   trapcat install-script /home/minecraft/server
   ```

3. Restart the server.

The console of the server then says `[Trapcat] Connected.` If it says `NOT WORKING` or `NOT RUNNING`, the same line tells
you why.

By hand: copy `trapcat.jar` into `plugins`, restart, write the token into `plugins/Trapcat/config.yml`, and restart again.

## Bans

- **`/ban`, `/tempban` and `/ban-ip`:** bans in the server's own ban list also count in Trapcat, within some seconds. That is the
  list of `/ban` in the game, which several admin plugins use too. A player who was banned earlier, or while offline,
  counts as soon as they try to join again, because then their IP is known.
- **When you lift such a ban**, lift it in Trapcat too: `tcunban NAME`. The console of the server reminds you.
- **A plugin with its own database of bans:** Trapcat can read them, see
  [Bans made on your game server](https://github.com/trapcat-net/trapcat/blob/main/docs/server-bans.md). The account is the UUID with dashes.
- **Your own plugin:** call this in your ban command, on the main thread. `0` days is forever. It also kicks:

  ```java
  ((net.trapcat.Trapcat) Bukkit.getPluginManager().getPlugin("Trapcat")).ban("Tom", "cheating", 7, "Admin1");
  ```

  It returns `false` if this player was not on the server since it started. Add `softdepend: [Trapcat]` to your `plugin.yml`.

## Servers that do not check accounts

With `online-mode=true`, or behind a proxy that checks accounts, every player has a UUID that nobody else can use. Trapcat
recognizes a banned account by it on any IP and with any name.

With `online-mode=false` and no such proxy, the UUID is made from the name, and anybody can type the name of somebody else. The plugin
then does not send it. Trapcat works only with the IP, the name and signs such as a VPN, which is much weaker: a banned player with a
new IP **and** a new name is not recognized.

## Commands

`/tcban`, `/tctban`, `/tckick`, `/tccd`, `/tcunban`, `/tcinfo` and `/tchelp` work in the chat, and without the slash in the
console of the server. [All commands](https://github.com/trapcat-net/trapcat/blob/main/COMMANDS.txt)

Who may use them:

- operators, and everybody with the permission `trapcat.command`
- or only with one command: `trapcat.command.tckick`
- the accounts under `commands: admins:` in the Trapcat config, written as the UUID with dashes

**`/tc` opens a panel** in the chat: who is online, which banned players came back, and all bans. Answer with a
number: `/tc 1`, then for example `/tc 2` for the second player. `/tc back` goes back. Only you see it.

## Settings

In `plugins/Trapcat/config.yml`. Restart the server after a change.

| Setting | Default | Meaning |
|---|---|---|
| `address` | `127.0.0.1:8787` | Where Trapcat is |
| `token` | | The token from the Trapcat config |
| `service` | | A name from `protect` in the Trapcat config. Can be left out if there is only one |
| `message` | `You cannot join this server.` | What a banned player sees. `&c` and the like are colors |
| `appeal` | `To appeal, give an admin this code:` | Before the appeal code. `""` shows no code |
| `strict` | `false` | `true` lets nobody in while Trapcat is down |
| `follow-bans` | `true` | `false` ignores bans made with `/ban` and `/ban-ip` |

## When Trapcat is down

- Banned IPs stay out: the plugin has a copy of the ban list, updated every 10 seconds. It is lost when the server restarts.
- Everybody else gets in after some seconds at most, and is checked when Trapcat is back.
- New bans wait and are sent when Trapcat is back. They are lost if the server restarts first.

## Good to know

- **Behind a proxy** such as Velocity or BungeeCord, install the plugin on the game servers, not on the proxy, and turn on the forwarding of
  player information. Otherwise all players seem to have the IP of the proxy, and one ban would hit everybody.
- The token is sent without encryption. Keep Trapcat on the same machine or in a private network.
- About once a second the plugin tells Trapcat who is on the server, so that commands find them. Trapcat keeps this
  only in memory.

## Compile it yourself

`make java` makes `trapcat.jar` from `src`. It needs JDK 17 and nothing else: `test/org` has a small stand-in for the server.
