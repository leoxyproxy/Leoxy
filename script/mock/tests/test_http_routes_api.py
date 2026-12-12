"""/api/* is routed to an API upstream and the query string survives."""


def run(ctx):
    st, _, j = ctx["client"].json("GET", "/api/hello?x=1")
    assert st == 200, f"status {st}"
    assert j["upstream"] in ("api-1", "api-2"), f"unexpected upstream {j['upstream']}"
    assert "x=1" in j["path"], f"query string lost: {j['path']}"
