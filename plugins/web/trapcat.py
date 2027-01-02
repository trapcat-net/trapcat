"""Trapcat for websites and apps in Python. Asks Trapcat about a user when
they log in or register, and tells it about bans. One file, nothing else is
needed. Python 3.8 or newer. See README.md."""

import http.client
import ipaddress
import logging
import math
import re
import urllib.error
import urllib.parse
import urllib.request

_log = logging.getLogger("trapcat")


class _NoRedirect(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, *args, **kwargs):
        return None  # the token must not go anywhere else


class Trapcat:
    """
    token: api: token: from the Trapcat config. Never send it to a browser.
    service: a name from protect: in the Trapcat config. Not needed if there is only one.
    timeout: in seconds.
    """

    def __init__(self, token, address="127.0.0.1:8787", service="", timeout=1.0):
        if not token:
            raise ValueError("Trapcat: token is missing")
        self._base = (address if "://" in address else "http://" + address).rstrip("/")
        self._token = token
        self._service = service
        self._timeout = timeout
        # Without the proxy that the environment may name: it would see the token.
        self._opener = urllib.request.build_opener(urllib.request.ProxyHandler({}), _NoRedirect)

    def check(self, ip, name="", account=""):
        """
        Asks about a user. Call it after the password was right, so that nobody
        can use the account of somebody else. account is its number in your
        database. Never raises an error.

        Returns a dict:
          allowed  False if the user must stay out
          action   "allow", "flag", "block", or "unknown" if Trapcat did not
                   answer: the user is then allowed
          code     for an appeal, or ""
          wait     how many seconds a cooldown lasts, or 0
        """
        status, text = self._post("/v1/simple/connection", ip=ip, name=name, client_id=account, service=self._service)
        m = re.match(r"(allow|flag|block) \d+(?: (wait )?(\S+))?", text) if status == 200 else None
        if not m:
            return {"allowed": True, "action": "unknown", "code": "", "wait": 0}
        action, wait, rest = m.groups()
        return {
            "allowed": action != "block",
            "action": action,
            "code": "" if wait else rest or "",
            "wait": int(rest) if wait else 0,
        }

    def ban(self, ip, name="", account="", reason="", days=0, admin=""):
        """
        Bans a user, without days forever. Returns False if Trapcat did not
        take it, so try again later.
        """
        status, _ = self._post(
            "/v1/simple/ban", ip=ip, name=name, client_id=account, reason=reason,
            duration_seconds=math.ceil(days * 86400), banned_by=admin,
        )
        return status == 201

    def _post(self, path, **fields):
        fields = {k: str(v) for k, v in fields.items() if v is not None and str(v) != ""}
        body = urllib.parse.urlencode({"token": self._token, **fields}, errors="replace").encode()
        status, text = 0, ""
        try:
            try:
                answer = self._opener.open(self._base + path, body, self._timeout)
            except urllib.error.HTTPError as e:
                answer = e
            with answer:
                status, text = answer.getcode(), answer.read(4096).decode("utf-8", "replace").strip()
        except (OSError, http.client.HTTPException):
            status = 0  # no answer
        if not 200 <= status <= 299:
            _log.warning("Trapcat: %s", "%d %s" % (status, text) if status else "no answer from " + self._base)
        return status, text


def visitor_ip(remote, forwarded="", proxies=()):
    """
    Returns the IP of the visitor. remote is the address of the connection and
    forwarded the header X-Forwarded-For. Behind a proxy, name its addresses,
    such as ["127.0.0.1", "10.0.0.0/8"]. Only those are believed: anybody can
    send the header.
    """
    trusted = [ipaddress.ip_network(p, strict=False) for p in proxies]
    ip = _plain(remote)
    chain = (forwarded or "").split(",")
    while chain and ip and any(ip in net for net in trusted):
        before = _plain(chain.pop())
        if not before:
            break
        ip = before
    return str(ip) if ip else ""


def _plain(text):
    try:
        ip = ipaddress.ip_address((text or "").strip())
    except ValueError:
        return None
    return getattr(ip, "ipv4_mapped", None) or ip
