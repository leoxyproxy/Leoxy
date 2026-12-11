"""The UDP proxy echoes at least 90% of 50 datagrams."""
import socket

from lib.ports import HOST


def run(ctx):
    c = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    c.settimeout(2)
    ok, n = 0, 50
    try:
        for i in range(n):
            msg = f"ping-{i}".encode() * 10
            c.sendto(msg, (HOST, ctx["udp_listen"]))
            try:
                data, _ = c.recvfrom(65535)
                ok += data == msg
            except socket.timeout:
                pass
    finally:
        c.close()
    assert ok >= int(n * 0.9), f"only {ok}/{n} datagrams echoed"
    return f"{ok}/{n} datagrams echoed"
