"""Job: start, wait for, and stop the Leoxy process."""
import os
import subprocess
import time

from .client import Client
from .config import build_config


def wait_for(port, path="/ping", timeout=20):
    end = time.time() + timeout
    while time.time() < end:
        try:
            if Client(port).request("GET", path, timeout=2)[0] < 500:
                return True
        except OSError:
            time.sleep(0.2)
    return False


def stop_proc(proc):
    if proc.poll() is None:
        proc.terminate()
        try:
            proc.wait(5)
        except subprocess.TimeoutExpired:
            proc.kill()


def start_leoxy(binary, workdir, ports, extra_env, tag):
    """Writes <workdir>/<tag>/leoxy/leoxy_config.yaml and runs the binary there."""
    run_dir = os.path.join(workdir, tag)
    os.makedirs(os.path.join(run_dir, "leoxy"), exist_ok=True)
    with open(os.path.join(run_dir, "leoxy", "leoxy_config.yaml"), "w") as f:
        f.write(build_config(ports))
    log_path = os.path.join(workdir, f"{tag}.log")
    with open(log_path, "w") as log:
        proc = subprocess.Popen([binary], cwd=run_dir, env=dict(os.environ, **extra_env),
                                stdout=log, stderr=subprocess.STDOUT)
    if not wait_for(ports["port"]):
        stop_proc(proc)
        raise RuntimeError(f"leoxy did not become ready on port {ports['port']}:\n" + open(log_path).read()[-2000:])
    return proc, log_path
