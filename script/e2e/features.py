import http.client
import json
import os
import signal
import socket
import socketserver
import ssl
import subprocess
import sys
import tempfile
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path

HOST = "127.0.0.1"
BINARY = os.path.abspath(os.environ["LEOXY_BIN"])
CLEARED = [
    "PORT", "LEOXY_HOST", "API_KEYS", "RATE_LIMIT", "JWT_SECRET", "JWT_ISSUER",
    "JWT_AUDIENCE", "REDIS_PASSWORD", "REDIS_TLS", "MEMORY_LIMIT_MB",
    "PROJECT_NAME", "Watcher_WEBHOOK_URL",
]
failed = False


def check(label, got, want):
    global failed
    if got == want:
        print(f"PASS  {label} ({got})", flush=True)
    else:
        failed = True
        print(f"FAIL  {label} (got {got}, want {want})", flush=True)


def free_port():
    with socket.socket() as sock:
        sock.bind((HOST, 0))
        return sock.getsockname()[1]


class Echo(BaseHTTPRequestHandler):
    def respond(self):
        self.rfile.read(int(self.headers.get("Content-Length") or 0))
        payload = json.dumps({key.lower(): value for key, value in self.headers.items()}).encode()
        self.send_response(200)
        self.send_header("Content-Length", str(len(payload)))
        self.end_headers()
        self.wfile.write(payload)

    do_GET = respond
    do_POST = respond

    def log_message(self, *args):
        pass


class Dropper(socketserver.BaseRequestHandler):
    def handle(self):
        self.request.recv(4096)


class FakeRedis(socketserver.StreamRequestHandler):
    def handle(self):
        while True:
            header = self.rfile.readline()
            if not header:
                return
            args = []
            for _ in range(int(header[1:])):
                size = int(self.rfile.readline()[1:])
                args.append(self.rfile.read(size + 2)[:size].decode())
            self.server.commands.append(args)
            if args[0] == "EVAL":
                self.server.evals += 1
                self.wfile.write(b":1\r\n" if self.server.evals <= 2 else b":0\r\n")
            else:
                self.wfile.write(b"+OK\r\n")


class ThreadingTCP(socketserver.ThreadingTCPServer):
    daemon_threads = True


def serve(server):
    server.daemon_threads = True
    threading.Thread(target=server.serve_forever, daemon=True).start()
    return server.server_address[1]


class Leoxy:
    def __init__(self, upstream, security=None, server=None, extra=None, env=None, port=None):
        self.directory = tempfile.TemporaryDirectory()
        self.root = Path(self.directory.name)
        self.port = port or free_port()
        config = {
            "server": {"port": str(self.port), "security": security or {}, **(server or {})},
            "upstream": upstream,
            **(extra or {}),
        }
        (self.root / "leoxy").mkdir()
        (self.root / "leoxy" / "leoxy_config.yaml").write_text(json.dumps(config))
        self.env = {key: value for key, value in os.environ.items() if key not in CLEARED}
        self.env.update(env or {})
        self.output = self.root / "output.log"

    def __enter__(self):
        with self.output.open("w") as log:
            flags = subprocess.CREATE_NEW_PROCESS_GROUP if os.name == "nt" else 0
            self.process = subprocess.Popen([BINARY, "run"], cwd=self.root, env=self.env, stdout=log, stderr=log, creationflags=flags)
        for _ in range(100):
            if self.process.poll() is not None:
                break
            try:
                socket.create_connection((HOST, self.port), 0.2).close()
                return self
            except OSError:
                time.sleep(0.1)
        output = self.output.read_text()
        self.__exit__()
        raise RuntimeError("Leoxy did not become ready: " + output)

    def __exit__(self, *args):
        if self.process.poll() is None:
            self.process.kill()
            self.process.wait()
        self.directory.cleanup()

    def request(self, path, method="GET", headers=None, context=None):
        if context:
            connection = http.client.HTTPSConnection(HOST, self.port, timeout=5, context=context)
        else:
            connection = http.client.HTTPConnection(HOST, self.port, timeout=5)
        try:
            connection.request(method, path, headers=headers or {})
            response = connection.getresponse()
            return response.status, dict(response.getheaders()), response.read().decode()
        finally:
            connection.close()

    def status(self, path, **kwargs):
        try:
            return self.request(path, **kwargs)[0]
        except (OSError, http.client.HTTPException):
            return "rejected"

    def wait_for_log(self, text):
        for _ in range(60):
            if text in self.output.read_text():
                return True
            time.sleep(0.1)
        return False


def route(url, **extra):
    return [{"name": "Echo", "path": "/api", "server_url": url, **extra}]


