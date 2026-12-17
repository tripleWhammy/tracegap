"""B02: internal/semconv."""

from tests.gotool import assert_go_tests


def test_o12_b02_semconv_go_tests() -> None:
    assert_go_tests("./tests/go/semconv/...")
