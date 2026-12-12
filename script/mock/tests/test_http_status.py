"""Upstream status codes (404, 201) are passed through unchanged."""


def run(ctx):
    c = ctx["client"]
    st, _, _ = c.request("GET", "/api/status/404")
    assert st == 404, f"expected 404 from upstream, got {st}"
    st, _, _ = c.request("GET", "/api/status/201")
    assert st == 201, f"expected 201 from upstream, got {st}"
