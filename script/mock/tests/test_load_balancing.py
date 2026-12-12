"""Round-robin: both API upstreams receive a fair share."""


def run(ctx):
    seen = {}
    for _ in range(40):
        _, _, j = ctx["client"].json("GET", "/api/lb")
        seen[j["upstream"]] = seen.get(j["upstream"], 0) + 1
    assert set(seen) == {"api-1", "api-2"}, f"only reached {sorted(seen)}"
    assert min(seen.values()) >= 10, f"very uneven split: {seen}"
    return f"split {seen}"
