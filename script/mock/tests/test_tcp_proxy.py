"""The TCP proxy forwards 8 parallel connections x 200 KB without corruption."""
import os
import socket
from concurrent.futures import ThreadPoolExecutor

from lib.ports import HOST
from lib.sockets import recv_exact


def run(ctx):
    def one(_):
        with socket.create_connection((HOST, ctx["tcp_listen"]), timeout=10) as c:
            data = os.urandom(200_000)
            c.sendall(data)
            return recv_exact(c, len(data)) == data

    with ThreadPoolExecutor(8) as ex:
        res = list(ex.map(one, range(8)))
    assert all(res), f"{res.count(False)}/8 TCP echoes corrupted"
    return "8 parallel connections x 200 KB"
