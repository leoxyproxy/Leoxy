"""POST, PUT, PATCH, DELETE and HEAD are forwarded with the right method."""


def run(ctx):
    c = ctx["client"]
    for m in ("POST", "PUT", "PATCH", "DELETE"):
        st, _, j = c.json(m, "/api/m", body=b"x" if m != "DELETE" else None)
        assert st == 200 and j["method"] == m, f"{m}: status {st}, upstream saw {j and j.get('method')}"
    st, _, _ = c.request("HEAD", "/api/m")
    assert st == 200, f"HEAD status {st}"
    return "POST PUT PATCH DELETE HEAD"
