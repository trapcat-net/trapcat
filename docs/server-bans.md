# Bans made on your game server

Your game server has its own `/ban` command and keeps the bans in its own way. Trapcat
can read them, so you do not have to ban anybody twice. When a banned player comes back
with a new name or IP, Trapcat recognizes them.

- Trapcat only **reads**. It never changes the server's database or files.
- A ban you lift on the server is lifted in Trapcat too, within seconds.
- Bans you made in Trapcat stay separate. The list shows where each ban comes from.
- If you take `server_bans` out of the config, Trapcat forgets the bans it read from the server.
- If the database or file cannot be read, the last copy stays in force.

Test your settings at any time. This changes nothing:

```console
$ trapcat server-bans
2 active ban(s) in mysql 127.0.0.1:3306/game, 1 with an account

The newest:
IP            NAME  ACCOUNT  BANNED                BY      EXPIRES  REASON
203.0.113.7   Tom   known    2026-12-26 15:30 UTC  Admin1  never    cheating
198.51.100.4  Eve   -        2026-12-20 18:02 UTC  Admin2  never    spam
```

## From a MySQL or MariaDB database

1. Create a login that can only read the tables with the bans and the accounts:

   ```sql
   CREATE USER 'trapcat'@'127.0.0.1' IDENTIFIED BY 'a long password';
   GRANT SELECT ON game.bans TO 'trapcat'@'127.0.0.1';
   GRANT SELECT ON game.players TO 'trapcat'@'127.0.0.1';
   ```

2. Tell Trapcat how to find the bans. Every server names its tables differently, so you
   write the query, and use `AS` to say what each column is:

   ```yaml
   server_bans:
     mysql:
       address: 127.0.0.1:3306
       user: trapcat
       password: "a long password"
       database: game
       query: |
         SELECT b.ip AS ip, b.name AS name, p.id AS account,
                b.reason AS reason, b.admin AS banned_by,
                b.banned_at AS banned_at, b.expires AS expires
         FROM bans b LEFT JOIN players p ON p.name = b.name
   ```

| Column | Meaning |
|---|---|
| `ip` | Required. Bans without a full IP address are skipped |
| `name` | The banned player's name |
| `account` | The number of their account, the same one your server sends after the login. **The most important column:** with it, a banned account is recognized on any IP |
| `reason`, `banned_by` | Shown to admins |
| `banned_at` | When: Unix time or a date |
| `expires` | When the ban ends: Unix time or a date. 0, empty or a negative number means never |

Good to know:

- The query must return all bans, not only new ones. A ban that is missing counts as lifted.
- Leave out what is not a ban from the whole server with `WHERE`, for example bans from
  one minigame: `WHERE b.minigame = ''`.
- If the ban has no IP, take the last one of the account: `COALESCE(NULLIF(b.ip, ''), p.ip) AS ip`.
- Dates are read in the time zone of the computer that runs Trapcat. `UNIX_TIMESTAMP(b.banned_at)`
  avoids any doubt.
- The query runs every 5 seconds. Change that with `every_seconds`.
- The connection is not encrypted. Keep the database on the same machine or in a private network.
- The password is in the config, so only the user that runs Trapcat should be able to read that file.

## From the server's ban file

Servers scripted in Pawn that use the built-in ban function keep the bans in a file in
their folder: `bans.json`, or an older one that ends in `.ban`. Trapcat understands both:

```yaml
server_bans:
  file: /home/gameserver/bans.json
```

The user that runs Trapcat must be able to read the file. If you installed the systemd service
before Build 14, also change `ProtectHome=true` to `ProtectHome=read-only` in it for a file
below `/home`.

These files have no accounts, only IP and name. Banned ranges such as `203.0.113.*` are skipped.

## From your own ban command

If the bans are kept in some other way, send each one from the script with
[`Trapcat_Ban` or `TrapcatBan`](https://github.com/trapcat-net/trapcat/tree/main/plugins/pawn),
from a plugin with
[`ban`](https://github.com/trapcat-net/trapcat/tree/main/plugins/java#bans), or with [`POST /v1/bans`](https://github.com/trapcat-net/trapcat/blob/main/docs/api.md#post-v1bans).

## When Trapcat says that somebody is back

```
BANNED PLAYER IS BACK: Tom_2 is Tom
Old IP: 203.0.113.7  Home Net, Germany
New IP: 198.51.100.20  VPN Company, Netherlands (VPN)
Banned: yesterday by Admin1, reason: cheating
Evidence: same account, uses a VPN
```

You see this in the admin window under **Came Back**, on Discord, with `trapcat back`, and
in the log. Only strong evidence counts: the same account, or several clues that together
are worth more than 80 points, for example the same IP with a similar name. Somebody who only shares an
IP or uses a VPN is not called a banned player. They are in the list of those who tried to
get in, like before.

The country is where the internet provider's address is **registered**. It can differ from
where the player is, and is never used as evidence.