def refused(label, message, upstream, security=None, env=None):
    leoxy = Leoxy(upstream, security, env=env)
    try:
        result = subprocess.run([BINARY, "run"], cwd=leoxy.root, env=leoxy.env, capture_output=True, text=True, timeout=10)
        check(label, result.returncode != 0 and message in result.stderr + result.stdout, True)
    except subprocess.TimeoutExpired:
        check(label, "started", "refused")
    finally:
        leoxy.directory.cleanup()


def client_address(url):
    for label, cidrs, want in [
        ("untrusted peer cannot set X-Forwarded-For", [], HOST),
        ("trusted peer X-Forwarded-For is used", ["127.0.0.0/8"], "198.51.100.9"),
    ]:
        with Leoxy(route(url), {"trusted_proxy_cidrs": cidrs}) as leoxy:
            seen = json.loads(leoxy.request("/api", headers={"X-Forwarded-For": "198.51.100.9"})[2])
            check(label, seen["x-forwarded-for"], want)
            check("upstream sees http scheme", seen["x-forwarded-proto"], "http")


def request_ids(url):
    with Leoxy(route(url)) as leoxy:
        for label, sent, kept in [
            ("valid request ID is kept", "abc-XYZ_0.9", True),
            ("64 character request ID is kept", "a" * 64, True),
            ("65 character request ID is replaced", "a" * 65, False),
            ("request ID with a space is replaced", "a b", False),
        ]:
            _, headers, body = leoxy.request("/api", headers={"X-Request-ID": sent})
            returned = {key.lower(): value for key, value in headers.items()}["x-request-id"]
            check(label, returned == sent, kept)
            check(label + " upstream", json.loads(body)["x-request-id"], returned)


def api_keys(url):
    with Leoxy(route(url), env={"API_KEYS": " one , two ,,"}) as leoxy:
        for key, want in [("one", 200), ("two", 200), ("", 401), ("three", 401)]:
            check(f"API key {key!r}", leoxy.status("/api", headers={"X-API-Key": key}), want)


def invalid_configs(url):
    stream = lambda target: [{"name": "Stream", "protocol": "tcp", "listen": "127.0.0.1:0", "server_url": target}]
    refused("reserved path is refused", "is reserved", [{"name": "Bad", "path": "/health/x", "server_url": url}])
    refused("stream target without port is refused", "must be a host and port", stream("127.0.0.1"))
    refused("stream target port 0 is refused", "port must be between", stream("127.0.0.1:0"))
    for name in ["LEOXY_MUTEX_PROFILE_FRACTION", "LEOXY_BLOCK_PROFILE_RATE"]:
        refused(f"invalid {name} is refused", name, route(url), env={name: "-1"})


def listen_addresses(url):
    port = free_port()
    with Leoxy(route(url), env={"LEOXY_HOST": HOST}) as leoxy:
        check("LEOXY_HOST sets the listen host", leoxy.wait_for_log(f"listening on {HOST}:{leoxy.port}"), True)
    with Leoxy(route(url), env={"PORT": f"{HOST}:{port}"}, port=port) as leoxy:
        check("PORT accepts host:port", leoxy.status("/ping"), 200)


def certificates(directory):
    def openssl(*args):
        subprocess.run(["openssl", *args], cwd=directory, check=True, capture_output=True)

    openssl("req", "-x509", "-newkey", "rsa:2048", "-nodes", "-keyout", "ca.key", "-out", "ca.pem",
            "-days", "1", "-subj", "/CN=ca", "-addext", "keyUsage=critical,keyCertSign,cRLSign")
    for name, usage in [("server", "serverAuth"), ("client", "clientAuth")]:
        openssl("req", "-newkey", "rsa:2048", "-nodes", "-keyout", f"{name}.key", "-out", f"{name}.csr", "-subj", f"/CN={name}")
        (directory / f"{name}.ext").write_text(
            f"subjectAltName=IP:{HOST}\nextendedKeyUsage={usage}\nauthorityKeyIdentifier=keyid\n")
        openssl("x509", "-req", "-in", f"{name}.csr", "-CA", "ca.pem", "-CAkey", "ca.key", "-CAcreateserial",
                "-out", f"{name}.pem", "-days", "1", "-extfile", f"{name}.ext")


