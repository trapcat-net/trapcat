# Trapcat for websites

Four ready-made files. Use the one that fits, or two together:

| File | For | What it knows |
|---|---|---|
| [`trapcat.php`](trapcat.php) | Websites in PHP 7.4 or newer | Account, name and IP. **Recognizes the person** |
| [`trapcat.mjs`](trapcat.mjs) | Websites and apps in Node.js 18 or newer | The same |
| [`trapcat.py`](trapcat.py) | Websites and apps in Python 3.8 or newer | The same |
| [`nginx.conf`](nginx.conf) | Any site behind nginx, without programming | Only the IP |

Each is one file without anything else to install. First run Trapcat on the same server and
[turn on the API](https://github.com/trapcat-net/trapcat/blob/main/docs/api.md#turn-it-on), or use the [container](https://github.com/trapcat-net/trapcat/blob/main/docs/docker.md).
For another language, see the [API](https://github.com/trapcat-net/trapcat/blob/main/docs/api.md): it is one request.

## PHP

```php
require 'trapcat.php';
$trapcat = new Trapcat(getenv('TRAPCAT_TOKEN'));

// At the login, after the password was right, and after a registration:
$result = $trapcat->check(Trapcat::visitorIp(), $user['name'], $user['id']);
if (!$result['allowed']) {
    http_response_code(403);
    exit('You cannot use this site. To appeal, send us this code: ' . $result['code']);
}

// In your ban function. 7 is days; without it the ban is forever:
$trapcat->ban($user['last_ip'], $user['name'], $user['id'], 'spam', 7, $admin['name']);
```

## Node.js

```js
import { Trapcat, visitorIp } from './trapcat.mjs';
const trapcat = new Trapcat({ token: process.env.TRAPCAT_TOKEN });

// At the login, after the password was right, and after a registration:
const result = await trapcat.check({ ip: visitorIp(req), name: user.name, account: user.id });
if (!result.allowed) {
  return res.status(403).send(`You cannot use this site. To appeal, send us this code: ${result.code}`);
}

// In your ban function. 7 is days; without it the ban is forever:
await trapcat.ban({ ip: user.lastIp, name: user.name, account: user.id, reason: 'spam', days: 7, admin: admin.name });
```

## Python

```python
import os
from trapcat import Trapcat, visitor_ip
trapcat = Trapcat(os.environ["TRAPCAT_TOKEN"])

# At the login, after the password was right, and after a registration. In Flask:
ip = visitor_ip(request.remote_addr, request.headers.get("X-Forwarded-For"))
result = trapcat.check(ip, user.name, user.id)
if not result["allowed"]:
    return "You cannot use this site. To appeal, send us this code: " + result["code"], 403

# In your ban function. 7 is days; without it the ban is forever:
trapcat.ban(user.last_ip, user.name, user.id, "spam", 7, admin.name)
```

In Django, the address is `request.META["REMOTE_ADDR"]` and the header `request.META.get("HTTP_X_FORWARDED_FOR")`.
In FastAPI they are `request.client.host` and `request.headers.get("x-forwarded-for")`. Write the function there with `def`,
not `async def`, because it waits for the answer.

## For all three

- **`account` is the number of the account in your database**, which never changes. It is what makes a banned user
  recognizable from any IP. Check after the password was right, or somebody could claim the account of another user.
- **Behind a proxy**, such as a CDN, a load balancer or nginx, name its addresses: `Trapcat::visitorIp(['127.0.0.1'])`,
  `visitorIp(req, ['127.0.0.1'])` or `visitor_ip(address, header, ["127.0.0.1"])`. Networks such as `10.0.0.0/8` work too. Without that, all visitors seem to
  have the IP of the proxy. Name only your own proxy: anybody can send the header.
- `action` is `allow`, `flag`, `block` or `unknown`. Let a flagged user in, and perhaps take a look at them in the admin window.
- `wait` is more than 0 if the user has a cooldown: how many seconds are left. There is no code then.
- **If Trapcat does not answer** within a second, `action` is `unknown` and the user gets in. To be stricter, refuse
  `unknown` too. The reason is in the log of your site.
- Keep the token out of files that visitors can open, and out of the code that runs in the browser.
- Users stay logged in after a ban unless you end their session, so do that in your ban function.

## nginx

nginx asks Trapcat about the IP of every visitor before it shows a page, so the site itself does not change.

1. Copy `nginx.conf` to `/etc/nginx/trapcat.conf`, put your token into it, and let only root read it:
   `chmod 600 /etc/nginx/trapcat.conf`
2. Add `include /etc/nginx/trapcat.conf;` to the `server { }` block of your site, and the three lines at the end of that file
   to each `location` that you want to protect.
3. An IP alone only flags, because several people can share one. To keep banned IPs out, add to the Trapcat config:

   ```yaml
   detection:
     banned_ip_blocks: true
   ```

4. `nginx -t && systemctl reload nginx`

A ban counts at once. An answer is kept for 10 seconds, so a page with many pictures is one question. When Trapcat is
down, the site stays open. Behind a CDN, set up nginx's `set_real_ip_from` and `real_ip_header` first, or every visitor has the IP of the CDN.

nginx does not know who is logged in, so a banned user with a new IP gets past it. Use it together with the check at the login.

nginx is a trademark of F5, Inc., PHP of the PHP Group, Node.js of the OpenJS Foundation, and Python of the Python Software Foundation. Trapcat is an independent project and not affiliated with them.
