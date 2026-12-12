"""Sustained load on keep-alive connections: throughput, latency percentiles, error rate."""
import http.client
import threading
import time

from lib.ports import HOST


def run(ctx):
    a = ctx["args"]
    stop = time.time() + a.load_seconds
    lat, errors, lock = [], [0], threading.Lock()

    def worker():
        conn = http.client.HTTPConnection(HOST, ctx["port"], timeout=10)
        mine, err = [], 0
        while time.time() < stop:
            t0 = time.perf_counter()
            try:
                conn.request("GET", "/api/load")
                r = conn.getresponse()
                r.read()
                err += r.status != 200
            except Exception:  # noqa: BLE001
                err += 1
                conn.close()
                conn = http.client.HTTPConnection(HOST, ctx["port"], timeout=10)
            mine.append((time.perf_counter() - t0) * 1000)
        conn.close()
        with lock:
            lat.extend(mine)
            errors[0] += err

    t0 = time.time()
    threads = [threading.Thread(target=worker) for _ in range(a.load_workers)]
    [t.start() for t in threads]
    [t.join() for t in threads]
    took = time.time() - t0
    total = len(lat)
    lat.sort()
    pct = lambda p: lat[min(total - 1, int(total * p))] if total else 0  # noqa: E731
    err_pct = 100.0 * errors[0] / total if total else 100.0
    detail = (f"{total} req = {total / took:.0f} req/s | p50 {pct(0.5):.1f} ms "
              f"p95 {pct(0.95):.1f} ms p99 {pct(0.99):.1f} ms | errors {err_pct:.2f}%")
    assert total > 0, "no request completed"
    assert err_pct <= a.max_error_pct, f"{detail} (limit {a.max_error_pct}% errors)"
    assert pct(0.99) <= a.max_p99_ms, f"{detail} (limit p99 {a.max_p99_ms} ms)"
    return detail
