<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/trapcat-wordmark-dark.svg">
    <img src="assets/trapcat-wordmark-light.svg" alt="Trapcat" height="90">
  </picture>
</p>

<p align="center">
  <b>Stops banned users from coming back, even with a new IP or VPN.</b><br>
  Self-hosted ban-evasion protection for servers, communities, websites, cloud services and games.
</p>

<p align="center">
  <img alt="status" src="https://img.shields.io/badge/status-early%20development-orange">
  <img alt="version" src="https://img.shields.io/badge/version-v0.1%20%22Paw%22-2f6b45">
  <img alt="license" src="https://img.shields.io/badge/license-AGPL--3.0-blue">
</p>

> 🚧 **Work in progress.** The detection pipeline, risk scoring and ban management work today. VPN detection, packet capture and firewall blocking come next.

## Why Trapcat?

Most tools block an **IP address**. A banned user changes IP, turns on a VPN, and is back in a minute.

**Other tools block IPs. Trapcat recognizes the person behind them.** It combines network signals (TCP/IP fingerprint, ASN, VPN and datacenter ranges, latency) with service signals (names, client identifiers, behaviour) into one risk score, then flags or blocks.

- **Self-hosted:** one Go binary on your own server. No account, no cloud, player data stays with you.
- **Any service:** multiplayer game platforms and clients, websites, APIs, cloud services, SSH.
- **Network level:** blocks with nftables (eBPF/XDP planned) before traffic reaches your service.

## Quick start (development)

```bash
git clone git@github.com:trapcat-net/trapcat.git
cd trapcat
go mod tidy          # first time only: downloads dependencies, writes go.sum
make test
make build
./bin/trapcat check-config --config configs/trapcat.example.yaml
./bin/trapcat run --config configs/trapcat.example.yaml
```

The example config stores its database in `/var/lib/trapcat/`. For local testing, point `storage.path` at a folder you can write to.

## Commands

| Command | What it does |
|---|---|
| `trapcat run` | Start the agent |
| `trapcat check-config` | Validate a config file |
| `trapcat ban IP [--reason TEXT] [--for 7d]` | Ban an address, forever or for a while |
| `trapcat unban IP` | Lift a ban |
| `trapcat bans` | List active bans |
| `trapcat explain IP [--service NAME]` | Show the risk score and the reason behind it, without blocking |
| `trapcat version` | Print the version and build |

Every command takes `--config FILE` (default `/etc/trapcat/config.yaml`). Bans are stored in a local SQLite database at `storage.path`, so they survive restarts, and the running agent sees new bans immediately.

```console
$ trapcat ban 203.0.113.7 --reason "ban evasion"
banned 203.0.113.7, expires: never

$ trapcat explain 203.0.113.7
IP:        203.0.113.7
Service:   game-server (udp/40000)
Score:     60 / 100
Decision:  FLAG  (flag above 50, block above 80)

Signals:
  +60  banned_ip  IP 203.0.113.7 is on the ban list (ban evasion)
```

A ban-list match alone flags but never blocks: IPs are shared, so blocking needs more than one signal.

See [docs/architecture.md](docs/architecture.md) for how the pipeline works.

## Project layout

```
cmd/trapcat/        the trapcat binary (CLI entry point)
internal/agent/     the detection pipeline
internal/config/    config loading and validation
internal/event/     a connection attempt
internal/signals/   evidence collectors (ban list, more coming)
internal/score/     risk score and decisions
internal/store/     ban storage
internal/enforce/   blocking (log-only, nftables planned)
internal/notify/    admin notifications
internal/version/   version and build information
configs/            example configuration
deploy/systemd/     systemd service file
docs/               architecture and design notes
assets/             logo and wordmark
```

## Roadmap

- [x] Project skeleton: config, CLI, agent
- [x] Detection pipeline with risk score and reasons
- [x] Ban list in a local database (SQLite) with `ban` / `unban` / `bans`
- [x] `trapcat explain` to show why a user was flagged or blocked
- [ ] nftables blocking
- [ ] VPN / datacenter detection (ASN, public lists)
- [ ] TCP/IP fingerprinting
- [ ] Integration SDK for multiplayer game platforms
- [ ] eBPF/XDP blocking, Docker image, Helm chart

## Security

Found a vulnerability? Please report it privately, see [SECURITY.md](SECURITY.md).

## License

[AGPL-3.0](LICENSE)
