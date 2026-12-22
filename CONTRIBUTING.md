# Contributing to Trapcat

Thanks for helping! Trapcat is in early development, so ideas and bug reports are very welcome.

## Getting started

1. Install Go 1.26 or newer.
2. Fork and clone the repo, then run `go mod tidy` once.
3. Make your change on a new branch.
4. Run `make fmt test` before you push.
5. Open a pull request that explains **what** changed and **why**.

## Guidelines

- Keep changes small and focused, one topic per pull request.
- Add or update tests for new behaviour.
- Never commit real player data, IPs, tokens or passwords.
- Security issues go through [SECURITY.md](SECURITY.md), not public issues.
