"""Job: find a free TCP or UDP port on localhost."""
import socket

HOST = "127.0.0.1"


def free_port(udp=False):
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM if udp else socket.SOCK_STREAM)
    s.bind((HOST, 0))
    port = s.getsockname()[1]
    s.close()
    return port
