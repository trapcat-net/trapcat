# Changelog

Each release is a numbered build. Codenames span many builds: **Paw**, then **Tom**.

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
