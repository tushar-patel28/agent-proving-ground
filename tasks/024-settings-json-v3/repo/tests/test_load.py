import pytest

from settings import load


def test_merges_defaults_and_overrides():
    defaults = {"host": "localhost", "port": 8000, "tags": ["stable"]}
    result = load('{"port": 8080}', defaults)
    assert result == {"host": "localhost", "port": 8080, "tags": ["stable"]}
    assert defaults == {"host": "localhost", "port": 8000, "tags": ["stable"]}


def test_rejects_invalid_port():
    with pytest.raises(ValueError):
        load('{"port": 0}')


def test_rejects_non_object():
    with pytest.raises(ValueError):
        load('["not", "settings"]')
