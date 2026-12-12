"""GET /health/ready answers 200."""


def run(ctx):
    st, _, _ = ctx["client"].request("GET", "/health/ready")
    assert st == 200, f"/health/ready returned {st}"
