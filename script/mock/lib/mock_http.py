"""Job: a fake HTTP upstream that echoes requests, serves /status/<n>, /graphql and WebSocket echo."""
import base64
import hashlib
import json
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

from .ports import HOST
from .wsproto import WS_GUID, ws_recv, ws_send


def make_http_mock(name):
    """Returns (server, port, state). `name` is reported back in the X-Upstream header and JSON."""
    state = {"hits": 0}

    class Handler(BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"

        def log_message(self, *a):
            pass

        def _reply(self, code, obj):
            body = json.dumps(obj).encode()
            self.send_response(code)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(body)))
            self.send_header("X-Upstream", name)
            self.end_headers()
            if self.command != "HEAD":
                self.wfile.write(body)

        def _websocket(self):
            key = self.headers["Sec-WebSocket-Key"]
            accept = base64.b64encode(hashlib.sha1((key + WS_GUID).encode()).digest()).decode()
            self.send_response(101, "Switching Protocols")
            self.send_header("Upgrade", "websocket")
            self.send_header("Connection", "Upgrade")
            self.send_header("Sec-WebSocket-Accept", accept)
            self.end_headers()
            self.wfile.flush()
            sock = self.connection
            try:
                while True:
                    op, data = ws_recv(sock)
                    if op == 0x8:
                        ws_send(sock, data, 0x8, mask=False)
                        break
                    ws_send(sock, data, 0xA if op == 0x9 else op, mask=False)
            except (ConnectionError, OSError):
                pass
            self.close_connection = True

        def _handle(self):
            state["hits"] += 1
            length = int(self.headers.get("Content-Length") or 0)
            body = self.rfile.read(length) if length else b""
            if "websocket" in (self.headers.get("Upgrade") or "").lower():
                return self._websocket()
            path = self.path
            if "/status/" in path:
                code = int(path.split("/status/")[1].split("?")[0])
                return self._reply(code, {"upstream": name, "status": code})
            if path.rstrip("/").endswith("/graphql") and self.command == "POST":
                q = json.loads(body or b"{}").get("query", "")
                return self._reply(200, {"data": {"hello": "world", "echoQuery": q}, "upstream": name})
            self._reply(200, {
                "upstream": name, "method": self.command, "path": path,
                "headers": {k.lower(): v for k, v in self.headers.items()},
                "body": body.decode("utf-8", "replace"),
            })

        do_GET = do_POST = do_PUT = do_PATCH = do_DELETE = do_HEAD = do_OPTIONS = _handle

    srv = ThreadingHTTPServer((HOST, 0), Handler)
    srv.daemon_threads = True
    threading.Thread(target=srv.serve_forever, daemon=True).start()
    return srv, srv.server_address[1], state
