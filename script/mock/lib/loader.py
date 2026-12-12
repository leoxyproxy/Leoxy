"""Job: discover tests/test_*.py, run each one, collect (name, status, detail, seconds)."""
import importlib
import pkgutil
import time

from .errors import Skip


def discover(package="tests"):
    pkg = importlib.import_module(package)
    names = sorted(m.name for m in pkgutil.iter_modules(pkg.__path__) if m.name.startswith("test_"))
    return [(n[len("test_"):], importlib.import_module(f"{package}.{n}")) for n in names]


def run_one(name, module, ctx):
    t0 = time.time()
    try:
        detail = module.run(ctx) or ""
        return (name, "PASS", detail, time.time() - t0)
    except Skip as e:
        return (name, "SKIP", str(e), time.time() - t0)
    except AssertionError as e:
        return (name, "FAIL", str(e), time.time() - t0)
    except Exception as e:  # noqa: BLE001
        return (name, "FAIL", f"{type(e).__name__}: {e}", time.time() - t0)
