"""Job: print the results table and write the JSON report."""
import json


def print_row(r):
    n, st, d, t = r
    print(f"  [{st}] {n:<22} {d}  ({t:.2f}s)")


def print_summary(results):
    passed = sum(r[1] == "PASS" for r in results)
    skipped = sum(r[1] == "SKIP" for r in results)
    failed = sum(r[1] == "FAIL" for r in results)
    print(f"\nPython network tests: {passed} passed, {failed} failed, {skipped} skipped")
    return failed


def write_report(path, results):
    with open(path, "w") as f:
        json.dump([dict(zip(("name", "status", "detail", "seconds"), r)) for r in results], f, indent=2)
