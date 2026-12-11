"""/ is routed to the frontend upstream."""


def run(ctx):
    st, _, j = ctx["client"].json("GET", "/")
    assert st == 200 and j["upstream"] == "frontend", f"status {st}, upstream {j and j.get('upstream')}"
