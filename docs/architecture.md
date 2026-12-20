# Trapcat architecture

Trapcat is one self-hosted Go binary that sits next to the services it protects.

```
users ──► [ trapcat agent ] ──► your service (game server, website, API, SSH)
               │
               ├─ collects signals   network: IP, ASN, VPN/datacenter, TCP/IP fingerprint, latency
               │                     service: names, client IDs, behaviour
               ├─ risk score 0-100   flag_above → notify admins, block_above → block
               └─ enforcement        nftables today, eBPF/XDP later
```

## Principles

- **Self-hosted.** Data never leaves the server it protects.
- **Privacy first.** Store hashed fingerprints, keep data for a limited time, never collect hardware serials or scan user devices.
- **Never block on IP alone.** Shared IPs (CGNAT, mobile networks) are common, so decisions combine several signals and every block can be explained and appealed.

## Code layout

- `cmd/trapcat`: CLI entry point
- `internal/config`: configuration
- `internal/version`: build info

Planned packages: `internal/store` (SQLite), `internal/capture` (packet capture), `internal/fingerprint`, `internal/score`, `internal/firewall`.
