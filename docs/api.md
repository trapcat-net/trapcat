# Trapcat API

A small HTTP API on your own server. Your service asks Trapcat about every
user who connects, and gets back **allow**, **flag** or **block** with the
reasons. Your service then refuses the connection if the answer is `block`,
so this works on any system, without a firewall integration.

## Turn it on

The API is off by default. Create a token:

```bash
openssl rand -hex 32
```

Put it in the config and restart the agent:

```yaml
api:
  listen: 127.0.0.1:8787
  token: "paste the token here"
```

The token is a secret. Make sure only the user that runs Trapcat can read
the config file (`chmod 600 /etc/trapcat/config.yaml`), and never send the
token to clients.

Keep `listen` on `127.0.0.1` when your service runs on the same machine. The
API is plain HTTP: if it must be reachable from another machine, use a
private network or a TLS proxy, and restrict access with a firewall.

## POST /v1/connections

Call this once when a user connects.

```bash
curl -s http://127.0.0.1:8787/v1/connections \
  -H "Authorization: Bearer $TRAPCAT_TOKEN" \
  -d '{"ip": "203.0.113.7", "service": "game-server", "identifiers": {"name": "Tom", "client_id": "a1b2c3"}}'
```

| Field | Required | Meaning |
|---|---|---|
| `ip` | yes | The user's IPv4 or IPv6 address, without a port |
| `service` | if you protect more than one | A service name from `protect` in the config |
| `identifiers` | no | What your service knows about the user. Use `name` and `client_id` where you can. At most 16, names up to 32 bytes, values up to 256 bytes |

Identifiers are accepted but do not change the score yet. Matching them
against banned users is planned, and integrations that already send them will
not need to change.

Answer:

```json
{
  "action": "block",
  "score": 85,
  "signals": [
    {"name": "banned_ip", "weight": 60, "reason": "IP 203.0.113.7 is on the ban list (ban evasion)"},
    {"name": "vpn", "weight": 25, "reason": "IP 203.0.113.7 is on the vpn list"}
  ]
}
```

| `action` | What your service should do |
|---|---|
| `allow` | Let the user in |
| `flag` | Let the user in; admins may want to take a look |
| `block` | Refuse the connection |

Do not show `signals` to the user: they tell a banned user what to change.

### Errors

Errors look like `{"error": "what went wrong"}`.

| Status | Meaning |
|---|---|
| 400 | The request is wrong; the message says which field |
| 401 | The token is missing or wrong |
| 413 | The request is larger than 16 KiB |
| 500 | Trapcat could not judge the connection; see its log |

**If Trapcat does not answer, let the user in.** Use a short timeout, such as
one second, and call the API without blocking your service's main loop, so a
stopped agent never locks everyone out.

## GET /v1/health

Returns `{"status":"ok"}` while the agent is running. It needs no token, so
monitoring can use it.
