"""A 1 MB POST body arrives at the upstream byte-for-byte."""
import json


def run(ctx):
    payload = json.dumps({"blob": "A" * (1024 * 1024)}).encode()
    st, _, j = ctx["client"].json("POST", "/api/big", body=payload,
                                  headers={"Content-Type": "application/json"}, timeout=30)
    assert st == 200, f"status {st}"
    assert j["body"].encode() == payload, "body corrupted or truncated in transit"
    return "1 MB body intact"
