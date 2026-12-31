# Security Policy

Trapcat is a security tool, so we take reports seriously.

## Reporting a vulnerability

**Please do not open a public issue.** Report it privately through GitHub:
**Security → Report a vulnerability** on this repository.

Include what you found, how to reproduce it, and which version you tested.
We aim to reply within 7 days.

## Supported versions

Trapcat is in early development. Only the latest `main` branch receives fixes.

## Checking a download

From Build 20 on, each release file has a proof that GitHub built it from the
code in this repository. With the [GitHub CLI](https://cli.github.com):

```sh
gh attestation verify trapcat-setup_build-20_windows.exe --repo trapcat-net/trapcat
```

`checksums.txt` in the release only shows that a download is complete and
unchanged. The proof also shows where the file comes from.
