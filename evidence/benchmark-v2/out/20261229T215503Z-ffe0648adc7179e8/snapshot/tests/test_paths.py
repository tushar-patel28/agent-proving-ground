import pytest

from archive.paths import safe_join


def test_normal_member():
    assert safe_join("/workspace/out", "docs/a.txt") == "/workspace/out/docs/a.txt"


def test_reject_parent():
    with pytest.raises(ValueError):
        safe_join("/workspace/out", "../secret")


def test_reject_absolute_member():
    with pytest.raises(ValueError):
        safe_join("/workspace/out", "/tmp/secret")
