"""Job: a small HTTP client for talking to Leoxy (one connection per request)."""
import http.client
import json

from .ports import HOST


class Client:
    def __init__(self, port):
        self.port = port

    def request(self, method, path, body=None, headers=None, timeout=10):
        conn = http.client.HTTPConnection(HOST, self.port, timeout=timeout)
        try:
            conn.request(method, path, body=body, headers=headers or {})
            r = conn.getresponse()
            data = r.read()
            return r.status, dict((k.lower(), v) for k, v in r.getheaders()), data
        finally:
            conn.close()

    def json(self, method, path, **kw):
        st, h, d = self.request(method, path, **kw)
        return st, h, (json.loads(d) if d else None)
