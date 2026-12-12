"""A custom request header reaches the upstream."""


def run(ctx):
    st, _, j = ctx["client"].json("GET", "/api/h", headers={"X-Leoxy-Test": "abc123"})
    assert st == 200 and j["headers"].get("x-leoxy-test") == "abc123", "custom header not forwarded"
