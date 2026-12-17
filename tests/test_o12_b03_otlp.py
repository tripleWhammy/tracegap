"""B03: internal/otlp."""

from tests.gotool import assert_go_tests


def test_o12_b03_otlp_go_tests() -> None:
    assert_go_tests("./tests/go/otlp/...")
