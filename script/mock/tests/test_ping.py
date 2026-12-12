"""GET /ping answers 200."""


def run(ctx):
    st, _, _ = ctx["client"].request("GET", "/ping")
    assert st == 200, f"/ping returned {st}"
