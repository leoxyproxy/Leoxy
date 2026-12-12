"""With one dead upstream in the pool, requests are still served by the live one."""


def run(ctx):
    ok, n = 0, 20
    for _ in range(n):
        st, _, j = ctx["client"].json("GET", "/failover/x")
        if st == 200 and j["upstream"] == "failover-alive":
            ok += 1
    assert ok >= int(n * 0.9), f"only {ok}/{n} requests survived a dead upstream"
    return f"{ok}/{n} served by the live server"
