# Changelog

Each release is a numbered build. Codenames span many builds: **Paw**, then **Tom**.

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
