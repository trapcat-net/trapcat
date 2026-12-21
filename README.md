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

> 🚧 **Work in progress.** Build 1 ("Paw") is the foundation: config, CLI and the detection pipeline with risk scoring. Packet capture and firewall blocking come next.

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

## Commands

| Command | What it does |
|---|---|
| `trapcat run --config FILE` | Start the agent |
| `trapcat check-config --config FILE` | Validate a config file |
| `trapcat version` | Print the version |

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
- [x] Ban-list signal (in memory)
- [ ] Ban list in a local database (SQLite) with `ban` / `unban` commands
- [ ] nftables blocking
- [ ] VPN / datacenter detection (ASN, public lists)
- [ ] TCP/IP fingerprinting
- [ ] Integration SDK for multiplayer game platforms
- [ ] `trapcat explain` to show why a user was flagged or blocked
- [ ] eBPF/XDP blocking, Docker image, Helm chart

## Security

Found a vulnerability? Please report it privately, see [SECURITY.md](SECURITY.md).

## License

[AGPL-3.0](LICENSE)
