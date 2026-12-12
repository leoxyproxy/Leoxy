"""Job: start all mock upstreams and return the shared test context (ports + client)."""
from .client import Client
from .mock_http import make_http_mock
from .mock_tcp import start_tcp_echo
from .mock_udp import start_udp_echo
from .ports import free_port

HTTP_MOCKS = ("api-1", "api-2", "frontend", "failover-alive", "limited", "realtime")


def build_context():
    mocks = {n: make_http_mock(n) for n in HTTP_MOCKS}
    _, tcp_up = start_tcp_echo()
    _, udp_up = start_udp_echo()
    ports = {
        "port": free_port(),
        "api1": mocks["api-1"][1], "api2": mocks["api-2"][1], "frontend": mocks["frontend"][1],
        "alive": mocks["failover-alive"][1], "limited": mocks["limited"][1],
        "realtime": mocks["realtime"][1], "dead": free_port(),
        "tcp_up": tcp_up, "udp_up": udp_up,
        "tcp_listen": free_port(), "udp_listen": free_port(udp=True),
    }
    return ports


def attach_client(ctx):
    ctx["client"] = Client(ctx["port"])
    return ctx
