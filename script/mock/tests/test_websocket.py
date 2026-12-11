"""WebSocket upgrade works through Leoxy and 5 B / 300 B / 70 KB messages echo back intact."""
import base64
import os
import socket

from lib.ports import HOST
from lib.wsproto import ws_recv, ws_send


def run(ctx):
    sock = socket.create_connection((HOST, ctx["port"]), timeout=10)
    try:
        key = base64.b64encode(os.urandom(16)).decode()
        sock.sendall((f"GET /ws HTTP/1.1\r\nHost: {HOST}\r\nUpgrade: websocket\r\n"
                      f"Connection: Upgrade\r\nSec-WebSocket-Key: {key}\r\n"
                      f"Sec-WebSocket-Version: 13\r\n\r\n").encode())
        head = b""
        while b"\r\n\r\n" not in head:
            head += sock.recv(1)
        status_line = head.split(b"\r\n")[0]
        assert b" 101 " in status_line, f"upgrade refused: {status_line!r}"
        for msg in (b"hello", b"x" * 300, os.urandom(70000)):
            ws_send(sock, msg, 0x2)
            _, data = ws_recv(sock)
            assert data == msg, f"echo mismatch for {len(msg)}-byte message"
        ws_send(sock, b"", 0x8)
        return "3 messages echoed (5 B, 300 B, 70 KB)"
    finally:
        sock.close()
