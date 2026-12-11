"""GET /metrics answers 200 with a non-empty body after some traffic."""


def run(ctx):
    c = ctx["client"]
    for _ in range(5):
        c.request("GET", "/api/for-metrics")
    st, _, d = c.request("GET", "/metrics")
    assert st == 200, f"/metrics returned {st}"
    assert len(d) > 0, "/metrics body is empty"
    return f"{len(d)} bytes"
