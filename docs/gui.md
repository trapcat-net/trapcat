# Trapcat admin window

`trapcat-gui` is a small desktop program for admins. It shows who tried to get
in, why Trapcat noticed them, and who is banned. It can ban, unban, trust users and look up appeal codes.

It is a separate download, because servers do not need it. It runs on Windows,
Linux and macOS, and talks to the running agent through the
[API](https://github.com/trapcat-net/trapcat/blob/main/docs/api.md), so the API
must be turned on (`api.listen` and `api.token` in the config).

## Connect

- **Open Trapcat on This Computer** reads the address and token from the config
  file. It uses `/etc/trapcat/config.yaml` if it is there, and asks for the
  file otherwise. `trapcat-gui --config FILE` does the same.
- **Connect to Another Server** asks for the address and token. The token is
  not saved.

The API is plain HTTP. For a remote server, keep it on `127.0.0.1` and open an
SSH tunnel on your computer:

```bash
ssh -N -L 8787:127.0.0.1:8787 you@your-server
```

Then connect to `127.0.0.1:8787`.

## Tried to Get In

Users who were flagged or blocked, newest first. Select one to see why.

- **Blocked:** Trapcat told your service to refuse the user.
- **Let in:** the user looked suspicious, but not enough to block.
- **Tries:** how often the same user came back from the same IP.

**Ban** bans the selected user with everything that is known: IP, name and
client ID. With nobody selected it asks for an IP.

**Trust** always lets the selected user in from now on, unless they are banned
themselves.

**Appeal Code** is for a user who says they were blocked by mistake. Enter the code
they were shown to see who they are and why they were blocked, and trust them
if you agree.

Users who look fine are never listed. Others are forgotten after 30 days; you
can change that with `storage.keep_attempts_days`.

## Bans

All active bans. **Unban** lifts the selected one. An IPv6 ban covers a whole
`/64` network, because one home connection gets all of it.

## Trusted

Users who always get in. **Untrust** makes Trapcat judge the selected one like
everybody else. Banning a user also ends their trust.

This tab stays empty with a Trapcat older than Build 13.

The lists refresh every 10 seconds, or press F5.

## Unsigned program

The program is not signed yet, so Windows and macOS may warn the first time you
open it. You can compare the download with `checksums.txt` from the release.
