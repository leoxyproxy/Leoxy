"""A GraphQL POST is proxied and the JSON answer comes back."""
import json


def run(ctx):
    q = json.dumps({"query": "{ hello }"}).encode()
    st, _, j = ctx["client"].json("POST", "/graphql", body=q, headers={"Content-Type": "application/json"})
    assert st == 200 and j["data"]["hello"] == "world", f"status {st}, body {j}"
