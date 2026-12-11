"""GET /health/live answers 200."""


def run(ctx):
    st, _, _ = ctx["client"].request("GET", "/health/live")
    assert st == 200, f"/health/live returned {st}"
