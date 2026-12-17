"""Find and run the Go toolchain for the pytest harness."""

import functools
import os
import re
import shutil
import subprocess
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parent.parent


def go(*args: str, timeout: int = 600) -> subprocess.CompletedProcess[str]:
    exe = shutil.which("go") or "/usr/local/go/bin/go"
    env = dict(os.environ, GOFLAGS="-mod=readonly", GOTOOLCHAIN="local")
    return subprocess.run(
        [exe, *args],
        check=False,
        cwd=ROOT,
        env=env,
        capture_output=True,
        text=True,
        timeout=timeout,
    )


def assert_go_tests(package: str, run: str | None = None) -> None:
    """Run one tests/go package with the race detector; every selected test must pass.

    `run` is a `go test -run` pattern. At least one top-level test must have run and passed, so a
    pattern that matches nothing, or a package without tests, fails.
    """
    args = ["test", "-race", "-count=1", "-v"]
    if run:
        args += ["-run", run]
    r = go(*args, package, timeout=1800)
    out = r.stdout + r.stderr
    passed = re.findall(r"^--- PASS: (Test\w+)", out, re.MULTILINE)
    failed = re.findall(r"^--- FAIL: (Test\w+)", out, re.MULTILINE)
    lines = [
        ln for ln in out.splitlines() if not ln.startswith(("=== RUN", "=== PAUSE", "=== CONT"))
    ]
    tail = "\n".join(lines[-80:])
    assert r.returncode == 0 and passed and not failed, (
        f"go {' '.join(args)} {package}: exit {r.returncode}, "
        f"{len(passed)} passed, failed: {', '.join(failed) or 'none'}\n{tail}"
    )


@functools.cache
def binary(name: str = "tracegap") -> Path:
    """Build cmd/<name> once per test session and return the executable."""
    out = Path(tempfile.mkdtemp(prefix="tracegap-bin-")) / name
    r = go("build", "-o", str(out), f"./cmd/{name}")
    assert r.returncode == 0, r.stdout[-4000:] + r.stderr[-4000:]
    return out
