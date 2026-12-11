"""Job: build the leoxy_config.yaml used by the tests."""
from .ports import HOST


def sec(rate=100000, burst=10000, route=True):
    s = f"    security:\n      rate_limit: {rate}\n      rate_limit_burst: {burst}\n"
    if route:
        s += f"      route_rate_limit: {rate}\n      route_rate_burst: {burst}\n"
    return s


def build_config(c):
    """`c` is the ports dict from context.build_context()."""
    return f'''server:
  port: "{c["port"]}"
  security:
    global_rate_limit: 1000000
    global_rate_burst: 100000

upstream:
  # round-robin across two live servers
  - name: "Api"
    path: /api
    servers:
      - "http://{HOST}:{c["api1"]}"
      - "http://{HOST}:{c["api2"]}"
{sec()}
  # one dead + one live server: tests failover
  - name: "Failover"
    path: /failover
    servers:
      - "http://{HOST}:{c["dead"]}"
      - "http://{HOST}:{c["alive"]}"
{sec()}
  # deliberately tiny limit: tests rate limiting
  - name: "Limited"
    path: /limited
    server_url: "http://{HOST}:{c["limited"]}"
{sec(rate=60, burst=5)}
  - name: "Realtime"
    path: /ws
    server_url: "http://{HOST}:{c["realtime"]}"
{sec()}
  - name: "GraphQL"
    path: /graphql
    server_url: "http://{HOST}:{c["api1"]}"
{sec()}
  - name: "GameTCP"
    protocol: tcp
    listen: ":{c["tcp_listen"]}"
    server_url: "{HOST}:{c["tcp_up"]}"

  - name: "MetricsUDP"
    protocol: udp
    listen: ":{c["udp_listen"]}"
    server_url: "{HOST}:{c["udp_up"]}"

  - name: "Frontend"
    path: /
    server_url: "http://{HOST}:{c["frontend"]}"
    security:
      rate_limit: 100000
      rate_limit_burst: 10000
'''
