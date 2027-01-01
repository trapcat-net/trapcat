# Security Policy

Trapcat is a security tool, so we take reports seriously.

## Reporting a vulnerability

**Please do not open a public issue.** Report it privately through GitHub:
**Security → Report a vulnerability** on this repository.

Include what you found, how to reproduce it, and which version you tested.
We aim to reply within 7 days.

## Supported versions

Only the newest build receives fixes, and only the newest build has downloads.
Please update when a new one comes out.

## Checking a download

Each release file has a proof that GitHub built it from the
code in this repository. With the [GitHub CLI](https://cli.github.com):

```sh
gh attestation verify trapcat-setup_build-N_windows.exe --repo trapcat-net/trapcat
```

`checksums.txt` in the release only shows that a download is complete and
unchanged. The proof also shows where the file comes from.
