"""A route with a tiny limit lets some requests through and answers 429 to the rest."""


def run(ctx):
    codes = [ctx["client"].request("GET", "/limited/x")[0] for _ in range(40)]
    assert 200 in codes, "no request was allowed through"
    assert 429 in codes, f"never rate limited (codes: {sorted(set(codes))})"
    return f"{codes.count(200)} allowed, {codes.count(429)} limited"
