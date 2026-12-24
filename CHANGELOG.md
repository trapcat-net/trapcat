# Changelog

Each release is a numbered build. Codenames span many builds: **Paw**, then **Tom**.

## Build 5 · v0.1.4 · Paw

### Features

- Trapcat recognizes a banned user on a new IP or VPN by client ID (+90, blocks on its own) or name (same +35, similar +25)
- Name matching sees through case, accents, look-alike letters, number tricks (`T0m`), added numbers (`Tom_99`) and small typos in longer names
- `trapcat ban` and `trapcat explain` take `--name` and `--client-id`
- `POST /v1/bans`: your service can ban a user with IP, name and client ID in one call
- `trapcat bans` shows names and the number of client IDs

### Privacy

- Client IDs are stored only as hashes. Names are stored as text, because similar names cannot be found from a hash
- Lifting a ban deletes its names and client IDs; those of expired bans are deleted when the next ban is added

### Notes

- A name match alone never flags or blocks: honest people share names
- Placeholder client IDs such as `unknown` or all zeros are ignored, so one ban cannot block everyone without an ID
- `detection.similar_names: false` turns off similar names; the same name still counts
- The database is upgraded on first start. Build 4 and older cannot open it afterwards, so back up `storage.path` first if you may want to go back

## Build 4 · v0.1.3 · Paw

### Features

- Local HTTP API: your service calls `POST /v1/connections` when someone connects and gets allow, flag or block with the reasons
- The running agent now judges real connections. Your service can refuse blocked users itself, without a firewall integration
- `GET /v1/health` for monitoring
- New config section `api` with `listen` and `token`. The API is off by default, and always requires a token when it is on
- API guide in `docs/api.md`

### Notes

- Names and client IDs can be sent already, but do not change the score yet
- `trapcat run` warns when the API is off, because it then has no connections to judge

## Build 3 · v0.1.2 · Paw

### Features

- VPN, datacenter and Tor detection from public lists (X4BNet/lists_vpn, Tor Project)
- `trapcat lists` shows each list, its weight and when it was updated
- `trapcat lists update` downloads the lists over https, validates them and keeps the old version if anything fails
- The running agent reloads changed lists within a minute, without a restart
- Weights per list (`vpn` +25, `datacenter` +20, `tor` +30), and your own lists in the config
- systemd timer `trapcat-lists.timer` refreshes the lists daily

### Notes

- A list match alone never flags or blocks. A banned IP that comes back on a VPN is blocked (60 + 25 = 85).
- `trapcat explain` shows list matches with their weight

## Build 2 · v0.1.1 · Paw

### Features

- Bans are stored in a local SQLite database (`storage.path`) and survive restarts
- `trapcat ban IP [--reason TEXT] [--for DURATION]`: durations like `30m`, `12h` or `7d`
- `trapcat unban IP` and `trapcat bans`
- `trapcat explain IP`: shows the score, the decision and every signal with its reason, without blocking
- The running agent sees bans added from the command line immediately
- Flags can come before or after the IP address

### Changes

- Requires Go 1.26 to build from source
- Database schema migrations run automatically on start; a database from a newer build is refused instead of damaged

## Build 1 · v0.1.0 · Paw

### Features

- `trapcat` CLI with `run`, `check-config` and `version`
- YAML configuration with defaults and validation
- Detection pipeline: event → collectors → scorer → enforcer + notifier
- Risk scoring 0-100 with flag and block thresholds, and a reason for every signal
- Ban-list collector: a banned IP alone flags but never blocks (IPs are shared)
- In-memory ban store with expiring bans
- Log-only enforcer (`actions.firewall: none`) for safe testing
- `trapcat version` shows the build number and codename
- Example config and systemd service

### Project

- CI: formatting, vet, tests with the race detector, golangci-lint, CodeQL
- Dependabot for Go modules and GitHub Actions
