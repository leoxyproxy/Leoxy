#!/usr/bin/env python3
"""
Leoxy network + request test (Python, standard library only).

Starts mock upstreams, starts the real leoxy binary with a generated config,
runs every tests/test_*.py file, prints a summary. Independent of the Rust test.

    python3 python/run.py --leoxy dist/leoxy-linux-amd64 [--auth] [--load-seconds 10]
Exit code 0 = all tests passed (skips are fine), 1 = something failed, 2 = setup problem.
"""
import argparse
import os
import sys
import tempfile

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

from lib.context import attach_client, build_context  # noqa: E402
from lib.loader import discover, run_one  # noqa: E402
from lib.process import start_leoxy, stop_proc  # noqa: E402
from lib.summary import print_row, print_summary, write_report  # noqa: E402


def parse_args():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--leoxy", required=True, help="path to the built leoxy binary")
    ap.add_argument("--only", help="run only tests whose name contains this text (e.g. websocket)")
    ap.add_argument("--auth", action="store_true", help="also run the API-key test")
    ap.add_argument("--load-seconds", type=int, default=10)
    ap.add_argument("--load-workers", type=int, default=32)
    ap.add_argument("--max-error-pct", type=float, default=1.0)
    ap.add_argument("--max-p99-ms", type=float, default=500.0)
    ap.add_argument("--report", default="leoxy-python-report.json")
    return ap.parse_args()


def main():
    args = parse_args()
    binary = os.path.abspath(args.leoxy)
    if not os.path.isfile(binary):
        sys.exit(f"leoxy binary not found: {binary}  (run `make build`)")

    ports = build_context()
    workdir = tempfile.mkdtemp(prefix="leoxy-py-test-")
    print(f"workdir: {workdir}\nleoxy  : {binary} (port {ports['port']})")
    try:
        proc, log_path = start_leoxy(binary, workdir, ports, {"PORT": str(ports["port"])}, "main")
    except RuntimeError as e:
        sys.exit(f"setup failed: {e}")

    ctx = attach_client(dict(ports, ports=ports, args=args, leoxy_bin=binary, workdir=workdir))
    results = []
    print("\n=== Leoxy network / requests (Python) ===")
    try:
        for name, module in discover():
            if args.only and args.only not in name:
                continue
            results.append(run_one(name, module, ctx))
            print_row(results[-1])
    finally:
        alive = proc.poll() is None
        stop_proc(proc)

    failed = print_summary(results)
    if not alive:
        print("FAIL: leoxy process died during the tests")
        failed += 1
    write_report(args.report, results)
    if failed:
        print("\nLeoxy log tail:\n" + open(log_path).read()[-1500:])
    sys.exit(1 if failed else 0)


if __name__ == "__main__":
    main()