def tls(url):
    with tempfile.TemporaryDirectory() as name:
        directory = Path(name)
        certificates(directory)
        anonymous = ssl.create_default_context(cafile=str(directory / "ca.pem"))
        identified = ssl.create_default_context(cafile=str(directory / "ca.pem"))
        identified.load_cert_chain(directory / "client.pem", directory / "client.key")
        base = {"tls_cert": str(directory / "server.pem"), "tls_key": str(directory / "server.key")}
        ca = {**base, "client_ca": str(directory / "ca.pem")}
        for label, security, without, with_cert in [
            ("server TLS", base, 200, 200),
            ("optional client certificate", ca, 200, 200),
            ("required client certificate", {**ca, "require_mtls": True}, "rejected", 200),
        ]:
            with Leoxy(route(url), security) as leoxy:
                check(label + " without client certificate", leoxy.status("/api", context=anonymous), without)
                check(label + " with client certificate", leoxy.status("/api", context=identified), with_cert)
                if without == 200:
                    seen = json.loads(leoxy.request("/api", context=anonymous)[2])
                    check(label + " forwards https scheme", seen["x-forwarded-proto"], "https")
        invalid = directory / "invalid.pem"
        invalid.write_text("invalid")
        refused("invalid client CA is refused", "no valid certificates", route(url), {**base, "client_ca": str(invalid)})


def retries(url, dropper):
    upstream = [{"name": "Echo", "path": "/api", "servers": [dropper, url]}]
    for method, want in [("GET", 200), ("POST", 502)]:
        with Leoxy(upstream) as leoxy:
            check(f"{method} after upstream drops the connection", leoxy.status("/api", method=method), want)


def redis_limits(url):
    server = ThreadingTCP((HOST, 0), FakeRedis)
    server.commands, server.evals = [], 0
    address = f"{HOST}:{serve(server)}"
    security = {"redis_addr": address, "redis_db": 1, "global_rate_limit": 60, "global_rate_burst": 2}
    with Leoxy(route(url), security, env={"REDIS_PASSWORD": "secret"}) as leoxy:
        check("Redis limiter", [leoxy.status("/api") for _ in range(3)], [200, 200, 429])
        check("Redis limiter skips /ping", leoxy.status("/ping"), 200)
        check("Redis AUTH is sent", ["AUTH", "secret"] in server.commands, True)
        check("Redis SELECT is sent", ["SELECT", "1"] in server.commands, True)
    server.shutdown()
    server.server_close()
    for fail_open, want in [(False, 503), (True, 200)]:
        security = {"redis_addr": f"{HOST}:{free_port()}", "redis_fail_open": fail_open,
                    "global_rate_limit": 60, "global_rate_burst": 2}
        with Leoxy(route(url), security) as leoxy:
            check(f"Redis down with fail_open={fail_open}", leoxy.status("/api"), want)


def memory_watcher(url):
    for label, webhook, message in [
        ("webhook with another scheme is ignored", "ftp://example.com/hook", "memory webhook ignored"),
        ("webhook to a private address is blocked", url, "memory webhook failed"),
    ]:
        watcher = {"status": "on", "memory_limit_mb": 1, "interval_seconds": 1, "webhook_url": webhook}
        with Leoxy(route(url), extra={"watcher": watcher}) as leoxy:
            check("memory limit breach is reported", leoxy.wait_for_log("resource limit exceeded"), True)
            check(label, leoxy.wait_for_log(message), True)
            metrics = leoxy.request("/metrics")[2]
            memory = [line.split()[1] for line in metrics.splitlines() if line.startswith("leoxy_memory_bytes ")]
            check("memory gauge is above zero", bool(memory) and int(memory[0]) > 0, True)


def shutdown(url):
    stream = lambda protocol: {"name": protocol, "protocol": protocol, "listen": "127.0.0.1:0", "server_url": "127.0.0.1:9"}
    with Leoxy([*route(url), stream("tcp"), stream("udp")]) as leoxy:
        shutdown_signal = signal.CTRL_BREAK_EVENT if os.name == "nt" else signal.SIGTERM
        leoxy.process.send_signal(shutdown_signal)
        check("graceful signal exits cleanly", leoxy.process.wait(timeout=15), 0)
        check("closed listeners log no error", "stopped:" in leoxy.output.read_text(), False)


def main():
    url = f"http://{HOST}:{serve(ThreadingHTTPServer((HOST, 0), Echo))}"
    dropper = f"http://{HOST}:{serve(ThreadingTCP((HOST, 0), Dropper))}"
    scenarios = [client_address, request_ids, api_keys, invalid_configs, listen_addresses,
                 tls, lambda value: retries(value, dropper), redis_limits, memory_watcher, shutdown]
    for scenario in scenarios:
        name = getattr(scenario, "__name__", "")
        name = "retries" if name == "<lambda>" else name
        print(f"== {name} ==", flush=True)
        try:
            scenario(url)
        except Exception as error:
            check(name, repr(error), "no error")
    sys.exit(1 if failed else 0)


if __name__ == "__main__":
    main()
