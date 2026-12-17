"""B07: confirmed breaks."""

from tests.gotool import assert_go_tests


def test_o12_b07_confirmed_go_tests() -> None:
    assert_go_tests("./tests/go/confirmed/...")
