"""Job: a fake UDP upstream that echoes every datagram back."""
import socket
import threading

from .ports import HOST


def start_udp_echo():
    srv = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    srv.bind((HOST, 0))

    def serve():
        while True:
            try:
                d, addr = srv.recvfrom(65535)
                srv.sendto(d, addr)
            except OSError:
                return

    threading.Thread(target=serve, daemon=True).start()
    return srv, srv.getsockname()[1]
