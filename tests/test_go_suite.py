"""The Go checks, run as part of the suite the merge gate compares."""

import pytest

from tests.gotool import ROOT, go

NEEDS_MODULE = pytest.mark.skipif(not (ROOT / "go.mod").exists(), reason="no Go module yet")


def test_go_toolchain() -> None:
    assert go("version").returncode == 0


@NEEDS_MODULE
@pytest.mark.parametrize("args", [("build", "./..."), ("vet", "./..."), ("test", "./...")])
def test_go(args: tuple[str, ...]) -> None:
    if args[0] == "test":
        # tests/go holds the spec's tests: each bead's own tests/test_o12_bNN_*.py runs its part.
        # Here: every other Go test, which is where the beads put their own.
        listed = go("list", "./...")
        assert listed.returncode == 0, listed.stderr[-4000:]
        args = ("test", *[p for p in listed.stdout.split() if "/tests/go/" not in p])
    r = go(*args)
    assert r.returncode == 0, r.stdout[-4000:] + r.stderr[-4000:]
