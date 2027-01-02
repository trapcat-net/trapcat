# Backup, and moving to another server

```
trapcat backup trapcat-copy.db
```

This copies all bans, trusted users, appeal codes and attempts to a new file. Trapcat can keep running. An
existing file is never replaced, so use a new name each time, for example with the date:

```bash
trapcat backup "/root/trapcat-$(date +%F).db"
```

The copy holds IPs and names of your users. Only the user who made it can read it. Keep it as safe as the
database, and delete old ones.

Settings are in another file, `config.yaml`. Copy it too. It holds the API token.

## Put a copy back

Do this on the same server, or on a new one after you installed Trapcat there. It must be the same build or
a newer one. **The bans that are there now are replaced.**

Linux, as root:

```bash
systemctl stop trapcat
rm -f /var/lib/trapcat/trapcat.db-wal /var/lib/trapcat/trapcat.db-shm
install -m 600 trapcat-copy.db /var/lib/trapcat/trapcat.db
systemctl start trapcat
trapcat bans
```

If you use `trapcat-firewall`, stop and start it as well.

Windows, in a terminal that runs as administrator:

```
trapcat service stop
del C:\ProgramData\Trapcat\trapcat.db-wal C:\ProgramData\Trapcat\trapcat.db-shm
copy /y trapcat-copy.db C:\ProgramData\Trapcat\trapcat.db
trapcat service install
trapcat bans
```

The files ending in `-wal` and `-shm` belong to the old database. If they stay, they can damage the copy.

## In a container

```bash
docker compose exec trapcat trapcat backup /data/copy.db
docker compose cp trapcat:/data/copy.db .
docker compose exec trapcat rm /data/copy.db
```

and to put it back:

```bash
docker compose stop trapcat
docker compose run --rm -T trapcat sh -c 'rm -f /data/trapcat.db-wal /data/trapcat.db-shm; cat > /data/trapcat.db' < copy.db
docker compose start trapcat
```
