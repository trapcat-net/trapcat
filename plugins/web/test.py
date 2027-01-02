"""Runs trapcat.py against a real Trapcat. Called by web_test.go."""

import http.server
import os
import sys
import threading

from trapcat import Trapcat, visitor_ip


def check(what, got, want):
    if got != want:
        sys.exit("FAIL  %s: got %r, want %r" % (what, got, want))
    print("ok    " + what)


address, token = sys.argv[1:]
unknown = {"allowed": True, "action": "unknown", "code": "", "wait": 0}
os.environ["http_proxy"] = os.environ["HTTP_PROXY"] = "http://127.0.0.1:1"  # must not be used

t = Trapcat(token, address)
check("an honest user", t.check("203.0.113.1", "Ann", 5), {"allowed": True, "action": "allow", "code": "", "wait": 0})
check("a ban", t.ban("203.0.113.7", 'Tom & "Jerry" \u00eb', 77, "spam\nand more", 7, "Admin"), True)
r = t.check("198.51.100.9", "Somebody", 77)
check("the same account from another IP", (r["allowed"], r["action"], len(r["code"])), (False, "block", 7))
check("only the IP", t.check("203.0.113.7", "Ann")["action"], "flag")
check("a long name", t.check("203.0.113.2", "\0\ud800" + "x" * 5000)["action"], "allow")
check("account number 0", t.check("203.0.113.3", None, 0)["action"], "allow")
check("a wrong IP", t.check("nonsense"), unknown)
check("a wrong token", Trapcat("wrong", address).check("203.0.113.7", "", 77), unknown)
down = Trapcat(token, "127.0.0.1:1")
check("without Trapcat", (down.check("203.0.113.7"), down.ban("203.0.113.7")), (unknown, False))
try:
    Trapcat("")
    sys.exit("FAIL  no token")
except ValueError:
    pass


class Other(http.server.BaseHTTPRequestHandler):
    """Not Trapcat: sends the visitor on, or cuts the answer off."""
    seen = []

    def do_POST(self):
        self.seen.append(self.path)
        self.rfile.read(int(self.headers["Content-Length"]))
        if "ban" in self.path:
            self.send_response(200)
            self.send_header("Content-Length", "500")
            self.end_headers()
            self.wfile.write(b"allow")
            return
        self.send_response(302)
        self.send_header("Location", "/elsewhere")
        self.end_headers()

    do_GET = do_POST

    def log_message(self, *args):
        pass


server = http.server.HTTPServer(("127.0.0.1", 0), Other)
threading.Thread(target=server.serve_forever, daemon=True).start()
other = Trapcat(token, "127.0.0.1:%d" % server.server_port)
check("a redirect is not followed", (other.check("203.0.113.7"), Other.seen), (unknown, ["/v1/simple/connection"]))
check("an answer that is cut off", other.ban("203.0.113.7"), False)

check("no proxy", visitor_ip("203.0.113.7", "1.1.1.1"), "203.0.113.7")
check("a visitor who lies", visitor_ip("::ffff:10.0.0.2", "1.1.1.1, 203.0.113.7", ["10.0.0.0/8"]), "203.0.113.7")
check("two proxies", visitor_ip("127.0.0.1", "1.1.1.1, 2001:db8::7, 172.16.5.1", ["127.0.0.1", "172.16.0.0/12"]), "2001:db8::7")
check("not my proxy", visitor_ip("172.32.0.1", "1.1.1.1", ["172.16.0.0/12"]), "172.32.0.1")
check("IPv6 proxy", visitor_ip("2001:db8:1::5", "203.0.113.7", ["2001:db8::/33"]), "203.0.113.7")
check("no header", visitor_ip("10.0.0.2", None, ["10.0.0.0/8"]), "10.0.0.2")
check("nonsense in the header", visitor_ip("10.0.0.2", "203.0.113.7, x", ["10.0.0.0/8"]), "10.0.0.2")
check("no address", visitor_ip(None, "203.0.113.7", ["10.0.0.0/8"]), "")
print("everything works")
