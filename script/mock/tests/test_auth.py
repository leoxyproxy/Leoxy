"""(--auth only) With API_KEYS set, /api rejects missing/wrong keys and accepts X-API-Key and Bearer."""
import tempfile

from lib.client import Client
from lib.errors import Skip
from lib.ports import free_port
from lib.process import start_leoxy, stop_proc


def run(ctx):
    if not ctx["args"].auth:
        raise Skip("use --auth to enable")
    ports = dict(ctx["ports"], port=free_port(), tcp_listen=free_port(), udp_listen=free_port(udp=True))
    proc, _ = start_leoxy(ctx["leoxy_bin"], tempfile.mkdtemp(prefix="leoxy-auth-"), ports,
                          {"API_KEYS": "testkey", "PORT": str(ports["port"])}, "auth")
    try:
        c = Client(ports["port"])
        assert c.request("GET", "/api/a")[0] in (401, 403), "request without key was not rejected"
        assert c.request("GET", "/api/a", headers={"X-API-Key": "nope"})[0] in (401, 403), "wrong key accepted"
        assert c.request("GET", "/api/a", headers={"X-API-Key": "testkey"})[0] == 200, "X-API-Key refused"
        assert c.request("GET", "/api/a", headers={"Authorization": "Bearer testkey"})[0] == 200, "Bearer refused"
        return "no key / wrong key rejected, X-API-Key and Bearer accepted"
    finally:
        stop_proc(proc)
