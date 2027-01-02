# Trapcat in a container

For apps that run in Docker, on a cloud server or at home. The container has Trapcat and nothing else, runs
without root, and downloads the VPN lists once a day by itself.

1. Put the service `trapcat` and the volume from
   [compose.yaml](https://github.com/trapcat-net/trapcat/blob/main/deploy/docker/compose.yaml) into the compose file of your app, and start it:

   ```bash
   docker compose up -d
   ```

   The first start writes a config with a new token into the volume.

2. Read the token, and give it to your app as a secret:

   ```bash
   docker compose exec trapcat grep token: /data/config.yaml
   ```

3. Your app reaches Trapcat at `trapcat:8787`. For nginx, PHP, Node.js and Python there are
   [ready-made files](https://github.com/trapcat-net/trapcat/tree/main/plugins/web), for everything else the [API](https://github.com/trapcat-net/trapcat/blob/main/docs/api.md).

Commands work as everywhere:

```bash
docker compose exec trapcat trapcat bans
docker compose exec trapcat trapcat ban 203.0.113.7 --name Tom --reason spam
```

## Good to know

- **Do not publish port 8787.** Docker opens published ports to the whole internet, also past `ufw`. If you need the port
  for the [admin window](https://github.com/trapcat-net/trapcat/blob/main/docs/gui.md), publish it only to the server itself (`"127.0.0.1:8787:8787"`) and use an SSH tunnel.
- **Send the visitor's IP.** Inside Docker everybody seems to come from an address such as `172.18.0.1`. Trapcat writes a
  warning in its log when it gets such an IP. See [behind a proxy](https://github.com/trapcat-net/trapcat/blob/main/docs/api.md#post-v1connections).
- To change settings, edit `/data/config.yaml` and restart the container: `docker compose exec trapcat vi /data/config.yaml`.
- Bans, lists and settings are in the volume `trapcat`. [Back it up](https://github.com/trapcat-net/trapcat/blob/main/docs/backup.md), and do not delete it with `docker compose down -v`.
- [Blocking on the firewall](https://github.com/trapcat-net/trapcat/blob/main/docs/firewall.md) does not work from a container. Install Trapcat on the server itself for that.
