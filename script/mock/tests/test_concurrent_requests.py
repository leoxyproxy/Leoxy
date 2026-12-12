"""200 requests on 50 threads all succeed and none is mixed up with another."""
from concurrent.futures import ThreadPoolExecutor


def run(ctx):
    def one(i):
        st, _, j = ctx["client"].json("GET", f"/api/c{i}")
        return st == 200 and j["path"].endswith(f"c{i}")

    with ThreadPoolExecutor(50) as ex:
        res = list(ex.map(one, range(200)))
    assert all(res), f"{res.count(False)}/200 concurrent requests failed or were mixed up"
    return "200 requests on 50 threads, no cross-talk"
